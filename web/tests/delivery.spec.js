import { signOut } from './helpers/account.js'
import { test, expect } from '@playwright/test'
import { readFileSync } from 'node:fs'
// Row actions live in a per-record menu whose trigger names the record.
async function rowAction(page, name, action) {
  await page.getByRole('button', { name: `“${name}”的更多操作`, exact: true }).filter({ visible: true }).click()
  await page.getByRole('menuitem', { name: action, exact: true }).filter({ visible: true }).click()
}
const password = process.env.STARTER_E2E_PERSONAS ? JSON.parse(readFileSync(process.env.STARTER_E2E_PERSONAS, 'utf8')).password : 'starter-delivery-ci-password'
async function login(page, username = 'delivery.alice') {
  await page.goto('/')
  await expect(page).toHaveURL(/#\/login\?redirect=/)
  await page.getByPlaceholder('请输入用户名').fill(username)
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(password)
  await page.getByRole('button', { name: /登\s*录/ }).click()
  await expect(page.getByRole('heading', { name: '工作台' })).toBeVisible()
}
const headers = async (page) => ({ 'x-token': await page.evaluate(() => localStorage.getItem('token')) })
test('release frontend at root uses real API and private customer CRUD', async ({ page }) => {
  const errors = []
  page.on('pageerror', (error) => errors.push(error.message))
  const response = await page.goto('/')
  expect(response.headers()['content-security-policy']).toContain("script-src 'self'")
  await login(page)
  expect((await page.context().cookies()).filter((cookie) => cookie.name === 'x-token')).toEqual([])
  await page.goto('/#/starter/customers')
  await expect(page.getByRole('heading', { name: '客户管理' })).toBeVisible()
  await expect(page.getByRole('cell', { name: 'Restore customer', exact: true })).toBeVisible()
  await page.getByRole('button', { name: '新建客户' }).click()
  await page.getByRole('dialog').getByRole('textbox', { name: '客户名称' }).fill('Release browser customer')
  await page.getByRole('dialog').getByRole('textbox', { name: '联系方式' }).fill('private-contact-ci')
  await page.getByRole('dialog').getByRole('button', { name: '保存', exact: true }).click()
  const row = page.getByRole('row').filter({ has: page.getByRole('cell', { name: 'Release browser customer', exact: true }) })
  await expect(row).toBeVisible()
  await rowAction(page, 'Release browser customer', '删除')
  await page.getByRole('dialog').getByRole('button', { name: '删除', exact: true }).click()
  await expect(row).toHaveCount(0)
  const files = await page.request.get('/api/starter/tenants/alpha/attachments', { headers: await headers(page) })
  const attachment = (await files.json()).data.find((item) => item.name === 'restore-ci.txt')
  expect(attachment).toBeTruthy()
  const content = await page.request.get(`/api/starter/tenants/alpha/attachments/${attachment.id}/content`, { headers: await headers(page) })
  expect(content.status()).toBe(200)
  expect(await content.text()).toBe('private-attachment-ci\n')
  expect(errors).toEqual([])
})
test('runtime grants preserve read-only membership and no implicit access', async ({ page }) => {
  await login(page, 'delivery.reader')
  await page.goto('/#/starter/customers')
  await expect(page.getByRole('cell', { name: 'Restore customer', exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: '新建客户' })).toBeDisabled()
  expect((await page.request.post('/api/starter/tenants/alpha/customers', { headers: await headers(page), data: { name: 'deny', phone: '' } })).status()).toBe(403)
})
test('ungranted account stays empty and local logout revokes the old token', async ({ page }) => {
  await login(page, 'delivery.ungranted')
  await expect(page.getByText('当前租户尚无可用业务，请联系管理员。')).toBeVisible()
  const auth = await headers(page)
  expect((await page.request.get('/api/starter/tenants/alpha/projects', { headers: auth })).status()).toBe(403)
  await signOut(page)
  await expect(page).toHaveURL(/#\/login/)
  expect((await page.request.get('/api/starter/me', { headers: auth })).status()).toBe(401)
})
