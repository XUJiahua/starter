import { expect } from '@playwright/test'

export const fixturePassword = () => process.env.STARTER_E2E_PASSWORD || 'starter-e2e-password'
export const tenantBase = '/api/starter/tenants/alpha'
export async function loginToken(request, username = 'alice') {
  const response = await request.post('/api/base/login', { data: { username, password: fixturePassword() } })
  expect(response.status()).toBe(200)
  return (await response.json()).data.token
}
export async function signIn(page, username = 'alice', path = '/starter/projects?tenant=alpha') {
  await page.goto(`/#${path}`)
  await expect(page).toHaveURL(/#\/login/)
  await page.getByPlaceholder('请输入用户名').fill(username)
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(fixturePassword())
  await page.getByRole('button', { name: /^登\s*录$/ }).click()
  await expect(page).not.toHaveURL(/#\/login(?:\?|$)/)
  await expect.poll(() => page.evaluate(() => localStorage.getItem('token'))).toMatch(/^[A-Za-z0-9_-]{43}$/)
  return { 'x-token': await page.evaluate(() => localStorage.getItem('token')) }
}
export async function json(request, path, headers, method = 'get', data, status = 200) {
  const response = await request[method](path, { headers, ...(data === undefined ? {} : { data }) })
  expect(response.status(), `${method} ${path}`).toBe(status)
  const body = await response.text()
  return body ? JSON.parse(body).data : undefined
}
export async function createRole(request, headers, name, permissions = { 'projects.read': 'own' }) {
  return (await json(request, `${tenantBase}/roles`, headers, 'post', { name, enabled: true, permissions, reason: 'disposable browser acceptance' })).after
}
export async function freshAccount(page, headers, stem) {
  const username = `browser.${stem}.${Date.now().toString(36)}`
  const account = await json(page.request, `${tenantBase}/accounts`, headers, 'post', { username, displayName: username, email: `${username}@example.test`, reason: 'disposable browser acceptance' })
  // The server generates the temporary password and returns it once.
  expect(account.temporaryPassword).toMatch(/^.{24}$/)
  return { ...account, username }
}
export async function addThroughUI(page, account, roleName) {
  await page.getByRole('button', { name: '添加成员', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: '添加成员', exact: true })
  await dialog.getByLabel('显示名或邮箱', { exact: true }).fill(account.email)
  await dialog.getByRole('button', { name: '搜索账号', exact: true }).click()
  await dialog.getByRole('radio').check()
  if (roleName) await dialog.getByRole('checkbox', { name: roleName, exact: true }).check()
  await dialog.getByLabel('加入原因', { exact: true }).fill('browser reviewed membership')
  return dialog
}
export const memberRow = (page, name) => page.getByRole('row').filter({ hasText: name })
export async function memberState(page, drawer, action) {
  const trigger = drawer.getByRole('button', { name: action, exact: true })
  await expect(trigger).toBeEnabled()
  await drawer.getByLabel('变更原因', { exact: true }).fill(`browser ${action}`)
  await trigger.click()
  const confirmation = page.getByRole('dialog', { name: action, exact: true })
  const response = page.waitForResponse(r => new URL(r.url()).pathname.startsWith('/api' + tenantBase + '/members/') && r.request().method() === (action === '移除成员' ? 'DELETE' : 'PATCH'))
  await confirmation.getByRole('button', { name: '确认', exact: true }).click()
  expect((await response).status()).toBe(200)
  await expect(confirmation).toBeHidden()
  if (action === '移除成员') await expect(drawer).toBeHidden()
  else await expect(drawer.getByRole('button', { name: action === '停用成员' ? '启用成员' : '停用成员', exact: true })).toBeEnabled()
}
