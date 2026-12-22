import { test, expect } from '@playwright/test'
import { createDevice, deleteDevice, getAuthToken, login } from './helpers'

test.describe('React 控制台核心回归', () => {
  test('登录、导航和登出', async ({ page, request }) => {
    await login(page)
    await expect(page).toHaveURL(/\/dashboard/)
    await expect(page.getByRole('heading', { name: '运维总览' })).toBeVisible()
    await page.getByRole('button', { name: '设备管理' }).click()
    await expect(page).toHaveURL(/\/devices/)
    await expect(page.getByRole('heading', { name: '设备管理' })).toBeVisible()
    const current = await page.evaluate(() => localStorage.getItem('nch_token'))
    expect(current).toBeTruthy()
    const revoked = page.waitForResponse((res) => res.url().endsWith('/auth/logout'))
    await page.getByRole('button', { name: '退出', exact: true }).click()
    expect((await revoked).ok()).toBe(true)
    const old = await request.get('http://127.0.0.1:18080/api/v1/devices', {
      headers: { Authorization: 'Bearer ' + current },
    })
    expect(old.status()).toBe(401)
    await expect(page).toHaveURL(/\/login/)
  })

  test('错误登录显示反馈', async ({ page }) => {
    await page.goto('/login')
    await page.getByLabel('用户名').fill('admin')
    await page.getByLabel('密码').fill('wrong-password')
    await page.getByRole('button', { name: '登录' }).click()
    await expect(page.getByRole('alert')).toBeVisible()
  })

  test('设备页面打开、搜索和新增弹窗', async ({ page }) => {
    await login(page)
    await page.goto('/devices')
    await expect(page.getByRole('heading', { name: '设备管理' })).toBeVisible()
    await expect(page.locator('table')).toBeVisible()
    await page.getByRole('button', { name: '添加设备' }).click()
    const dialog = page.locator('[role="dialog"]').filter({ hasText: '添加设备' })
    await expect(dialog).toBeVisible()
    await expect(dialog.getByLabel('设备名称')).toBeVisible()
    await expect(dialog.getByLabel('IP 地址')).toBeVisible()
    await dialog.getByRole('button', { name: '关闭' }).click()
    await expect(dialog).toBeHidden()
  })

  test('设备详情、基线弹窗和系统设置可访问', async ({ page }) => {
    await login(page)
    const token = await getAuthToken()
    const created = await createDevice(token, {
      name: `E2E-Detail-${Date.now()}`,
      ip: `198.51.100.${Math.floor(Math.random() * 200) + 20}`,
      vendor: 'cisco',
      model: 'ios',
      protocol: 'ssh',
      port: 22,
      username: 'e2e',
    })
    try {
      await page.goto('/devices')
      await page.getByRole('button', { name: created.name }).click()
      await expect(page.getByRole('heading', { name: created.name })).toBeVisible()
      await expect(page.getByRole('tab', { name: '最新配置' })).toBeVisible()
      await page.getByRole('button', { name: '系统设置' }).click()
      await expect(page.getByRole('heading', { name: '接口令牌' })).toBeVisible()
      await expect(page.getByRole('heading', { name: '备份和脱敏策略' })).toBeVisible()
      await page.goto('/baselines')
      await page.getByRole('button', { name: '新增基线' }).click()
      await expect(page.getByRole('dialog')).toContainText('新增基线')
      await page.getByRole('button', { name: '关闭' }).click()
    } finally {
      await deleteDevice(token, created.id)
    }
  })

  test('告警、基线和审计页面可访问', async ({ page }) => {
    await login(page)
    for (const [path, title] of [
      ['/alerts', '告警管理'],
      ['/baselines', '基线管理'],
      ['/audit-logs', '审计日志'],
      ['/failed', '失败设备'],
    ] as const) {
      await page.goto(path)
      await expect(page.getByRole('heading', { name: title })).toBeVisible()
      await expect(page.locator('table')).toBeVisible()
    }
  })

  test('全局搜索和 404 页面', async ({ page }) => {
    await login(page)
    await page.getByRole('button', { name: /快速跳转/ }).click()
    await page
      .getByRole('dialog', { name: '全局搜索' })
      .getByRole('button', { name: /设备管理/ })
      .click()
    await expect(page).toHaveURL(/\/devices/)
    await page.goto('/route-that-does-not-exist')
    await expect(page.getByText('404', { exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: '返回仪表盘' })).toBeVisible()
  })

  test('主题切换、移动端导航和无横向溢出', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await login(page)
    await page.getByRole('button', { name: '切换深色主题' }).click()
    await expect(page.locator('html')).toHaveClass(/dark/)
    await page.getByRole('button', { name: '打开导航' }).click()
    await expect(
      page.getByRole('complementary').getByRole('button', { name: '关闭导航' }),
    ).toBeVisible()
    await page.getByRole('button', { name: '设备管理' }).click()
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    )
    expect(overflow).toBeLessThanOrEqual(1)
  })
})
