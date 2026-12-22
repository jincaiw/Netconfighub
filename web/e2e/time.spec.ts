import { test, expect } from '@playwright/test'
import { getAuthToken, login } from './helpers'
import { earliestExpiry, expiryInstant, formatDateTime } from '../src/utils/datetime'

const api = 'http://127.0.0.1:18080/api/v1'
const auth = (token: string) => ({ Authorization: 'Bearer ' + token })

test('日期工具处理跨年、闰日、缺失值及夏令时缺口', () => {
  const previous = process.env.TZ
  try {
    process.env.TZ = 'America/Los_Angeles'
    expect(earliestExpiry(Date.parse('2024-01-01T07:59:59.999Z'))).toBe('2024-01-01T00:00')
    expect(earliestExpiry(Date.parse('2024-03-10T09:59:30Z'))).toBe('2024-03-10T03:00')
    expect(() => expiryInstant('2024-03-10T02:35', 0)).toThrow('有效')
    expect(() => expiryInstant('2024-02-30T01:00', 0)).toThrow('有效')
    expect(() => expiryInstant('2024-02-29T12:34', Date.parse('2024-02-29T20:34:00Z'))).toThrow(
      '晚于',
    )
    expect(expiryInstant('2024-02-29T12:34', 0)).toBe('2024-02-29T20:34:00.000Z')
    expect(formatDateTime('2024-02-29T12:34:56+08:00')).toBe('2024-02-28 20:34:56')
    for (const v of [null, undefined, '', 'bad', '0001-01-01T00:00:00Z'])
      expect(formatDateTime(v)).toBe('-')
  } finally {
    if (previous === undefined) delete process.env.TZ
    else process.env.TZ = previous
  }
})

test('夏令时结束时选择仍在未来的同名分钟，兼容半小时回拨', () => {
  const previous = process.env.TZ
  try {
    process.env.TZ = 'America/Los_Angeles'
    const first = Date.parse('2024-11-03T08:15:30Z')
    const second = Date.parse('2024-11-03T09:15:30Z')
    expect(earliestExpiry(first)).toBe('2024-11-03T01:00')
    expect(expiryInstant('2024-11-03T01:16', first)).toBe('2024-11-03T08:16:00.000Z')
    expect(expiryInstant('2024-11-03T01:10', first)).toBe('2024-11-03T09:10:00.000Z')
    expect(earliestExpiry(second)).toBe('2024-11-03T01:16')
    expect(expiryInstant('2024-11-03T01:16', second)).toBe('2024-11-03T09:16:00.000Z')
    expect(() => expiryInstant('2024-11-03T01:10', second)).toThrow('晚于')
    process.env.TZ = 'Australia/Lord_Howe'
    expect(expiryInstant('2024-04-07T01:35', Date.parse('2024-04-06T14:55Z'))).toBe(
      '2024-04-06T15:05:00.000Z',
    )
  } finally {
    if (previous === undefined) delete process.env.TZ
    else process.env.TZ = previous
  }
})

for (const zone of ['Asia/Shanghai', 'America/Los_Angeles', 'Asia/Kathmandu']) {
  test.describe(zone, () => {
    test.use({ timezoneId: zone })
    test('日期选择、时区换算、一次性显示、到期标记和撤销', async ({ page, request }) => {
      const now = new Date(Math.floor(Date.now() / 60000) * 60000 + 13000)
      await page.clock.install({ time: now })
      await login(page)
      const summary = await request.get(api + '/backups/summary', {
        headers: auth(await getAuthToken()),
        params: { time_zone: zone },
      })
      const days = (await summary.json()).data
      expect(days).toHaveLength(30)
      const last = new Intl.DateTimeFormat('en-CA', {
        timeZone: zone,
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
      }).format(new Date())
      expect(days.at(-1).date).toBe(last)
      await expect(page.locator('.trend-column')).toHaveCount(7)
      // Chromium may canonicalize Kathmandu to the equivalent IANA alias Katmandu.
      const browserZone = await page.evaluate(
        () => Intl.DateTimeFormat().resolvedOptions().timeZone,
      )
      await expect(page.locator('.chart-card')).toContainText(browserZone)
      if (zone === 'Asia/Kathmandu')
        expect(await page.evaluate(() => new Date().getTimezoneOffset())).toBe(-345)
      await page.goto('/settings')
      const input = page.getByLabel('令牌过期时间')
      const expected = await page.evaluate(() => {
        const local = (time: number) => {
          const d = new Date(time)
          return new Date(time - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
        }
        const next = Math.floor(Date.now() / 60000) * 60000 + 60000
        return {
          min: local(next),
          value: local(next + 120000),
          utc: new Date(next + 120000).toISOString(),
        }
      })
      await expect(input).toHaveAttribute('min', expected.min)
      const name = 'clock-' + zone
      await page.getByLabel('令牌名称').fill(name)
      await input.fill(expected.value)
      const submit = page.waitForRequest(
        (req) => req.method() === 'POST' && req.url().endsWith('/tokens'),
      )
      await page.getByRole('button', { name: '创建令牌' }).click()
      expect((await submit).postDataJSON().expires_at).toBe(expected.utc)
      const dialog = page.getByRole('dialog', { name: '令牌已创建' })
      await expect(dialog).toBeVisible()
      await dialog.getByRole('button', { name: '已保存' }).click()
      const row = page.getByRole('row').filter({ hasText: name })
      await expect(row).toContainText(expected.value.replace('T', ' ') + ':00')
      await expect(row).not.toContainText('已过期')
      await page.clock.fastForward(181000)
      await expect(row).toContainText('已过期')
      await page.reload()
      await expect(row).toContainText('已过期')
      await expect(dialog).toHaveCount(0)
      await row.getByRole('button', { name: '删除' }).click()
      await page
        .getByRole('dialog', { name: '删除令牌' })
        .getByRole('button', { name: '删除' })
        .click()
      await expect(row).toHaveCount(0)
    })
  })
}

test('实际接口时钟拒绝无效与已过期令牌，生效期间记录使用时间', async ({ request }) => {
  const headers = auth(await getAuthToken())
  for (const expires_at of [
    'broken',
    '',
    0,
    true,
    {},
    '2000-01-01T00:00:00Z',
    '2099-01-01T00:00:00',
  ]) {
    const res = await request.post(api + '/tokens', {
      headers,
      data: { name: 'invalid', expires_at },
    })
    expect(res.status()).toBe(400)
  }
  for (const time_zone of ['Not/AZone', 'Local', '']) {
    expect(
      (await request.get(api + '/backups/summary', { headers, params: { time_zone } })).status(),
    ).toBe(400)
  }
  const expires_at = new Date(Date.now() + 2100).toISOString()
  const created = await request.post(api + '/tokens', {
    headers,
    data: { name: 'two-seconds', expires_at },
  })
  const token = (await created.json()).data
  try {
    const access = async () =>
      (await request.get(api + '/ext/devices', { headers: auth(token.token) })).status()
    expect(await access()).toBe(200)
    const list = await request.get(api + '/tokens', { headers })
    const item = (await list.json()).data.find((item: { id: number }) => item.id === token.id)
    expect(item.token).toBeUndefined()
    expect(Date.parse(item.last_used_at)).toBeLessThan(Date.parse(expires_at))
    await expect.poll(access, { timeout: 6000, intervals: [300, 600, 1200] }).toBe(401)
    expect(Date.now()).toBeGreaterThanOrEqual(Date.parse(expires_at) - 20)
  } finally {
    await request.delete(api + '/tokens/' + token.id, { headers })
  }
})

test('跨年午夜自动刷新，成功率包含早于七日图的当月完成记录', async ({ page }) => {
  // The clock is intentionally in the past to keep the real server JWT valid.
  await page.clock.install({ time: new Date('2024-12-31T15:59:45Z') })
  let nextDay = false
  await page.route('**/api/v1/backups/summary*', async (route) => {
    const zone = new URL(route.request().url()).searchParams.get('time_zone')
    expect(zone).toBe('Asia/Shanghai')
    const data = Array.from({ length: 30 }, (_, i) => ({
      date: new Date(Date.UTC(2024, 11, i + 2 + (nextDay ? 1 : 0))).toISOString().slice(0, 10),
      success: i === 0 ? 3 : 0,
      failed: i === 29 ? 1 : 0,
    }))
    await route.fulfill({ json: { code: 0, data } })
  })
  await login(page)
  await expect(page.locator('.trend-column').last()).toContainText('12/31')
  await expect(page.getByText('75%', { exact: true })).toBeVisible()
  nextDay = true
  await page.clock.fastForward(16000)
  await expect(page.locator('.trend-column').last()).toContainText('1/1')
})

test('空闲会话到期后清理身份，浏览器后退与无效时间均需重新登录', async ({ page }) => {
  await page.clock.install()
  await login(page)
  await page.goto('/settings')
  const left = await page.evaluate(
    () => Date.parse(localStorage.getItem('nch_token_expires')!) - Date.now(),
  )
  expect(left).toBeGreaterThan(0)
  await page.clock.fastForward(left + 1000)
  await expect(page).toHaveURL(/\/login$/)
  expect(await page.evaluate(() => localStorage.getItem('nch_token') === null)).toBe(true)
  await page.goBack()
  await expect(page).toHaveURL(/\/login$/)
  await page.evaluate(() => {
    localStorage.setItem('nch_token', 'invalid')
    localStorage.setItem('nch_token_expires', 'bad-date')
  })
  await page.goto('/devices')
  await expect(page).toHaveURL(/\/login$/)
})
