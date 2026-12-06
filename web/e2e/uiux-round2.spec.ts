import { test, expect, request } from '@playwright/test'
import { login, getAuthToken } from './helpers'

const API_BASE = 'http://127.0.0.1:18080/api/v1'

function alertItem(overrides: Record<string, unknown> = {}) {
  return {
    id: 9001,
    type: 'backup_failed',
    severity: 'error',
    device_id: 1,
    device_name: 'Core-SW-01',
    title: '设备 Core-SW-01 备份失败',
    message: '错误类型: connect_timeout, 原因: SSH 连接失败',
    is_read: false,
    created_at: '2026-12-06T08:15:36.12402+08:00',
    ...overrides,
  }
}

function listBody(items: unknown[]) {
  return JSON.stringify({ code: 0, message: 'success', data: { items, total: items.length, page: 1, page_size: 20 } })
}

async function deleteDeviceByName(token: string, name: string) {
  const api = await request.newContext()
  try {
    const res = await api.get(`${API_BASE}/devices?page=1&page_size=100`, {
      headers: { Authorization: `Bearer ${token}` },
    })
    const body = await res.json()
    const found = (body?.data?.items || []).find((d: { name: string }) => d.name === name)
    if (found) {
      await api.delete(`${API_BASE}/devices/${found.id}`, { headers: { Authorization: `Bearer ${token}` } })
    }
  } finally {
    await api.dispose()
  }
}

test.describe('UI/UX 第二轮修复回归', () => {
  test('拉取设备未填密码与 SSH 私钥时给出可读提示且不提交', async ({ page }) => {
    await login(page)
    await page.goto('/devices')
    await page.getByRole('button', { name: '添加设备' }).click()
    const dialog = page.locator('.t-dialog:visible')
    await dialog.getByPlaceholder('请输入设备名称').fill(`e2e-nocred-${Date.now()}`)
    await dialog.getByPlaceholder('请输入 IP 地址').fill('192.168.9.101')
    await dialog.getByPlaceholder('请输入用户名').fill('admin')
    await dialog.getByRole('button', { name: '确定' }).click()

    await expect(dialog.getByText('请输入密码或 SSH 私钥')).toBeVisible()
    await expect(dialog).toBeVisible()

    // 补填 SSH 私钥后，过期的提示应立即消失，再次提交即可成功。
    await dialog.getByPlaceholder('可选，粘贴 SSH 私钥').fill('-----BEGIN OPENSSH PRIVATE KEY-----\ntest')
    await expect(dialog.getByText('请输入密码或 SSH 私钥')).toBeHidden()
    await dialog.getByRole('button', { name: '确定' }).click()
    await expect(page.locator('.t-dialog:visible')).toBeHidden()
  })

  test('仅提供 SSH 私钥的拉取设备可以创建', async ({ page }) => {
    const token = await getAuthToken()
    const deviceName = `e2e-keyonly-${Date.now()}`
    await login(page)
    await page.goto('/devices')
    await page.getByRole('button', { name: '添加设备' }).click()
    const dialog = page.locator('.t-dialog:visible')
    await dialog.getByPlaceholder('请输入设备名称').fill(deviceName)
    await dialog.getByPlaceholder('请输入 IP 地址').fill('192.168.9.103')
    await dialog.getByPlaceholder('请输入用户名').fill('admin')
    await dialog.getByPlaceholder('可选，粘贴 SSH 私钥').fill('-----BEGIN OPENSSH PRIVATE KEY-----\ntest\n-----END OPENSSH PRIVATE KEY-----')
    await dialog.getByRole('button', { name: '确定' }).click()

    await expect(page.locator('.t-dialog:visible')).toBeHidden()
    await expect(page.getByText(deviceName)).toBeVisible()
    await deleteDeviceByName(token, deviceName)
  })

  test('SFTP 推送设备无需密码即可创建', async ({ page }) => {
    const token = await getAuthToken()
    const deviceName = `e2e-push-${Date.now()}`
    await login(page)
    await page.goto('/devices')
    await page.getByRole('button', { name: '添加设备' }).click()
    const dialog = page.locator('.t-dialog:visible')
    await dialog.getByPlaceholder('请输入设备名称').fill(deviceName)
    await dialog.getByPlaceholder('请输入 IP 地址').fill('192.168.9.102')
    await dialog.getByPlaceholder('请输入用户名').fill('admin')
    await dialog.locator('.t-form__item').filter({ hasText: '采集方式' }).locator('.t-select').click()
    await page.locator('.t-select-option:visible').filter({ hasText: 'SFTP 主动上传' }).click()
    await dialog.getByRole('button', { name: '确定' }).click()

    await expect(page.locator('.t-dialog:visible')).toBeHidden()
    await expect(page.getByText(deviceName)).toBeVisible()
    await deleteDeviceByName(token, deviceName)
  })

  test('告警时间列展示格式化时间而非原始 ISO', async ({ page }) => {
    await login(page)
    await page.route('**/api/v1/alerts?*', async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: listBody([alertItem()]) })
    })
    await page.goto('/alerts')

    await expect(page.locator('td').filter({ hasText: /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/ }).first()).toBeVisible()
    await expect(page.locator('td', { hasText: '2026-12-06T08:15:36' })).toHaveCount(0)
  })

  test('告警面板打开时重新拉取列表，角标与列表保持一致', async ({ page }) => {
    await login(page)
    let listCalls = 0
    await page.route('**/api/v1/alerts?*', async (route) => {
      listCalls += 1
      // 首次（页面挂载）返回空列表，模拟页面停留期间新产生的告警。
      await route.fulfill({ status: 200, contentType: 'application/json', body: listBody(listCalls === 1 ? [] : [alertItem()]) })
    })
    await page.route('**/api/v1/alerts/unread-count*', async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ code: 0, message: 'success', data: { count: 1 } }) })
    })
    await page.goto('/dashboard')
    await page.locator('button[aria-label="告警通知"]').click()

    const panel = page.locator('.alert-panel')
    await expect(panel).toBeVisible()
    await expect(panel.getByText('设备 Core-SW-01 备份失败')).toBeVisible()
    expect(listCalls).toBeGreaterThan(1)
  })

  test('告警面板“全部已读”在浅色主题下文字可见（非近白）', async ({ page }) => {
    await login(page)
    await page.route('**/api/v1/alerts?*', async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: listBody([alertItem()]) })
    })
    await page.route('**/api/v1/alerts/unread-count*', async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ code: 0, message: 'success', data: { count: 1 } }) })
    })
    await page.goto('/dashboard')
    await page.locator('button[aria-label="告警通知"]').click()

    const markAll = page.locator('.alert-panel').getByRole('button', { name: '全部已读' })
    await expect(markAll).toBeVisible()
    const color = await markAll.evaluate((el) => getComputedStyle(el).color)
    const rgb = (color.match(/\d+/g) || []).map(Number)
    expect(rgb.length).toBeGreaterThanOrEqual(3)
    // 浅色主题下面板为浅色底，文字不应接近白色。
    expect(rgb[0] + rgb[1] + rgb[2]).toBeLessThan(600)
  })
})
