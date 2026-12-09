import { test, expect } from '@playwright/test'
import { readFileSync } from 'node:fs'
const personas = JSON.parse(readFileSync(process.env.STARTER_E2E_PERSONAS, 'utf8'))
async function login(page, user = 'alice') {
  await page.goto('/#/starter/qualitytasks?tenant=alpha')
  await page.getByPlaceholder('请输入用户名').fill(personas.usernames[user])
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(personas.password)
  await page.getByRole('button', { name: /登\s*录/ }).click()
  await expect(page.getByRole('heading', { name: '产品质量任务管理', exact: true })).toBeVisible()
}
async function create(page, count) {
  const token = await page.evaluate(() => localStorage.getItem('token'))
  const rows = []
  for (let i = 0; i < count; i++) {
    const response = await page.request.post('/api/starter/tenants/alpha/qualitytasks', { headers: { 'x-token': token }, data: { title: `Subset ${String(i).padStart(2, '0')}`, status: 'open', priority: 1, urgent: false } })
    expect(response.status()).toBe(200); rows.push((await response.json()).data)
  }
  return rows
}
test('R1 SP1 legal columns subset retains a real desktop read-only detail link', async ({ page, browser }) => {
  await page.setViewportSize({ width: 1280, height: 900 })
  await login(page)
  const [record] = await create(page, 1)
  const context = await browser.newContext({ baseURL: new URL(page.url()).origin, locale: 'zh-CN' })
  try {
    const reader = await context.newPage()
    await login(reader, 'reader')
    const table = reader.getByRole('table')
    // The display field always forms the primary, linked column, even when columns omit it.
    await expect(table.getByRole('columnheader', { name: /任务的完整业务名称与编号说明（必填）/ })).toHaveCount(1)
    await expect(table.getByRole('columnheader', { name: /当前任务的处理状态与异常说明/ })).toHaveCount(1)
    const link = table.getByRole('link', { name: record.title, exact: true })
    await expect(link).toBeVisible()
    await reader.screenshot({ path: test.info().outputPath('subset-readonly-desktop-list.png'), fullPage: true, animations: 'disabled' })
    const actualGet = reader.waitForResponse(response => response.request().method() === 'GET' && new URL(response.url()).pathname.endsWith('/qualitytasks/' + record.id))
    await link.click(); expect((await actualGet).status()).toBe(200)
    await expect(reader.getByRole('heading', { name: record.title, exact: true })).toBeVisible()
    await expect(reader.getByRole('complementary').getByRole('button', { name: '编辑', exact: true })).toHaveCount(0)
    await reader.screenshot({ path: test.info().outputPath('subset-readonly-desktop-detail.png'), fullPage: true, animations: 'disabled' })
  } finally { await context.close() }
})
test('R1 SP2 fault-injected-live generated columns subset page failure has no stale range', async ({ page }) => {
  await login(page); await create(page, 41)
  await page.goto('/#/starter/qualitytasks?tenant=alpha&sort=title&offset=0')
  await expect(page.getByRole('status').filter({ hasText: '1–20' })).toBeVisible()
  let read = 0
  await page.route('**/starter/tenants/alpha/qualitytasks?*', async route => {
    if (new URL(route.request().url()).searchParams.get('offset') !== '20') return route.continue()
    const response = await route.fetch(); expect(response.status()).toBe(200); read++
    expect((await response.json()).data).toHaveLength(20)
    await route.fulfill({ status: 500, json: { code: 500, error: { key: 'internal' } } })
  })
  await page.getByRole('button', { name: '下一页', exact: true }).click()
  await expect(page.getByRole('alert')).toBeVisible(); expect(read).toBe(1)
  await expect(page.getByRole('status').filter({ hasText: '21–40' })).toHaveCount(0)
  await expect(page.getByRole('table')).toHaveCount(0)
  await expect(page.getByRole('button', { name: '下一页', exact: true })).toBeDisabled()
  await page.unroute('**/starter/tenants/alpha/qualitytasks?*')
  await page.getByRole('button', { name: '重试', exact: true }).click()
  await expect(page.getByRole('status').filter({ hasText: '21–40' })).toBeVisible()
  await expect(page.getByRole('table').getByRole('link', { name: /^Subset \d\d$/ })).toHaveCount(20)
})
