import { test, expect } from '@playwright/test'
import { readFileSync } from 'node:fs'
// Row actions live in a per-record menu whose trigger names the record.
async function rowAction(page, name, action) {
  await page.getByRole('button', { name: `“${name}”的更多操作`, exact: true }).filter({ visible: true }).click()
  await page.getByRole('menuitem', { name: action, exact: true }).filter({ visible: true }).click()
}
const fixturePassword = process.env.STARTER_E2E_PERSONAS ? JSON.parse(readFileSync(process.env.STARTER_E2E_PERSONAS, 'utf8')).password : 'shell-fixture-password'
async function login(page, username = 'alice') {
  await page.goto('/'); await expect(page).toHaveURL(/#\/login/)
  await page.getByPlaceholder('请输入用户名').fill(`shell.${username}`)
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(fixturePassword)
  await page.getByRole('button', { name: /登\s*录/ }).click()
  await expect(page.getByRole('heading', { name: '工作台' })).toBeVisible()
}
test('fresh embedded application discovers generated module and performs domain command', async ({ page }) => {
  const admin = []; page.on('request', (r) => { if (/getMenu|getUserInfo/.test(r.url())) admin.push(r.url()) })
  await login(page)
  await page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '库存任务管理' }).click()
  await page.getByRole('button', { name: '新建库存任务' }).click()
  await page.getByRole('dialog').getByRole('spinbutton', { name: '库存量' }).fill('3')
  await page.getByRole('dialog').getByRole('button', { name: '保存' }).click()
  await expect(page.getByRole('dialog')).toBeHidden()
  const row = page.getByRole('row').filter({ has: page.getByRole('cell', { name: '3', exact: true }) })
  await row.getByRole('button', { name: '启用库存任务', exact: true }).click()
  await expect(row.getByRole('cell', { name: '是', exact: true })).toBeVisible()
  await page.getByRole('combobox', { name: '当前租户' }).press('Enter')
  await page.getByRole('option', { name: 'beta', exact: true }).click()
  await expect(row).toHaveCount(0); expect(admin).toEqual([])
  await page.reload(); await expect(page.getByRole('heading', { name: '库存任务管理' })).toBeVisible()
})
test('fresh read-only account sees disabled mutation controls', async ({ page }) => {
  await login(page, 'reader')
  await page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '库存任务管理' }).click()
  await expect(page.getByRole('button', { name: '新建库存任务' })).toBeDisabled()
  await expect(page.getByRole('button', { name: '启用库存任务', exact: true }).first()).toBeDisabled()
})
test('fresh write-only account can create project without list request', async ({ page }) => {
  await login(page, 'writer'); let lists = 0
  page.on('request', (r) => { if (r.method() === 'GET' && /\/projects(?:\?|$)/.test(r.url())) lists++ })
  await page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '项目管理' }).click()
  await page.getByRole('button', { name: '新建项目' }).click()
  await page.getByRole('dialog').getByRole('textbox', { name: '项目名称' }).fill('嵌入应用只写项目')
  await page.getByRole('dialog').getByRole('button', { name: '保存' }).click()
  await expect(page.getByRole('dialog')).toBeHidden(); expect(lists).toBe(0)
  await expect(page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '库存任务管理' })).toHaveCount(0)
})

test('fresh embedded workorder page uses Chinese captions and identifiable unknown status', async ({ page }) => {
  await login(page)
  await page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '工单管理', exact: true }).click()
  await page.getByRole('button', { name: '新建工单' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: '标题' }).fill('嵌入应用中文状态工单')
  const createdResponse = page.waitForResponse((res) => res.request().method() === 'POST' && res.url().endsWith('/workorders'))
  await dialog.getByRole('button', { name: '保存', exact: true }).click()
  const record = (await (await createdResponse).json()).data
  expect(record.status).toBe('open')
  const row = page.getByRole('row').filter({ hasText: '嵌入应用中文状态工单' })
  await expect(row.getByRole('cell', { name: '待处理', exact: true })).toBeVisible()
  let inject = true
  await page.route('**/api/starter/tenants/alpha/workorders*', async (route) => {
    if (!inject || route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch(); const body = await response.json()
    body.data = body.data.map((item) => item.id === record.id ? { ...item, status: 'future_paused' } : item)
    await route.fulfill({ response, json: body })
  })
  await page.getByRole('button', { name: '刷新数据', exact: true }).click()
  await expect(row.getByRole('cell', { name: '未知状态（future_paused）', exact: true })).toBeVisible()
  await rowAction(page, '嵌入应用中文状态工单', '编辑')
  const hint = dialog.locator('.enum-hint')
  await expect(hint).toHaveText('未知状态（future_paused）')
  await expect(hint).toBeVisible()
  const hintId = await hint.getAttribute('id')
  expect(hintId).toBeTruthy()
  await expect(dialog.getByRole('combobox', { name: '状态' })).toHaveAttribute('aria-describedby', new RegExp('(^| )' + hintId + '( |$)'))
  await page.evaluate(() => document.fonts.ready)
  await page.screenshot({ path: test.info().outputPath('embedded-unknown-status.png'), animations: 'disabled' })
  const statusField = dialog.getByRole('combobox', { name: '状态' })
  await statusField.press('Enter')
  const listboxId = await statusField.getAttribute('aria-controls')
  expect(listboxId).toBeTruthy()
  const options = page.locator(`[id="${listboxId}"]`)
  await expect(options).toHaveAttribute('role', 'listbox')
  for (const label of ['待处理', '处理中', '已关闭']) await expect(options.getByRole('option', { name: label, exact: true })).toBeVisible()
  await options.getByRole('option', { name: '已关闭', exact: true }).click()
  await expect(dialog.getByRole('combobox', { name: '状态' })).toHaveAttribute('aria-describedby', /-status-help$/)
  inject = false
  const updatedResponse = page.waitForResponse((res) => res.request().method() === 'PATCH' && res.url().endsWith(`/workorders/${record.id}`))
  await dialog.getByRole('button', { name: '保存', exact: true }).click()
  const updated = await updatedResponse
  expect(updated.ok()).toBe(true); expect(updated.request().postDataJSON().status).toBe('closed')
  expect((await updated.json()).data.status).toBe('closed')
  await expect(dialog).toBeHidden()
  await expect(row.getByRole('cell', { name: '已关闭', exact: true })).toBeVisible()
})
