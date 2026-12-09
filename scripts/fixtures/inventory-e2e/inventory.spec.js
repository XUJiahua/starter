import { test, expect } from '@playwright/test'
import { readFileSync } from 'node:fs'
const personas = JSON.parse(readFileSync(process.env.STARTER_E2E_PERSONAS, 'utf8'))
async function login(page, user = 'alice') {
  await page.goto('/#/starter/inventory?tenant=alpha')
  await page.getByPlaceholder('请输入用户名').fill(personas.usernames[user])
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(personas.password)
  await page.getByRole('button', { name: /登\s*录/ }).click()
  await expect(page.getByRole('heading', { name: '库存管理', exact: true })).toBeVisible()
}
async function useLanguage(page, language) {
  // Language is switched from the global entry only; narrow layouts keep it in the tools disclosure.
  const tools = page.locator('details.starter-tools-disclosure > summary')
  const narrow = await tools.isVisible()
  if (narrow) await tools.click()
  await page.getByRole('combobox', { name: /^(语言|Language)$/ }).selectOption(language)
  if (narrow) await tools.click()
}
for (const width of [1280, 320]) test(`no-enum default product boolean filter, detail and bilingual CRUD at ${width}`, async ({ page }) => {
  await page.setViewportSize({ width, height: 900 })
  await login(page)
  await expect(page.getByRole('searchbox')).toHaveCount(0)
  await useLanguage(page, 'en-US')
  await page.getByRole('button', { name: 'New Inventory', exact: true }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('combobox', { name: 'Language', exact: true })).toHaveCount(0)
  await dialog.getByRole('spinbutton', { name: 'Stock level', exact: true }).fill('0')
  await expect(dialog.getByRole('switch', { name: 'Enabled', exact: true })).not.toBeChecked()
  const created = page.waitForResponse(response => response.request().method() === 'POST' && response.url().endsWith('/inventory'))
  await dialog.getByRole('button', { name: 'Save', exact: true }).click()
  const response = await created
  expect(response.status()).toBe(200)
  const record = (await response.json()).data
  expect(record.stock).toBe(0); expect(record.enabled).toBe(false)
  await expect(dialog).toBeHidden()
  // Filters apply as soon as they change.
  await page.getByRole('combobox', { name: 'Enabled', exact: true }).selectOption('true')
  await expect(page).toHaveURL(/filter.enabled=true/)
  await expect(page.getByRole('link', { name: /Inventory ·/ }).filter({ visible: true })).toHaveCount(0)
  await page.getByRole('combobox', { name: 'Enabled', exact: true }).selectOption('false')
  await expect(page).toHaveURL(/filter.enabled=false/)
  const detail = page.getByRole('link', { name: /Inventory ·/ })
  await detail.filter({ visible: true }).click()
  await expect(page.getByRole('heading', { name: /^Inventory · / })).toBeVisible()
  await page.getByRole('main').locator('summary', { hasText: 'Record information' }).click()
  await expect(page.getByRole('button', { name: `Copy identifier ${record.id}`, exact: true })).toBeVisible()
  await page.getByRole('main').getByRole('button', { name: 'Edit', exact: true }).click()
  await dialog.getByRole('spinbutton', { name: 'Stock level', exact: true }).fill('3')
  let updates = 0
  page.on('request', request => { if (request.method() === 'PATCH' && request.url().includes('/inventory/')) updates++ })
  await dialog.getByRole('switch', { name: 'Enabled', exact: true }).press('Enter')
  await expect(dialog.getByRole('switch', { name: 'Enabled', exact: true })).toBeChecked()
  expect(updates).toBe(0)
  await dialog.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(dialog).toBeHidden()
  expect(updates).toBe(1)
  if (width >= 1024) await page.getByRole('button', { name: 'Close details', exact: true }).click()
  else await page.getByRole('link', { name: 'Back to Inventory', exact: true }).click()
  await expect(page).toHaveURL(/filter.enabled=false/)
  await expect(detail.filter({ visible: true })).toHaveCount(0)
})
test('no-enum read-only default deep link keeps actions unavailable', async ({ page }) => {
  await login(page)
  const token = await page.evaluate(() => localStorage.getItem('token'))
  const response = await page.request.post('/api/starter/tenants/alpha/inventory', { headers: { 'x-token': token }, data: { stock: 5, enabled: true } })
  expect(response.status()).toBe(200)
  const record = (await response.json()).data
  // Authenticate a separate read-only persona; never infer read rights from creation.
  const signedIn = await page.request.post('/api/base/login', { data: { username: personas.usernames.reader, password: personas.password } })
  expect(signedIn.status()).toBe(200)
  await page.evaluate(token => { localStorage.setItem('token', token) }, (await signedIn.json()).data.token)
  await page.goto(`/#/starter/inventory/${record.id}?tenant=alpha`)
  await page.reload()
  await expect(page.getByRole('heading', { name: /^库存 · / })).toBeVisible()
  await expect(page.getByRole('main').getByRole('button', { name: '编辑', exact: true })).toHaveCount(0)
  await expect(page.getByRole('main').getByRole('button', { name: '删除', exact: true })).toHaveCount(0)
})
