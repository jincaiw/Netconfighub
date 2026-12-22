import { test, expect, type Page, type Locator } from '@playwright/test'
import { login } from './helpers'

async function shot(page: Page, name: string) {
  const dir = process.env.NCH_QA_SHOTS
  if (dir) await page.screenshot({ path: dir + '/' + name + '.png', animations: 'disabled' })
}
async function fits(element: Locator) {
  await expect(element).toBeVisible()
  await expect
    .poll(() =>
      element.evaluate((e) => {
        const box = e.getBoundingClientRect()
        return (
          box.left >= -1 &&
          box.right <= innerWidth + 1 &&
          box.top >= -1 &&
          box.bottom <= innerHeight + 1 &&
          e.scrollWidth <= e.clientWidth + 1
        )
      }),
    )
    .toBe(true)
}

test('桌面侧栏折叠后切换到移动端，品牌和菜单完整、退出抽屉焦点归位', async ({ page }) => {
  await page.setViewportSize({ width: 972, height: 882 })
  await login(page)
  await expect(page.locator('.stat small')).toHaveCount(4)
  for (const width of [901, 952, 972, 1026, 1200]) {
    await page.setViewportSize({ width, height: 882 })
    await expect
      .poll(
        () =>
          page.locator('.stat small').evaluateAll((labels) =>
            labels.every((label) => {
              const range = document.createRange()
              range.selectNodeContents(label)
              const fontSize = parseFloat(getComputedStyle(label).fontSize)
              return (
                range.getBoundingClientRect().height < fontSize * 1.8 &&
                label.scrollWidth <= label.clientWidth
              )
            }),
          ),
        { message: '仪表盘卡片说明应完整占一行 ' + width },
      )
      .toBe(true)
    if (width === 952) await shot(page, 'mid-dashboard')
  }
  await page.setViewportSize({ width: 972, height: 882 })
  await page.route('**/api/v1/failed-devices*', (route) =>
    route.fulfill({
      json: {
        code: 0,
        data: {
          items: [
            {
              id: 1,
              enabled: true,
              name: 'BranchSwitch-01',
              ip: '192.0.2.10',
              last_backup_at: '2026-10-06T14:23:07Z',
              last_backup_status: 'failed',
              last_failure_reason:
                'SSH 主机密钥策略不可用: 未配置 NCH_SSH_KNOWN_HOSTS；如确需跳过校验请显式设置 NCH_SSH_ALLOW_INSECURE=true',
            },
          ],
          total: 1,
        },
      },
    }),
  )
  await page.goto('/failed')
  const nav = page.getByRole('navigation', { name: '主导航' })
  const brand = page.locator('.brand')
  await expect(nav.getByRole('button')).toHaveCount(7)
  await expect(page.locator('.nav-label')).toHaveCount(0)
  await expect(nav.locator('[aria-current="page"]')).toHaveText('失败设备')
  await expect(page.getByText('2026-10-06 22:23:07')).toBeVisible()
  await fits(brand)
  const reason = page.locator('.failure-reason')
  await expect(reason).toContainText('指向已核验的 known_hosts 文件')
  await expect(reason).not.toContainText('NCH_SSH_ALLOW_INSECURE')
  await fits(page.getByRole('button', { name: '重试备份' }))
  await shot(page, 'desktop')
  await page.setViewportSize({ width: 1026, height: 882 })
  await page.getByRole('button', { name: '折叠侧栏' }).click()
  await expect(brand.locator('small')).toHaveCount(0)
  await expect(nav.getByRole('button', { name: '失败设备' })).toHaveAttribute('title', '失败设备')
  await expect
    .poll(() =>
      page.evaluate(() => {
        const center = (selector: string) => {
          const box = document.querySelector(selector)!.getBoundingClientRect()
          return box.left + box.width / 2
        }
        return Math.max(
          ...['.brand-mark', '.nav-item svg', '.avatar'].map((s) =>
            Math.abs(center(s) - center('.sidebar')),
          ),
        )
      }),
    )
    .toBeLessThanOrEqual(1)
  await shot(page, 'compact')
  for (const width of [737, 700, 390, 320]) {
    await page.setViewportSize({ width, height: 882 })
    const menu = page.getByRole('button', { name: '打开导航' })
    await menu.click()
    const close = page.getByRole('button', { name: '关闭导航' })
    await expect(close).toBeFocused()
    await expect(nav.getByRole('button')).toHaveCount(7)
    await expect(nav).toContainText('系统设置')
    await expect(brand.locator('small')).toHaveText('设备配置管理平台')
    await fits(brand)
    await fits(brand.locator('strong'))
    await fits(close)
    if (width === 737) await shot(page, 'drawer')
    await page.keyboard.press('Escape')
    await expect(menu).toBeFocused()
    await expect(nav).toHaveCount(0)
  }
  await page.setViewportSize({ width: 972, height: 882 })
  await page.getByRole('button', { name: '展开侧栏' }).click()
  await expect(brand.locator('small')).toBeVisible()
})

test('搜索列表按内容收缩、支持键盘跳转，新增基线弹窗独立管理焦点', async ({ page }) => {
  await page.setViewportSize({ width: 737, height: 882 })
  await login(page)
  const search = page.getByRole('button', { name: '快速跳转' })
  await search.click()
  const dialog = page.getByRole('dialog', { name: '全局搜索' })
  const input = dialog.getByLabel('搜索页面')
  await expect(input).toBeFocused()
  await fits(dialog)
  await shot(page, 'search')
  const full = (await dialog.boundingBox())!.height
  expect(full).toBeLessThanOrEqual(550)
  await input.fill('无此页面')
  await expect(dialog.getByRole('status')).toHaveText('没有匹配的页面')
  expect((await dialog.boundingBox())!.height).toBeLessThan(full / 2)
  await page.keyboard.press('Escape')
  await expect(search).toBeFocused()
  await page.keyboard.press('Control+k')
  await expect(input).toBeFocused()
  await input.press('ArrowDown')
  await input.press('Enter')
  await expect(page).toHaveURL(/\/devices$/)
  await search.click()
  await input.fill('基线')
  await input.press('Enter')
  await expect(page).toHaveURL(/\/baselines$/)
  const add = page.getByRole('button', { name: '新增基线' })
  await add.focus()
  await add.press('Enter')
  const create = page.getByRole('dialog', { name: '新增基线' })
  await fits(create)
  await shot(page, 'baseline')
  await page.keyboard.press('Control+k')
  await expect(dialog).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(create).toHaveCount(0)
  await expect(add).toBeFocused()
})

test('七个页面在窄屏和深色主题下无页面级溢出，接口失败可原地恢复', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await login(page)
  await page.getByRole('button', { name: '切换深色主题' }).click()
  const mock = '**/api/v1/baselines*'
  await page.route(mock, (route) =>
    route.fulfill({ status: 503, json: { code: 503, message: '暂时不可用' } }),
  )
  await page.goto('/baselines')
  await expect(page.getByRole('alert')).toContainText('暂时不可用')
  await page.unroute(mock)
  await page.getByRole('button', { name: '重新加载' }).click()
  await expect(page.locator('table')).toBeVisible()
  await expect(page.getByRole('alert')).toHaveCount(0)
  for (const path of [
    'dashboard',
    'devices',
    'failed',
    'alerts',
    'baselines',
    'audit-logs',
    'settings',
  ]) {
    await page.goto('/' + path)
    await expect(page.locator('html')).toHaveClass(/dark/)
    await expect(page.locator('main h1')).toBeVisible()
    await expect(page.locator('main .loading-state')).toHaveCount(0)
    for (const width of [320, 390, 737, 972]) {
      await page.setViewportSize({ width, height: 844 })
      await expect
        .poll(() => page.evaluate(() => document.documentElement.scrollWidth - innerWidth), {
          message: path + ' ' + width,
        })
        .toBeLessThanOrEqual(1)
      if (width === 390) await shot(page, 'dark-' + path)
    }
  }
})
