import { expect, test, type APIResponse } from '@playwright/test'
import { spawnSync } from 'node:child_process'
import { createDevice, deleteDevice, getAuthToken, login } from './helpers'
import { startSwitch } from './switch'

const api = 'http://127.0.0.1:18080/api/v1'
const bearer = (token: string) => ({ Authorization: 'Bearer ' + token })
async function data(res: APIResponse) {
  expect(res.status(), new URL(res.url()).pathname).toBe(200)
  const body = await res.json()
  expect(body.code).toBe(0)
  return body.data
}
test('设备主动上传、主机指纹、接收和归档时间、认证状态与失败重试', async ({ page, request }) => {
  test.setTimeout(60000)
  const token = await getAuthToken()
  const headers = bearer(token)
  const device = await createDevice(token, {
    name: 'E2E-WirePush',
    ip: '192.0.2.76',
    model: 'comware',
    vendor: 'h3c',
    protocol: 'ssh',
    port: 22,
    collection_mode: 'sftp_push',
  })
  const url = api + '/devices/' + device.id
  const read = async (path: string) => data(await request.get(path, { headers }))
  const status = await read(api + '/sftp/status')
  const upload = (account: { username: string; password: string }, content: string) => {
    const run = spawnSync('go', ['run', './e2e/testdata/upload.go'], {
      input: JSON.stringify({ ...account, content, fingerprint: status.fingerprint }),
      timeout: 15000,
      encoding: 'utf8',
    })
    if (run.error) throw run.error
    return { ok: run.status === 0, error: run.stderr }
  }
  try {
    expect(status.fingerprint).toMatch(/^SHA256:/)
    await login(page)
    await page.goto('/devices/' + device.id)
    await page.getByRole('tab', { name: 'SFTP 上传' }).click()
    const issued = page.waitForResponse(
      (r) =>
        r.request().method() === 'POST' &&
        new URL(r.url()).pathname === new URL(url + '/sftp-account').pathname,
    )
    await page.getByRole('button', { name: '创建上传账号' }).click()
    const creds = (await (await issued).json()).data
    await page.getByRole('button', { name: '已保存' }).click()
    const loginInfo = { username: creds.account.username, password: creds.password }
    expect((await request.post(url + '/backup', { headers })).status()).toBe(409)
    const sent = upload(loginInfo, 'sysname push-first\npassword simple push-example-secret\n')
    expect(sent.ok, sent.error).toBeTruthy()
    const latest = async () => (await read(url + '/sftp-uploads')).items[0]
    await expect.poll(async () => (await latest())?.stage).toBe('archived')
    const entry = await latest()
    expect(entry.stored_path).toBeUndefined()
    expect(Date.parse(entry.archived_at)).toBeGreaterThanOrEqual(Date.parse(entry.received_at))
    const detail = await read(api + '/sftp-uploads/' + entry.id)
    expect(detail.backup_task_id).toBe(entry.backup_task_id)
    const account = await read(url + '/sftp-account')
    expect(account.password).toBeUndefined()
    expect(account.password_hash).toBeUndefined()
    expect(Date.parse(account.last_used_at)).toBeLessThanOrEqual(Date.parse(entry.received_at))
    const task = await read(api + '/jobs/' + entry.backup_task_id)
    expect(task.status).toBe('success')
    expect(Date.parse(task.finished_at)).toBeGreaterThanOrEqual(Date.parse(task.started_at))
    expect(Date.parse(task.created_at)).toBeLessThanOrEqual(Date.parse(task.started_at))
    expect((await read(url + '/config')).content).not.toContain('push-example-secret')
    expect(
      (await request.post(api + '/sftp-uploads/' + entry.id + '/retry', { headers })).status(),
    ).toBe(400)
    await expect(page.locator('.sftp-panel')).toContainText('已归档', { timeout: 9000 })
    await expect(page.locator('.detail-summary')).not.toContainText('最近备份-')
    await expect(page.locator('.sftp-panel')).not.toContainText('最近使用 -')
    await page.getByRole('button', { name: '禁用账号' }).click()
    await expect(page.getByRole('button', { name: '启用账号' })).toBeVisible()
    expect(upload(loginInfo, 'sysname disabled').error).toContain('unable to authenticate')
    await page.getByRole('button', { name: '启用账号' }).click()
    await expect(page.getByRole('button', { name: '禁用账号' })).toBeVisible()
    const reset = await data(await request.post(url + '/sftp-account/reset', { headers }))
    expect(upload(loginInfo, 'sysname old').error).toContain('unable to authenticate')
    const rotated = { username: reset.account.username, password: reset.password }
    expect(upload(rotated, '  \n \n').ok).toBe(true)
    await expect.poll(async () => (await latest()).stage).toBe('failed')
    await page.getByRole('button', { name: '刷新记录' }).click()
    await expect(page.locator('.sftp-panel')).toContainText('归档失败')
    const failure = await latest()
    expect(failure.error_type).toBe('content')
    const retried = page.waitForResponse((r) =>
      r.url().endsWith('/sftp-uploads/' + failure.id + '/retry'),
    )
    await page.getByRole('button', { name: '重试', exact: true }).click()
    expect((await retried).ok()).toBe(true)
    await expect.poll(async () => (await latest()).retry_count).toBeGreaterThan(failure.retry_count)
    expect((await read(url + '/config')).content).toContain('push-first')
    await data(await request.delete(url + '/sftp-account', { headers }))
    expect(upload(rotated, 'sysname revoked').error).toContain('unable to authenticate')
  } finally {
    await deleteDevice(token, device.id)
  }
})

test('外部令牌接口、任务详情、基线与偏差筛选、无效版本和撤销', async ({ request }) => {
  const token = await getAuthToken()
  const headers = bearer(token)
  const router = await startSwitch()
  const read = async (path: string, h = headers) =>
    data(await request.get(api + path, { headers: h }))
  const device = await createDevice(token, {
    name: 'E2E-External',
    ip: '127.0.0.1',
    protocol: 'telnet',
    port: router.port,
    username: 'test-user',
    password: 'test-pass',
    vendor: 'cisco',
    model: 'ios',
    backup_interval: '1h',
  })
  const created = await data(
    await request.post(api + '/tokens', {
      headers,
      data: { name: 'integration', expires_at: new Date(Date.now() + 600000).toISOString() },
    }),
  )
  const ext = bearer(created.token)
  const path = '/devices/' + device.id
  try {
    const baseline = await data(
      await request.post(api + '/baselines', {
        headers,
        data: { scope: 'device', device_id: device.id, content: 'hostname initial' },
      }),
    )
    for (const bad of [
      { scope: 'device', device_id: device.id, group_id: 3 },
      { scope: 'device', device_id: 999999 },
      { scope: 'group', group_id: 999999 },
    ]) {
      expect(
        (
          await request.post(api + '/baselines', { headers, data: { ...bad, content: 'invalid' } })
        ).status(),
      ).toBe(400)
    }
    expect(
      (
        await request.put(api + '/baselines/' + baseline.id, {
          headers,
          data: { scope: 'group', content: 'changed' },
        })
      ).status(),
    ).toBe(400)
    const external = async (p: string) => read('/ext' + p, ext)
    await data(await request.post(api + '/ext' + path + '/backup', { headers: ext }))
    const jobs = async () => external('/backups?device_id=' + device.id)
    await expect.poll(async () => (await jobs()).items[0]?.status).toBe('success')
    const job = (await jobs()).items[0]
    expect((await external('/backups/' + job.id + '/config')).content).toContain('branch-one')
    expect((await external(path + '/config')).content).not.toContain('fixture-secret')
    expect((await external(path + '/versions')).length).toBe(1)
    const dev = (await external(path + '/deviations')).items[0]
    const list = await read('/deviations?device_id=' + device.id + '&baseline_id=' + baseline.id)
    expect(list.total).toBe(1)
    expect(list.items[0].id).toBe(dev.id)
    expect(list.items[0].diff_content).not.toContain('fixture-secret')
    expect((await external('/deviations/' + dev.id)).diff_content).not.toContain('fixture-secret')
    expect(
      (await external('/deviations?baseline_id=' + baseline.id + '&device_id=' + device.id)).total,
    ).toBe(1)
    expect((await external('/baselines/' + baseline.id)).scope).toBe('device')
    for (const p of [
      '/baselines',
      '/devices',
      '/failed-devices',
      '/alerts',
      '/alerts/unread-count',
    ])
      await external(p)
    for (const p of [
      '/jobs',
      '/jobs/' + job.id,
      '/backups/' + job.id,
      '/backups/history?days=1',
      '/deviations/' + dev.id,
      '/baselines/' + baseline.id,
      '/audit-logs',
    ])
      await read(p)
    expect((await request.delete(api + '/baselines/' + baseline.id, { headers })).status()).toBe(
      400,
    )
    for (const p of [
      '/deviations/export?device_id=x',
      '/deviations?baseline_id=invalid',
      '/alerts?device_id=abc',
      '/backups?device_id=-2',
    ]) {
      expect((await request.get(api + p, { headers })).status(), p).toBe(400)
    }
    for (const p of ['/diff?from=000&to=xyz', '/diff-download?from=no&to=xyz', '/diff-latest']) {
      expect((await request.get(api + path + p, { headers })).status(), p).toBe(404)
    }
    router.state.config = 'hostname external-two\npassword fixture-next-secret'
    await data(await request.post(api + '/ext' + path + '/backup', { headers: ext }))
    await expect.poll(async () => (await external(path + '/versions')).length).toBe(2)
    const diff = await read(path + '/diff-latest')
    expect(diff.diff_content).toContain('external-two')
    expect(diff.diff_content).not.toContain('fixture-next-secret')
    expect((await request.get(api + '/devices', { headers: ext })).status()).toBe(401)
    expect((await request.get(api + '/ext/devices', { headers })).status()).toBe(401)
  } finally {
    await deleteDevice(token, device.id)
    await router.close()
    await data(await request.delete(api + '/tokens/' + created.id, { headers }))
  }
  expect((await request.get(api + '/ext/devices', { headers: ext })).status()).toBe(401)
})

test('Hook 创建时保持禁用、更新验证、读取和删除', async ({ request }) => {
  const headers = bearer(await getAuthToken())
  const hooks = api + '/hooks'
  const hook = {
    name: 'fixture-disabled',
    type: 'webhook',
    events: 'backup_success',
    config: JSON.stringify({ url: 'https://fixture.invalid/test' }),
    enabled: false,
  }
  const item = await data(await request.post(hooks, { headers, data: hook }))
  const url = hooks + '/' + item.id
  try {
    expect(item.enabled).toBe(false)
    expect((await data(await request.get(hooks, { headers }))).total).toBeGreaterThan(0)
    expect((await request.put(url, { headers, data: { ...hook, type: 'unknown' } })).status()).toBe(
      400,
    )
    await data(
      await request.put(url, { headers, data: { ...hook, name: 'renamed', enabled: undefined } }),
    )
    const after = await data(await request.get(url, { headers }))
    expect(after.name).toBe('renamed')
    expect(after.enabled).toBe(false)
  } finally {
    await data(await request.delete(url, { headers }))
  }
  expect((await request.get(url, { headers })).status()).toBe(404)
})

test('CSV 保留设备采集方式、启用状态和备份间隔，拒绝无效策略', async ({ request }) => {
  const headers = bearer(await getAuthToken())
  const csv = [
    'name,ip,vendor,model,protocol,port,username,password,group_name,collection_mode,backup_interval,enabled',
    'CSV-clock,192.0.2.81,cisco,ios,ssh,22,operator,example-credential,,pull,2h30m,false',
    'CSV-push,192.0.2.82,huawei,vrp,ssh,22,,,,sftp_push,,true',
    'CSV-bad,192.0.2.83,huawei,vrp,ssh,22,operator,example-credential,,pull,0s,true',
    'CSV-flag,192.0.2.84,huawei,vrp,ssh,22,operator,example-credential,,pull,30m,invalid',
  ].join('\n')
  const result = await data(
    await request.post(api + '/devices/import', {
      headers,
      multipart: { file: { name: 'policy.csv', mimeType: 'text/csv', buffer: Buffer.from(csv) } },
    }),
  )
  const devices = await data(await request.get(api + '/devices?search=CSV-', { headers }))
  try {
    expect(result.success).toBe(2)
    expect(result.failed).toBe(2)
    expect(devices.total).toBe(2)
    const content = await (await request.get(api + '/devices/export', { headers })).text()
    expect(content).not.toContain('example-credential')
    expect(content).toContain('CSV-clock,192.0.2.81,cisco,ios,ssh,22,operator,,,pull,2h30m,false')
    expect(content).toContain('CSV-push,192.0.2.82,huawei,vrp,ssh,22,,,,sftp_push,,true')
    for (const item of devices.items) {
      expect(
        (await request.post(api + '/devices/' + item.id + '/backup', { headers })).status(),
      ).toBe(409)
    }
  } finally {
    for (const item of devices.items)
      await data(await request.delete(api + '/devices/' + item.id, { headers }))
  }
})

test('分组详情、时区汇总和非法时区边界', async ({ request }) => {
  const headers = bearer(await getAuthToken())
  const group = await data(
    await request.post(api + '/groups', { headers, data: { name: 'clock-fixture' } }),
  )
  const url = api + '/groups/' + group.id
  try {
    expect((await data(await request.get(url, { headers }))).name).toBe('clock-fixture')
    for (const zone of [
      'UTC',
      'Australia/Lord_Howe',
      'Asia/Kathmandu',
      'Pacific/Kiritimati',
      'America/Los_Angeles',
    ]) {
      const formatter = new Intl.DateTimeFormat('sv-SE', {
        timeZone: zone,
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
      })
      const before = formatter.format(new Date())
      const days = await data(
        await request.get(api + '/backups/summary', { headers, params: { time_zone: zone } }),
      )
      expect(days).toHaveLength(30)
      expect(new Set(days.map((d: { date: string }) => d.date)).size).toBe(30)
      expect([before, formatter.format(new Date())]).toContain(days[29].date)
      expect(days[29].success).toBeGreaterThanOrEqual(0)
    }
    for (const zone of ['Invalid/Timezone', 'Local', '']) {
      expect(
        (
          await request.get(api + '/backups/summary', { headers, params: { time_zone: zone } })
        ).status(),
      ).toBe(400)
    }
  } finally {
    await data(await request.delete(url, { headers }))
  }
})

test('未配置 SSH 主机密钥时立即给出配置指引，避免误报超时和重复尝试', async ({ page, request }) => {
  const token = await getAuthToken()
  const headers = bearer(token)
  const device = await createDevice(token, {
    name: 'E2E-missing-trust',
    ip: '127.0.0.1',
    port: 18022,
    username: 'test-user',
    password: 'fixture',
    vendor: 'cisco',
    model: 'ios',
    protocol: 'ssh',
    backup_interval: '1h',
  })
  try {
    await login(page)
    await page.goto('/devices/' + device.id)
    await page.getByRole('button', { name: '触发备份' }).click()
    const task = page.locator('.task-item').first()
    await expect(task).toContainText('NCH_SSH_KNOWN_HOSTS', { timeout: 8000 })
    await expect(task.locator('.badge')).toHaveText('失败')
    await expect(task).toContainText('失败尝试 1 次')
    const history = await data(
      await request.get(api + '/backups?device_id=' + device.id, { headers }),
    )
    expect(history.total).toBe(1)
    expect(history.items[0].error_type).toBe('ssh_host_key')
    expect(history.items[0].retry_at).toBeUndefined()
    expect(Date.parse(history.items[0].finished_at)).toBeGreaterThanOrEqual(
      Date.parse(history.items[0].started_at),
    )
  } finally {
    await deleteDevice(token, device.id)
  }
})
