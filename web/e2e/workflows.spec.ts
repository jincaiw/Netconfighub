import { test, expect, type Page, type Locator } from '@playwright/test'
import { readFile } from 'node:fs/promises'
import { login, getAuthToken, deleteDevice, deleteGroup, createDevice } from './helpers'
import { startSwitch } from './switch'

const button = (parent: Page | Locator, name: string) =>
  parent.getByRole('button', { name, exact: true })
const tab = (page: Page, name: string) => page.getByRole('tab', { name })
const dialog = (page: Page, name: string) => page.getByRole('dialog', { name, exact: true })
const row = (page: Page, text: string) => page.getByRole('row').filter({ hasText: text })
async function downloaded(page: Page, control: Locator) {
  const event = page.waitForEvent('download')
  await control.click()
  const download = await event
  expect(await download.failure()).toBeNull()
  return readFile(await download.path(), 'utf8')
}
async function save(page: Page, name: string) {
  const form = dialog(page, name)
  await button(form, '保存').click()
  await expect(form).toBeHidden()
}

test('分组、设备、手动与分组拉取、历史回放、比对下载、基线偏差和告警', async ({ page }) => {
  test.setTimeout(60000)
  const token = await getAuthToken()
  const router = await startSwitch()
  const name = 'E2E-Loopback'
  const group = '华东测试'
  let deviceId = 0,
    groupId = 0
  try {
    await login(page)
    await button(page, '设备管理').click()
    await button(page, '分组管理').click()
    const manager = dialog(page, '分组管理')
    await manager.getByLabel('分组名称').fill(group)
    await manager.getByLabel('分组描述').fill('待修改')
    const created = page.waitForResponse(
      (res) => res.url().endsWith('/groups') && res.request().method() === 'POST',
    )
    await button(manager, '新增分组').click()
    groupId = (await (await created).json()).data.id
    await button(row(page, group), '编辑').click()
    await manager.getByLabel('分组描述').fill('本机模拟')
    await button(manager, '保存分组').click()
    await expect(row(page, group)).toContainText('本机模拟')
    await button(manager, '关闭').click()
    await page.getByLabel('筛选分组').selectOption({ label: group })
    await button(page, '添加设备').click()
    const form = dialog(page, '添加设备')
    await form.getByLabel('设备名称').fill(name)
    await form.getByLabel('IP 地址').fill('127.0.0.1')
    await expect(form.getByLabel('所属分组')).toHaveValue(String(groupId))
    await form.getByLabel('连接协议').selectOption('telnet')
    await expect(form.getByLabel('端口')).toHaveValue('23')
    await form.getByLabel('端口').fill(String(router.port))
    await form.getByLabel('用户名').fill('test-user')
    await form.getByLabel('密码', { exact: true }).fill('test-pass')
    await form.getByLabel('备份间隔').fill('0s')
    await button(form, '保存').click()
    await expect(form.getByRole('alert')).toBeVisible()
    await form.getByLabel('备份间隔').fill('1h')
    const posted = page.waitForResponse(
      (res) => res.url().endsWith('/devices') && res.request().method() === 'POST',
    )
    await save(page, '添加设备')
    deviceId = (await (await posted).json()).data.id
    await button(page, name).click()
    await expect(page.getByText('暂无配置数据')).toBeVisible()
    const tasks = page.locator('.task-item')
    await button(page, '触发备份').click()
    await expect(tasks.first()).toContainText('成功', { timeout: 11500 })
    await expect(tasks.first()).toContainText('结束')
    expect(router.state.commands).toContain('terminal length 0')
    await tab(page, '最新配置').click()
    await expect(page.locator('.config-viewer')).toContainText('branch-one')
    await expect(page.locator('.config-viewer')).not.toContainText('fixture-secret')
    await button(page, '触发备份').click()
    await expect(tasks).toHaveCount(2, { timeout: 8000 })
    await expect(tasks.first()).toContainText('成功', { timeout: 8000 })
    await tab(page, '历史版本').click()
    await expect(page.locator('tbody tr')).toHaveCount(1)
    await button(page, '基线管理').click()
    await button(page, '新增基线').click()
    const baseline = dialog(page, '新增基线')
    await baseline.getByLabel('作用域').selectOption('group')
    await baseline.getByLabel('目标分组').selectOption({ label: group })
    await baseline.getByLabel('配置内容').fill('hostname initial')
    await save(page, '新增基线')
    await button(row(page, group), '编辑').click()
    await dialog(page, '编辑基线').getByLabel('配置内容').fill('hostname branch-one')
    await save(page, '编辑基线')
    await expect(row(page, group)).toContainText('branch-one')
    router.state.config = 'hostname branch-two\r\npassword newer-secret'
    await button(page, '设备管理').click()
    await button(page, '分组管理').click()
    await button(manager.getByRole('row').filter({ hasText: group }), '分组备份').click()
    await button(dialog(page, '备份分组'), '备份').click()
    await expect(manager).toContainText('分组备份已提交')
    await expect(dialog(page, '备份分组')).toBeHidden()
    await button(manager, '关闭').click()
    await button(page, name).click()
    await tab(page, '备份记录').click()
    await expect(tasks).toHaveCount(3, { timeout: 8000 })
    await expect(tasks.first()).toContainText('成功', { timeout: 8000 })
    expect(router.state.backups).toBe(3)
    await button(tasks.last(), '查看配置').click()
    await expect(dialog(page, '备份配置')).toContainText('branch-one')
    await expect(dialog(page, '备份配置')).not.toContainText('fixture-secret')
    await page.keyboard.press('Escape')
    await tab(page, '历史版本').click()
    await expect(page.locator('tbody tr')).toHaveCount(2)
    await page.getByLabel('源版本').selectOption({ index: 2 })
    await page.getByLabel('目标版本').selectOption({ index: 1 })
    await button(page, '比对').click()
    const comparison = dialog(page, '配置比对结果')
    await expect(comparison).toContainText('branch-two')
    const diff = await downloaded(page, button(comparison, '下载差异'))
    expect(diff).toContain('branch-one')
    expect(diff).toContain('branch-two')
    expect(diff).not.toContain('-secret')
    await page.keyboard.press('Escape')
    await tab(page, '基线偏差').click()
    await expect(page.locator('.deviation-item').first()).toContainText('branch-two')
    const csv = await downloaded(page, button(page, '导出偏差'))
    expect(csv).toContain('branch-two')
    expect(csv).not.toContain('newer-secret')
    await button(page, '告警管理').click()
    await button(row(page, name).first(), '标记已读').click()
    await expect(row(page, name).first()).toContainText('已读')
    await button(page, '全部已读').click()
    await expect(page.locator('.unread-text')).toHaveCount(0)
    await button(row(page, name).first(), '删除').click()
    await button(dialog(page, '删除告警'), '取消').click()
    await button(row(page, name).first(), '删除').click()
    await button(dialog(page, '删除告警'), '删除').click()
    await expect(row(page, name)).toHaveCount(0)
    await button(page, '审计日志').click()
    await expect(page.locator('tbody tr').first()).toBeVisible()
  } finally {
    if (deviceId) await deleteDevice(token, deviceId)
    if (groupId) await deleteGroup(token, groupId)
    await router.close()
  }
})

test('设备推送模式不可拉取，上传账号创建、禁用、启用、口令重置、撤销', async ({ page }) => {
  const token = await getAuthToken()
  const name = 'E2E-Push'
  await login(page)
  await button(page, '设备管理').click()
  await button(page, '添加设备').click()
  const form = dialog(page, '添加设备')
  await form.getByLabel('设备名称').fill(name)
  await form.getByLabel('IP 地址').fill('192.0.2.220')
  await form.getByLabel('采集模式').selectOption('sftp_push')
  await expect(form.getByLabel('用户名')).toHaveCount(0)
  const posted = page.waitForResponse(
    (res) => res.url().endsWith('/devices') && res.request().method() === 'POST',
  )
  await save(page, '添加设备')
  const deviceId = (await (await posted).json()).data.id
  try {
    await button(page, name).click()
    await expect(button(page, '触发备份')).toBeDisabled()
    await tab(page, 'SFTP 上传').click()
    await expect(page.getByText(/服务已启用/)).toBeVisible()
    await button(page, '创建上传账号').click()
    const secret = dialog(page, '上传账号口令')
    const first = await secret.locator('code').innerText()
    expect(first.length).toBeGreaterThan(12)
    await button(secret, '已保存').click()
    await button(page, '禁用账号').click()
    await button(page, '启用账号').click()
    await expect(button(page, '禁用账号')).toBeVisible()
    await button(page, '重置口令').click()
    await button(dialog(page, '重置上传口令'), '确认').click()
    expect((await secret.locator('code').innerText()) !== first).toBeTruthy()
    await button(secret, '已保存').click()
    await button(page, '撤销账号').click()
    await button(dialog(page, '撤销上传账号'), '取消').click()
    await button(page, '撤销账号').click()
    await button(dialog(page, '撤销上传账号'), '确认').click()
    await expect(button(page, '创建上传账号')).toBeVisible()
  } finally {
    await deleteDevice(token, deviceId)
  }
})

test('连接失败重试耗尽后从失败页恢复，验证禁用及定时采集', async ({ page }) => {
  const token = await getAuthToken()
  const temporary = await startSwitch()
  await temporary.close()
  const device = await createDevice(token, {
    name: 'E2E-recover',
    ip: '127.0.0.1',
    protocol: 'telnet',
    port: temporary.port,
    username: 'test-user',
    password: 'test-pass',
    vendor: 'cisco',
    model: 'ios',
    backup_interval: '1h',
  })
  let router: Awaited<ReturnType<typeof startSwitch>> | undefined
  try {
    await login(page)
    await page.goto('/devices/' + device.id)
    const before = Date.now()
    await button(page, '触发备份').click()
    const task = page.locator('.task-item').first()
    await expect(task.locator('.badge')).toHaveText('失败', { timeout: 12000 })
    expect(Date.now() - before).toBeGreaterThanOrEqual(1000)
    await expect(task).toContainText('失败尝试 2 次')
    await button(page, '失败设备').click()
    router = await startSwitch(temporary.port)
    await button(row(page, device.name), '重试备份').click()
    await expect.poll(() => router!.state.backups).toBe(1)
    await expect(row(page, device.name)).toHaveCount(0, { timeout: 7000 })
    await button(page, '设备管理').click()
    await button(row(page, device.name), '编辑').click()
    await dialog(page, '编辑设备').getByLabel('备份间隔').fill('2s')
    await save(page, '编辑设备')
    await expect.poll(() => router!.state.backups, { timeout: 6500 }).toBeGreaterThan(1)
    await button(page, device.name).click()
    await button(page, '禁用设备').click()
    await expect(button(page, '触发备份')).toBeDisabled()
    const count = router.state.backups
    // Observe a full scheduling interval while disabled.
    await new Promise((resolve) => setTimeout(resolve, 2300))
    expect(router.state.backups).toBe(count)
    await button(page, '启用设备').click()
    await expect.poll(() => router!.state.backups).toBeGreaterThan(count)
  } finally {
    await deleteDevice(token, device.id)
    await router?.close()
  }
})
