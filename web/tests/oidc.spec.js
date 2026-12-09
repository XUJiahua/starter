import { signOut } from './helpers/account.js'
import { test, expect } from './support/owned-browser.js'
import { changeLiveAccount as accountState } from '../../scripts/runtime-env/account-state.mjs'
// Row actions live in a per-record menu whose trigger names the record.
async function rowAction(page, name, action) {
  await page.getByRole('button', { name: `“${name}”的更多操作`, exact: true }).filter({ visible: true }).click()
  await page.getByRole('menuitem', { name: action, exact: true }).filter({ visible: true }).click()
}
const cookieName = process.env.STARTER_E2E_STRICT_TLS === '1' ? '__Host-starter_session' : 'starter_session'
const realm = new URL(process.env.STARTER_E2E_KEYCLOAK_ISSUER).pathname.split('/').at(-1)
const idpUsername = process.env.STARTER_E2E_KEYCLOAK_ADMIN_USERNAME || 'starter-ci-admin'
const idpPassword = process.env.STARTER_E2E_KEYCLOAK_ADMIN_PASSWORD || 'starter-ci-admin-password'

async function assertRealmAdministrator(request, subject) {
  const root = new URL(process.env.STARTER_E2E_KEYCLOAK_ISSUER).origin
  const login = await request.post(`${root}/realms/master/protocol/openid-connect/token`, { form: { grant_type: 'password', client_id: 'admin-cli', username: idpUsername, password: idpPassword } })
  expect(login.ok()).toBe(true)
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` }
  const clients = await request.get(`${root}/admin/realms/${realm}/clients`, { headers, params: { clientId: 'realm-management' } })
  expect(clients.ok()).toBe(true)
  const management = (await clients.json())[0]
  const mappings = await request.get(`${root}/admin/realms/${realm}/users/${subject}/role-mappings/clients/${management.id}/composite`, { headers })
  expect(mappings.ok()).toBe(true)
  expect((await mappings.json()).map((r) => r.name)).toContain('realm-admin')
}

async function oidcSignIn(page, username) {
  await page.goto('/#/starter/projects')
  await expect(page).toHaveURL(/#\/login/)
  await page.getByRole('button', { name: '使用 Keycloak 登录' }).click()
  await expect(page).toHaveURL((url) => url.origin === new URL(process.env.STARTER_E2E_KEYCLOAK_ISSUER).origin && url.pathname === new URL(process.env.STARTER_E2E_KEYCLOAK_ISSUER).pathname + '/protocol/openid-connect/auth')
  const authURL = new URL(page.url())
  expect(authURL.searchParams.get('code_challenge_method')).toBe('S256')
  expect(Boolean(authURL.searchParams.get('state'))).toBe(true)
  expect(Boolean(authURL.searchParams.get('nonce'))).toBe(true)
  await page.getByRole('textbox', { name: /username|email/i }).fill(username)
  await page.getByLabel('Password', { exact: true }).fill(process.env.STARTER_E2E_OIDC_PASSWORD || 'starter-oidc-password')
  await page.getByRole('button', { name: /sign in/i }).click()
}

test('external-only Keycloak browser login, scoped CRUD, CSRF rejection and logout', async ({ page }) => {
  test.setTimeout(60000)
  const local = await page.request.post('/api/base/login', { data: { username: 'alice', password: (process.env.STARTER_E2E_PASSWORD || 'starter-e2e-password') } })
  const denied = await local.json()
  expect(denied.code).not.toBe(0)
  expect(denied.data?.token).toBeFalsy()
  await oidcSignIn(page, 'oidc-alice')
  await expect(page.getByRole('heading', { name: '项目管理' })).toBeVisible()
  await expect(page.getByText('暂无记录')).toBeVisible()
  await expect(page.getByText('Bob private')).toHaveCount(0)
  const session = (await page.context().cookies()).find((c) => c.name === cookieName)
  expect(session?.httpOnly).toBe(true)
  if (process.env.STARTER_E2E_STRICT_TLS === '1') { expect(session?.secure).toBe(true); expect(session?.path).toBe('/') }
  expect(session?.sameSite).toBe('Lax')
  expect(await page.evaluate(() => localStorage.getItem('token') || '')).toBe('')
  const csrf = await page.request.post('/api/starter/tenants/alpha/projects', {
    data: { title: 'forged' }, headers: { Origin: 'https://foreign.example' }
  })
  expect(csrf.status()).toBe(403)
  await page.getByRole('link', { name: '客户管理', exact: true }).click()
  await expect(page.getByRole('cell', { name: 'Imported customer', exact: true })).toBeVisible()
  await expect(page.getByRole('cell', { name: 'Bob customer', exact: true })).toHaveCount(0)
  const customerCsrf = await page.request.post('/api/starter/tenants/alpha/customers', { data: { name: 'forged', phone: 'no' }, headers: { Origin: 'https://foreign.example' } })
  expect(customerCsrf.status()).toBe(403)
  await page.getByRole('button', { name: '新建客户' }).click()
  await page.getByRole('dialog').getByRole('textbox', { name: '客户名称' }).fill('OIDC customer')
  await page.getByRole('dialog').getByRole('textbox', { name: '联系方式' }).fill('OIDC test contact')
  await page.getByRole('dialog').getByRole('button', { name: '保存', exact: true }).click()
  await expect(page.getByRole('dialog')).not.toBeVisible()
  await expect(page.getByRole('cell', { name: 'OIDC customer', exact: true })).toBeVisible()
  await page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '项目管理', exact: true }).click()
  await page.getByRole('link', { name: '成员管理', exact: true }).click()
  await expect(page.getByRole('heading', { name: '成员管理' })).toBeVisible()
  const memberCsrf = await page.request.post('/api/starter/tenants/alpha/members', {
    data: { subject: 'gva:00000000-0000-0000-0000-000000000010', readScope: 'own', writeScope: 'none', ackSharedPolicy: true },
    headers: { Origin: 'https://foreign.example' }
  })
  expect(memberCsrf.status()).toBe(403)
  await page.getByRole('button', { name: '添加成员' }).click()
  await page.getByRole('dialog').getByRole('textbox', { name: '账号标识' }).fill('gva:00000000-0000-0000-0000-000000000010')
  await page.getByRole('dialog').getByText('我确认本次变更影响该租户所有业务模块', { exact: true }).click()
  await page.getByRole('dialog').getByRole('button', { name: '保存', exact: true }).click()
  await expect(page.getByRole('dialog')).not.toBeVisible()
  await expect(page.getByRole('cell', { name: 'gva:00000000-0000-0000-0000-000000000010', exact: true })).toBeVisible()
  await page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '项目管理', exact: true }).click()
  await page.getByRole('button', { name: '新建项目' }).click()
  await page.getByRole('dialog').getByRole('textbox').fill('OIDC project')
  await page.getByRole('dialog').getByRole('button', { name: /OK|确定|确认|保存/i }).click()
  await expect(page.getByRole('cell', { name: 'OIDC project', exact: true })).toBeVisible()
  await rowAction(page, 'OIDC project', '编辑')
  await page.getByRole('dialog').getByRole('textbox').fill('OIDC revised')
  await page.getByRole('dialog').getByRole('button', { name: /OK|确定|确认|保存/i }).click()
  await expect(page.getByRole('cell', { name: 'OIDC revised', exact: true })).toBeVisible()
  await rowAction(page, 'OIDC revised', '删除')
  await page.getByRole('dialog').getByRole('button', { name: '删除', exact: true }).click()
  await expect(page.getByText('暂无记录')).toBeVisible()
  await expect(page.getByRole('dialog')).not.toBeVisible()
  await signOut(page)
  await expect(page).toHaveURL(/#\/login/)
  const old = await page.request.get('/api/starter/me', { headers: { Cookie: `${cookieName}=${session.value}` } })
  expect(old.status()).toBe(401)
})

test('external realm-admin with matching email is not automatically bound', async ({ page }) => {
  await assertRealmAdministrator(page.request, '00000000-0000-0000-0000-000000000002')
  // Historical title retained. Current accounts have no email column: prove an actual local username collision.
  const local = await page.request.post('/api/base/login', { data: { username: 'oidc-unbound', password: process.env.STARTER_E2E_PASSWORD || 'starter-e2e-password' } })
  expect(local.status()).toBe(200)
  const logged = await local.json(); expect(logged.code).toBe(0); expect(logged.data.token).toBeTruthy()
  expect((await page.request.get('/api/starter/me', { headers: { 'x-token': logged.data.token } })).status()).toBe(200)
  await oidcSignIn(page, 'oidc-unbound')
  await expect(page.getByText(/身份未绑定/)).toBeVisible()
  const status = await page.request.get('/api/starter/auth/session')
  expect((await status.json()).data.authenticated).toBe(false)
  expect((await page.context().cookies()).some((c) => c.name === cookieName)).toBe(false)
})

test('disabling the Keycloak account rejects its next business request', async ({ page, request }) => {
  await oidcSignIn(page, 'oidc-alice')
  await expect(page.getByRole('heading', { name: '项目管理' })).toBeVisible()
  const root = new URL(process.env.STARTER_E2E_KEYCLOAK_ISSUER).origin
  const login = await request.post(`${root}/realms/master/protocol/openid-connect/token`, {
    form: { grant_type: 'password', client_id: 'admin-cli', username: idpUsername, password: idpPassword }
  })
  expect(login.ok()).toBe(true)
  const credentials = await login.json()
  const headers = { Authorization: `Bearer ${credentials.access_token}` }
  const userURL = `${root}/admin/realms/${realm}/users/00000000-0000-0000-0000-000000000001`
  try {
    expect((await request.put(userURL, { headers, data: { enabled: false } })).ok()).toBe(true)
    expect((await page.request.get('/api/starter/tenants/alpha/access/roles')).status()).toBe(401)
    expect((await page.request.get('/api/starter/me')).status()).toBe(401)
  } finally {
    expect((await request.put(userURL, { headers, data: { enabled: true } })).ok()).toBe(true)
  }
})

test('Keycloak cookie session uploads and downloads private attachments with Origin enforcement', async ({ page }) => {
  await oidcSignIn(page, 'oidc-alice')
  await expect(page.getByRole('heading', { name: '项目管理' })).toBeVisible()
  await page.getByRole('link', { name: '业务附件', exact: true }).click()
  await expect(page.getByRole('heading', { name: '业务附件' })).toBeVisible()
  await expect(page.getByRole('cell', { name: 'Imported private.txt', exact: true })).toBeVisible()
  const forged = await page.request.post('/api/starter/tenants/alpha/attachments', {
    headers: { Origin: 'https://foreign.example' },
    multipart: { file: { name: 'forged.txt', mimeType: 'text/plain', buffer: Buffer.from('deny') } }
  })
  expect(forged.status()).toBe(403)
  await page.getByLabel('上传附件', { exact: true }).setInputFiles({ name: 'OIDC attachment.txt', mimeType: 'text/plain', buffer: Buffer.from('External session bytes') })
  const row = page.getByRole('row').filter({ has: page.getByRole('cell', { name: 'OIDC attachment.txt', exact: true }) })
  await expect(row).toBeVisible()
  const pending = page.waitForEvent('download')
  await rowAction(page, 'OIDC attachment.txt', '下载')
  const download = await pending
  expect(download.suggestedFilename()).toBe('OIDC attachment.txt')
  const stream = await download.createReadStream()
  const chunks = []
  for await (const chunk of stream) chunks.push(chunk)
  expect(Buffer.concat(chunks).toString('utf8')).toBe('External session bytes')
  expect(await page.evaluate(() => localStorage.getItem('token') || '')).toBe('')
})

test('password and Keycloak share local role management; external roles grant nothing and local revocation is immediate', async ({ page, browser }) => {
  await oidcSignIn(page, 'oidc-alice')
  await expect(page.getByRole('heading', { name: '项目管理' })).toBeVisible()
  await page.goto('/#/starter/access?authorization=platform')
  await expect(page.getByRole('combobox', { name: '授权作用域' })).toHaveValue('platform')
  await page.getByRole('button', { name: '查看矩阵' }).first().click()
  await expect(page.getByRole('combobox', { name: 'access.platform.roles.write', exact: true })).toBeDisabled()
  await page.getByRole('button', { name: '关闭矩阵' }).click()
  const platform = (await (await page.request.get('/api/starter/access/platform/roles')).json()).data
  const validPlatformPreview = { kind: 'role', expectedRevision: platform.namespace.revision, role: { name: 'Uncommitted platform draft', enabled: true, version: 0, permissions: {} } }
  for (const headers of [{}, { Origin: 'https://foreign.example' }]) expect((await page.request.post('/api/starter/access/platform/roles/preview', { headers, data: validPlatformPreview })).status()).toBe(403)
  await assertRealmAdministrator(page.request, '00000000-0000-0000-0000-000000000003')
  const peerContext = await browser.newContext({ locale: 'zh-CN', baseURL: new URL(page.url()).origin }), peer = await peerContext.newPage()
  const local = await peer.request.post('/api/base/login', { data: { username: 'local.bob', password: (process.env.STARTER_E2E_PASSWORD || 'starter-e2e-password') } })
  const logged = await local.json(); expect(logged.code).toBe(0)
  const localHeaders = { 'x-token': logged.data.token }
  // The same exact local principal is explicitly bound to this provider's sub.
  const localMe = (await (await peer.request.get('/api/starter/me', { headers: localHeaders })).json()).data
  await peerContext.clearCookies()
  await oidcSignIn(peer, 'oidc-bob')
  await expect(peer.getByRole('heading', { name: '项目管理' })).toBeVisible()
  const oidcMe = (await (await peer.request.get('/api/starter/me')).json()).data
  expect(oidcMe.principal).toEqual(localMe.principal)
  const endpoint = '/api/starter/tenants/alpha/access'
  // Bob has actual realm-management/realm-admin plus a realm starter-admin role, but no local administrative binding.
  expect((await peer.request.get(endpoint + '/roles')).status()).toBe(403)
  const origin = new URL(page.url()).origin
  async function grant(enabled) {
    const roles = (await (await page.request.get(endpoint + '/roles')).json()).data
    const role = roles.roles.find((r) => r.administrative)
    const set = (await (await page.request.get(endpoint + '/bindings', { params: { subject: localMe.principal.subject } })).json()).data
    const items = set.bindings.filter((b) => b.roleId !== role.id).map((b) => ({ roleId: b.roleId, enabled: b.enabled }))
    items.push({ roleId: role.id, enabled })
    const data = { kind: 'bindings', expectedRevision: roles.namespace.revision, bindings: { subject: localMe.principal.subject, setHash: set.setHash, items } }
    const checked = await page.request.post(endpoint + '/bindings/preview', { headers: { Origin: origin }, data })
    expect(checked.status()).toBe(200)
    data.previewHash = (await checked.json()).data.previewHash
    const applied = await page.request.put(endpoint + '/bindings', { headers: { Origin: origin }, data })
    expect(applied.status()).toBe(200)
  }
  await grant(true)
  // Independent request context has no external Cookie: actually test password JWT policy.
  const localContext = await browser.newContext({ locale: 'zh-CN', baseURL: origin })
  expect((await localContext.request.get('/api/starter/tenants/alpha/access/roles', { headers: localHeaders })).status()).toBe(200)
  expect((await peer.request.get(endpoint + '/roles')).status()).toBe(200)
  const passwordCaps = (await (await localContext.request.get('/api/starter/capabilities', { headers: localHeaders })).json()).data
  const externalCaps = (await (await peer.request.get('/api/starter/capabilities')).json()).data
  expect(passwordCaps.fingerprint).toBe(externalCaps.fingerprint)
  expect(passwordCaps.namespaces).toEqual(externalCaps.namespaces)
  await peer.getByRole('button', { name: '刷新权限', exact: true }).click()
  await peer.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '角色与授权', exact: true }).click()
  await peer.getByRole('button', { name: '创建业务角色' }).click()
  await peer.getByRole('textbox', { name: '角色名称', exact: true }).fill('Keycloak local role administration')
  await peer.getByRole('combobox', { name: 'projects.read', exact: true }).selectOption('own')
  await peer.getByRole('button', { name: '预览角色变更' }).click()
  await peer.getByRole('region', { name: '授权变更预览' }).getByRole('checkbox').check()
  await peer.getByRole('button', { name: '确认应用授权', exact: true }).click()
  await expect(peer.getByRole('rowheader', { name: 'Keycloak local role administration', exact: true })).toBeVisible()
  const roles = (await (await peer.request.get(endpoint + '/roles')).json()).data
  const data = { kind: 'role', expectedRevision: roles.namespace.revision, role: { name: 'CSRF must not create', enabled: true, administrative: false, permissions: { 'projects.read': 'own' } } }
  for (const headers of [{}, { Origin: 'https://foreign.example' }]) expect((await peer.request.post(endpoint + '/roles/preview', { headers, data })).status()).toBe(403)
  const invalid = await localContext.request.get(endpoint + '/roles', { headers: { ...localHeaders, Cookie: `${cookieName}=invalid` } })
  expect(invalid.status()).toBe(401)
  await grant(false)
  expect((await peer.request.get(endpoint + '/roles')).status()).toBe(403)
  expect((await localContext.request.get(endpoint + '/roles', { headers: localHeaders })).status()).toBe(403)
  // The external session remains active for its separately granted business role.
  expect((await peer.request.get('/api/starter/tenants/alpha/projects')).status()).toBe(200)
  await peer.getByRole('button', { name: '刷新权限', exact: true }).click()
  await expect(peer.getByText('403：没有此租户的页面访问权限')).toBeVisible()
  const changeLiveAccount = (enabled) => accountState(process.env.STARTER_E2E_ACCESS_STATE, localMe.principal.subject.slice(4), enabled)
  try {
    await changeLiveAccount(2)
    expect((await peer.request.get(endpoint + '/roles')).status()).toBe(401)
    expect((await localContext.request.get(endpoint + '/roles', { headers: localHeaders })).status()).toBe(401)
  } finally { await changeLiveAccount(1) }
  await localContext.close(); await peerContext.close()
})
