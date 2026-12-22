import { test, expect, type Page, type Locator } from '@playwright/test'
import { readFile } from 'node:fs/promises'
import { createDevice, deleteDevice, getAuthToken, login } from './helpers'
import { startSwitch } from './switch'

const api = 'http://127.0.0.1:18080/api/v1'
const b = (parent: Page | Locator, name: string) =>
  parent.getByRole('button', { name, exact: true })
const dialog = (page: Page, name: string) => page.getByRole('dialog', { name, exact: true })
const row = (page: Page, text: string) => page.getByRole('row').filter({ hasText: text })
const auth = (token: string) => ({ Authorization: 'Bearer ' + token })

test('CSV 部分成功、搜索、禁用、设备基线、取消删除和确认删除', async ({ page }) => {
  await login(page)
  await b(page, '设备管理').click()
  const name = 'CSV-Access'
  const csv = [
    'name,ip,vendor,model,protocol,port,username,password,group_name',
    name + ',192.0.2.51,huawei,vrp,ssh,22,example,import-fixture,',
    'CSV-Bad,not-ip,h3c,comware,ssh,22,example,import-fixture,',
    'CSV-Dup,192.0.2.51,cisco,ios,ssh,22,example,import-fixture,',
    'CSV-Short,192.0.2.54',
  ].join('\r\n')
  await page
    .locator('input[type=file]')
    .setInputFiles({ name: 'devices.csv', mimeType: 'text/csv', buffer: Buffer.from(csv) })
  const report = dialog(page, '导入结果')
  await expect(report).toContainText('共 4 台，成功 1 台，失败 3 台')
  await expect(report).toContainText('第 3 行')
  await expect(report).toContainText('第 4 行')
  await expect(report).toContainText('第 5 行')
  await b(report, '完成').click()
  const download = page.waitForEvent('download')
  await b(page, '导出').click()
  const body = await readFile(await (await download).path(), 'utf8')
  expect(body).toContain(name)
  expect(body).not.toContain('import-fixture')
  const search = page.getByLabel('搜索设备名称或 IP')
  await search.fill('nonexistent')
  await expect(row(page, name)).toHaveCount(0)
  await search.fill('192.0.2.51')
  await b(row(page, name), '已启用').click()
  await expect(b(row(page, name), '备份')).toBeDisabled()
  await b(row(page, name), '已禁用').click()
  await expect(b(row(page, name), '备份')).toBeEnabled()
  await b(page, '基线管理').click()
  const create = dialog(page, '新增基线')
  await b(page, '新增基线').click()
  await create.getByLabel('目标设备').selectOption({ label: name })
  await create.getByLabel('配置内容').fill('    ')
  await b(create, '保存').click()
  await expect(create.getByRole('alert')).toBeVisible()
  await create.getByLabel('配置内容').fill('sysname csv-test')
  await b(create, '保存').click()
  await expect(row(page, name)).toContainText('sysname csv-test')
  await b(page, '新增基线').click()
  await create.getByLabel('目标设备').selectOption({ label: name })
  await create.getByLabel('配置内容').fill('duplicate')
  await b(create, '保存').click()
  await expect(create.getByRole('alert')).toContainText('已存在基线')
  await page.keyboard.press('Escape')
  await b(row(page, name), '删除').click()
  await b(dialog(page, '删除基线'), '删除').click()
  await expect(row(page, name)).toHaveCount(0)
  await b(page, '设备管理').click()
  await b(row(page, name), '删除').click()
  await b(dialog(page, '删除设备'), '取消').click()
  await b(row(page, name), '删除').click()
  await b(dialog(page, '删除设备'), '删除').click()
  await expect(page.getByText('设备已删除')).toBeVisible()
  await expect(row(page, name)).toHaveCount(0)
})

test('管理员接口与修改密码、校验、旧会话失效、主题与多标签退出', async ({
  page,
  request,
  context,
}) => {
  const headers = auth(await getAuthToken())
  const username = 'settings-operator'
  const password = 'initial-pass-example'
  const newPassword = 'reset-pass-example'
  const res = await request.post(api + '/admins', {
    headers,
    data: { username: username + '-tmp', password },
  })
  expect(res.ok()).toBe(true)
  const admin = (await res.json()).data
  expect(admin.password_hash).toBeUndefined()
  const url = api + '/admins/' + admin.id
  try {
    expect((await request.put(url, { headers, data: { username } })).ok()).toBeTruthy()
    expect((await (await request.get(url, { headers })).json()).data.username).toBe(username)
    expect(
      (await (await request.get(api + '/admins', { headers })).json()).data.total,
    ).toBeGreaterThan(1)
    await login(page, username, password)
    const oldSession = auth((await page.evaluate(() => localStorage.getItem('nch_token')))!)
    expect((await request.post(api + '/auth/refresh', { headers: oldSession })).status()).toBe(200)
    await b(page.getByRole('navigation'), '系统设置').click()
    await b(page, '深色').click()
    await page.reload()
    await expect(page.locator('html')).toHaveClass(/dark/)
    await b(page, '浅色').click()
    await page.getByLabel('旧密码').fill('incorrect')
    await page.getByLabel('新密码', { exact: true }).fill(newPassword)
    await page.getByLabel('确认新密码').fill('mismatch-example')
    await b(page, '修改密码').click()
    await expect(page.getByText('两次输入的新密码不一致')).toBeVisible()
    await page.getByLabel('确认新密码').fill(newPassword)
    await b(page, '修改密码').click()
    await expect(page.getByText('旧密码错误')).toBeVisible()
    await page.getByLabel('旧密码').fill(password)
    await b(page, '修改密码').click()
    await expect(page).toHaveURL(/\/login$/)
    await expect(page.getByText(/密码已修改/)).toBeVisible()
    expect(
      (await request.post(api + '/auth/login', { data: { username, password } })).status(),
    ).toBe(401)
    expect((await request.get(api + '/devices', { headers: oldSession })).status()).toBe(401)
    expect((await request.post(api + '/auth/refresh', { headers: oldSession })).status()).toBe(401)
    await login(page, username, newPassword)
    const second = await context.newPage()
    await second.goto('/devices')
    await expect(second.getByRole('heading', { name: '设备管理' })).toBeVisible()
    await b(page, '退出').click()
    await expect(second).toHaveURL(/\/login$/)
    await second.close()
  } finally {
    expect((await request.delete(url, { headers })).ok()).toBe(true)
  }
  expect((await request.get(url, { headers })).status()).toBe(404)
})

test('修改全局间隔后即刻重调度，保存错误不污染策略，运行时脱敏生效', async ({ page, request }) => {
  const token = await getAuthToken()
  const headers = auth(token)
  const router = await startSwitch()
  const device = await createDevice(token, {
    name: 'E2E-settings',
    ip: '127.0.0.1',
    protocol: 'telnet',
    port: router.port,
    username: 'test-user',
    password: 'test-pass',
    vendor: 'cisco',
    model: 'ios',
  })
  const read = async (key: string) =>
    (await (await request.get(api + '/configs/' + key, { headers })).json()).data.value
  const previous = await read('backup_interval')
  try {
    await login(page)
    await b(page.getByRole('navigation'), '系统设置').click()
    const defaults = page.getByLabel('默认备份间隔')
    await expect(defaults).toHaveValue(previous)
    await defaults.fill('0s')
    await page.getByLabel('隐藏密码').selectOption('false')
    await b(page, '保存配置').click()
    await expect(page.getByRole('alert')).toContainText('间隔')
    expect(await read('sanitize.mask_passwords')).toBe('true')
    expect(await read('backup_interval')).toBe(previous)
    await defaults.fill('2s')
    await b(page, '保存配置').click()
    await expect(page.getByText('系统配置已保存并生效')).toBeVisible()
    await expect.poll(() => router.state.backups, { timeout: 6000 }).toBeGreaterThan(0)
    await page.reload()
    await expect(defaults).toHaveValue('2s')
    await expect(page.getByLabel('隐藏密码')).toHaveValue('false')
    await page.goto('/devices/' + device.id)
    await expect(page.locator('.config-viewer')).toContainText('fixture-secret')
    await b(page.getByRole('navigation'), '系统设置').click()
    await page.getByLabel('启用配置脱敏').selectOption('false')
    await expect(page.getByLabel('隐藏密码')).toBeDisabled()
    await page.getByLabel('启用配置脱敏').selectOption('true')
    await page.getByLabel('隐藏密码').selectOption('true')
    await defaults.fill(previous)
    await b(page, '保存配置').click()
    await expect(b(page, '保存配置')).toBeDisabled()
    await expect.poll(() => read('backup_interval')).toBe(previous)
    await page.goto('/devices/' + device.id)
    await expect(page.locator('.config-viewer')).toContainText('branch-one')
    await expect(page.locator('.config-viewer')).not.toContainText('fixture-secret')
  } finally {
    await request.put(api + '/configs', {
      headers,
      data: { values: { backup_interval: previous, 'sanitize.mask_passwords': 'true' } },
    })
    await deleteDevice(token, device.id)
    await router.close()
  }
})

test('按厂商切换型号、禁用创建设备、清空分组描述和删除空组', async ({ page }) => {
  await login(page)
  await b(page, '设备管理').click()
  await b(page, '分组管理').click()
  const group = '临时维护'
  const modal = dialog(page, '分组管理')
  await modal.getByLabel('分组名称').fill(group)
  await modal.getByLabel('分组描述').fill('待删除说明')
  await b(modal, '新增分组').click()
  await b(row(page, group), '编辑').click()
  await modal.getByLabel('分组描述').fill('')
  await b(modal, '保存分组').click()
  await expect(row(page, group)).not.toContainText('待删除说明')
  await b(modal, '关闭').click()
  await b(page, '添加设备').click()
  const form = dialog(page, '添加设备')
  const name = 'E2E-disabled'
  await form.getByLabel('设备名称').fill(name)
  await form.getByLabel('IP 地址').fill('192.0.2.96')
  for (const [vendor, model] of [
    ['huawei', 'vrp'],
    ['h3c', 'comware'],
    ['cisco', 'ios'],
    ['ruijie', 'rg-os'],
  ]) {
    await form.getByLabel('厂商').selectOption(vendor)
    await expect(form.getByLabel('型号')).toHaveValue(model)
  }
  await form.getByLabel('用户名').fill('qa')
  await form.getByLabel('密码', { exact: true }).fill('disabled-example')
  await form.getByLabel('所属分组').selectOption({ label: group })
  await form.getByLabel('启用设备').uncheck()
  await b(form, '保存').click()
  await expect(b(row(page, name), '已禁用')).toBeVisible()
  await expect(b(row(page, name), '备份')).toBeDisabled()
  await b(page, '分组管理').click()
  const groupRow = modal.getByRole('row').filter({ hasText: group })
  await b(groupRow, '删除').click()
  await b(dialog(page, '删除分组'), '删除').click()
  await expect(modal.getByRole('alert')).toContainText('无法删除')
  await b(modal, '关闭').click()
  await b(row(page, name), '编辑').click()
  const edit = dialog(page, '编辑设备')
  await edit.getByLabel('所属分组').selectOption('0')
  await b(edit, '保存').click()
  await expect(row(page, name)).not.toContainText(group)
  await b(page, '分组管理').click()
  await b(groupRow, '删除').click()
  await b(dialog(page, '删除分组'), '删除').click()
  await expect(groupRow).toHaveCount(0)
  await b(modal, '关闭').click()
  await b(row(page, name), '删除').click()
  await b(dialog(page, '删除设备'), '删除').click()
  await expect(page.getByText('设备已删除')).toBeVisible()
})
