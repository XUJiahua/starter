import { test, expect } from '@playwright/test'
import { execFileSync, spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { json } from './helpers/identity.js'
import { observeProvisioningNavigation } from './helpers/provisioning-observation.js'
let state, binary, adminHeaders
const server = fileURLToPath(new URL('../../server/', import.meta.url))
const temporaryPassword = 'browser-test-only-initial-password', password = 'browser-test-only-formal-password'
const cli = (command, args = [], extraEnv = {}) => execFileSync(binary, [command, '-driver', 'sqlite', ...args], { env: { ...process.env, STARTER_DATABASE_DSN: state.dsn, ...extraEnv }, encoding: 'utf8' })
async function rowAction(page, name, action) {
  await page.getByRole('button', { name: `“${name}”的更多操作`, exact: true }).filter({ visible: true }).click()
  await page.getByRole('menuitem', { name: action, exact: true }).filter({ visible: true }).click()
}
test.beforeEach(() => {
  test.setTimeout(90000)
  state = JSON.parse(readFileSync(process.env.STARTER_E2E_PROVISIONING_STATE, 'utf8'))
  binary = join(state.root, 'starterctl')
  execFileSync('go', ['build', '-o', binary, './cmd/starterctl'], { cwd: server, env: process.env })
})

test('fresh production account: reviewed CLI plan, no grants, explicit grant, browser CRUD and safe replay', async ({ page }, testInfo) => {
  // Historical case ID retained. Only first administrator init remains offline; all later onboarding is HTTP.
  test.setTimeout(90000)
  cli('init', ['-username', 'setupadmin', '-display-name', 'Setup administrator', '-password-env', 'PREVIEW_INIT_PASSWORD'], { PREVIEW_INIT_PASSWORD: temporaryPassword })
  const restricted = await json(page.request, '/api/base/login', {}, 'post', { username: 'setupadmin', password: temporaryPassword })
  expect(restricted.nextAction).toBe('changePassword')
  await json(page.request, '/api/starter/platform/accounts', { 'x-token': restricted.token }, 'get', undefined, 401)
  await json(page.request, '/api/starter/auth/change-password', { 'x-token': restricted.token }, 'post', { currentPassword: temporaryPassword, newPassword: password })
  const admin = await json(page.request, '/api/base/login', {}, 'post', { username: 'setupadmin', password })
  adminHeaders = { 'x-token': admin.token }
  const me = await json(page.request, '/api/starter/me', adminHeaders)
  // Administrators cannot choose a temporary password; the server generates and returns it once.
  await json(page.request, '/api/starter/platform/accounts', adminHeaders, 'post', { username: 'firstuser', displayName: 'First user', email: 'first@example.test', temporaryPassword, reason: 'online first account' }, 400)
  const account = await json(page.request, '/api/starter/platform/accounts', adminHeaders, 'post', { username: 'firstuser', displayName: 'First user', email: 'first@example.test', reason: 'online first account' })
  const issued = account.temporaryPassword
  expect(issued).toMatch(/^(?=.*[A-Z])(?=.*[a-z])(?=.*\d)(?=.*[^A-Za-z\d]).{24}$/)
  expect((await json(page.request, `/api/starter/platform/accounts/${account.id}`, adminHeaders)).temporaryPassword).toBeUndefined()
  await page.goto('/#/login')
  await page.getByPlaceholder('请输入用户名').fill('firstuser')
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(issued)
  await page.getByRole('button', { name: /^登\s*录$/ }).click()
  await expect(page.getByRole('heading', { name: '首次登录，请修改临时密码' })).toBeVisible()
  await page.getByLabel('当前临时密码', { exact: true }).fill(issued)
  await page.getByLabel('新密码', { exact: true }).fill(issued)
  await page.getByLabel('再次输入新密码', { exact: true }).fill(issued)
  await page.getByRole('button', { name: '修改密码并重新登录' }).click()
  await expect(page.getByRole('alert')).toHaveText('新密码不能与当前密码（含临时密码）相同')
  await expect(page.getByLabel('当前临时密码', { exact: true })).toHaveValue(issued)
  await page.getByLabel('当前临时密码', { exact: true }).fill('wrong-current-password')
  await page.getByRole('button', { name: '修改密码并重新登录' }).click()
  await expect(page.getByRole('alert')).toHaveText('当前密码不正确')
  await expect(page).toHaveURL(/#\/change-password/)
  await page.getByLabel('当前临时密码', { exact: true }).fill(issued)
  await page.getByLabel('新密码', { exact: true }).fill(password)
  await page.getByLabel('再次输入新密码', { exact: true }).fill(password)
  await page.getByRole('button', { name: '修改密码并重新登录' }).click()
  await expect(page).toHaveURL(/#\/login/)
  await page.getByPlaceholder('请输入用户名').fill('firstuser')
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(password)
  await page.getByRole('button', { name: /^登\s*录$/ }).click()
  await expect(page.getByText('尚未加入任何租户，请联系管理员')).toBeVisible()
  const headers = { 'x-token': await page.evaluate(() => localStorage.getItem('token')) }
  expect((await json(page.request, '/api/starter/me', headers)).account.id).toBe(account.id)
  await page.goto('/#/starter/account')
  await expect(page.getByText('你还不是任何租户的成员。请把账号 ID 发给租户管理员，由其将你加入租户。')).toBeVisible()
  await page.getByRole('button', { name: '修改密码', exact: true }).click()
  await expect(page.getByRole('dialog', { name: '修改密码', exact: true })).toBeVisible()
  await page.getByLabel('当前密码', { exact: true }).fill(password)
  await page.getByLabel('新密码', { exact: true }).fill(password)
  await page.getByRole('button', { name: '修改密码并重新登录' }).click()
  await expect(page.getByRole('alert')).toHaveText('新密码不能与当前密码（含临时密码）相同')
  await page.getByLabel('当前密码', { exact: true }).fill('wrong-current-password')
  await page.getByLabel('新密码', { exact: true }).fill('different-new-password')
  await page.getByRole('button', { name: '修改密码并重新登录' }).click()
  await expect(page.getByRole('alert')).toHaveText('当前密码不正确')
  await expect(page).toHaveURL(/#\/starter\/account/)
  await expect(page.getByLabel('当前密码', { exact: true })).toHaveValue('wrong-current-password')
  await expect(page.getByLabel('新密码', { exact: true })).toHaveValue('different-new-password')
  expect((await json(page.request, '/api/starter/me', headers)).account.id).toBe(account.id)
  for (const endpoint of ['/api/starter/tenants/alpha/projects', '/api/starter/tenants/alpha/members']) await json(page.request, endpoint, headers, 'get', undefined, 403)
  for (const endpoint of ['/api/user/admin_register', '/api/init/initdb', '/api/starter/account-apply']) await json(page.request, endpoint, headers, 'post', {}, 404)
  await json(page.request, '/api/starter/platform/tenants', adminHeaders, 'post', { id: 'alpha', displayName: 'Alpha', initialOwnerAccountId: me.account.id, reason: 'client-chosen ID refused' }, 400)
  const tenant = await json(page.request, '/api/starter/platform/tenants', adminHeaders, 'post', { displayName: 'Alpha', initialOwnerAccountId: me.account.id, reason: 'online tenant setup' })
  expect(tenant.id).toBe('alpha')
  const role = (await json(page.request, '/api/starter/tenants/alpha/roles', adminHeaders, 'post', { name: 'Own project editor', enabled: true, permissions: Object.fromEntries(['read', 'create', 'update', 'delete'].map(key => ['projects.' + key, 'own'])), reason: 'reviewed explicit own role' })).after
  const member = await json(page.request, '/api/starter/tenants/alpha/members', adminHeaders, 'post', { accountId: account.id, roleIds: [], reason: 'join without role' })
  await json(page.request, '/api/starter/tenants/alpha/projects', headers, 'get', undefined, 403)
  await json(page.request, `/api/starter/tenants/alpha/members/${member.id}/assignments`, adminHeaders, 'put', { memberVersion: member.version, assignmentVersion: member.assignmentVersion, roleIds: [role.id], reason: 'explicit own grant' })
  const observation = observeProvisioningNavigation(page)
  try {
    await page.reload()
    // The new document's initial SPA route must mount before a second hash navigation.
    await expect(page.getByRole('heading', { name: '我的账号', exact: true })).toBeVisible()
    await page.goto('/#/starter/projects?tenant=alpha')
    void observation.sample('goto-complete')
    try { await expect(page.getByText('暂无记录', { exact: true })).toBeVisible() }
    catch (original) { try { await observation.sample('assertion-failure') } catch { /* Keep the original assertion. */ } throw original }
  } finally { await observation.finish(testInfo) }
  await page.getByRole('button', { name: '新建项目' }).click()
  await page.getByRole('dialog').getByRole('textbox').fill('First production project')
  await page.getByRole('dialog').getByRole('button', { name: '保存', exact: true }).click()
  await expect(page.getByRole('cell', { name: 'First production project', exact: true })).toBeVisible()
  const listed = await json(page.request, '/api/starter/tenants/alpha/projects', headers)
  expect(listed).toHaveLength(1); expect(listed[0]).toMatchObject({ ownerId: 'gva:' + account.id, tenantId: 'alpha' })
  await rowAction(page, 'First production project', '编辑')
  await page.getByRole('dialog').getByRole('textbox').fill('First revised project')
  await page.getByRole('dialog').getByRole('button', { name: '保存', exact: true }).click()
  await expect(page.getByRole('cell', { name: 'First revised project', exact: true })).toBeVisible()
  await rowAction(page, 'First revised project', '删除')
  await page.getByRole('dialog').getByRole('button', { name: '删除', exact: true }).click()
  await expect(page.getByText('暂无记录', { exact: true })).toBeVisible()
  await json(page.request, '/api/starter/platform/accounts', adminHeaders, 'post', { username: 'firstuser', displayName: 'duplicate', reason: 'duplicate denied' }, 409)
  await json(page.request, '/api/base/login', {}, 'post', { username: 'firstuser', password })
})

test('external-only provisioning creates no local password or implicit business access', async ({ request }) => {
  cli('init', ['-username', 'setupadmin', '-password-env', 'PREVIEW_INIT_PASSWORD'], { PREVIEW_INIT_PASSWORD: temporaryPassword })
  const restricted = await json(request, '/api/base/login', {}, 'post', { username: 'setupadmin', password: temporaryPassword })
  await json(request, '/api/starter/auth/change-password', { 'x-token': restricted.token }, 'post', { currentPassword: temporaryPassword, newPassword: password })
  const admin = await json(request, '/api/base/login', {}, 'post', { username: 'setupadmin', password })
  adminHeaders = { 'x-token': admin.token }
  // External identities can only originate in a verified OIDC callback (covered by the OIDC suite).
  const retired = spawnSync(binary, ['account-apply', '-driver', 'sqlite'], { env: { ...process.env, STARTER_DATABASE_DSN: state.dsn }, encoding: 'utf8' })
  expect(retired.status).not.toBe(0)
  await json(request, '/api/starter/platform/accounts', adminHeaders, 'post', { displayName: 'must not prebind external-only', issuer: 'https://idp.example', sub: 'forged' }, 400)
  const login = await request.post('/api/base/login', { data: { username: 'externaluser', password: 'test-password-cannot-be-accepted' } })
  expect(login.status()).toBe(401)
  await json(request, '/api/starter/me', {}, 'get', undefined, 401)
})
