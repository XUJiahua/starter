import { json, fixturePassword, signIn, tenantBase } from './helpers/identity.js'
import { sessionCookieName } from '../../scripts/runtime-env/identity-contract.mjs'
import { signOut } from './helpers/account.js'
import { test, expect } from './support/owned-browser.js'
import { changeLiveAccount as accountState } from '../../scripts/runtime-env/account-state.mjs'
// Row actions live in a per-record menu whose trigger names the record.
async function rowAction(page, name, action) {
  await page.getByRole('button', { name: `“${name}”的更多操作`, exact: true }).filter({ visible: true }).click()
  await page.getByRole('menuitem', { name: action, exact: true }).filter({ visible: true }).click()
}
const cookieName = sessionCookieName(false)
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

async function externalForm(page, username) {
  await expect(page).toHaveURL(url => url.origin === new URL(process.env.STARTER_E2E_KEYCLOAK_ISSUER).origin && url.pathname.endsWith('/protocol/openid-connect/auth'))
  const auth = new URL(page.url())
  expect(auth.searchParams.get('code_challenge_method')).toBe('S256')
  expect(auth.searchParams.get('state')).toBeTruthy(); expect(auth.searchParams.get('nonce')).toBeTruthy()
  await page.getByRole('textbox', { name: /username|email/i }).fill(username)
  await page.getByLabel('Password', { exact: true }).fill(process.env.STARTER_E2E_OIDC_PASSWORD || 'starter-oidc-password')
  await page.getByRole('button', { name: /sign in/i }).click()
}
async function oidcSignIn(page, username) {
  await page.goto('/#/login')
  await page.getByRole('button', { name: '使用 Keycloak 登录' }).click()
  await externalForm(page, username)
  await expect(page).toHaveURL(/#\/starter/)
}
const management = ['tenant.read', 'tenant.update', 'members.read', 'members.manage', 'accounts.search', 'accounts.create', 'roles.read', 'roles.manage', 'assignments.read', 'assignments.manage', 'audit.read']
async function administrator(request) {
  const logged = await json(request, '/api/base/login', {}, 'post', { username: 'operator', password: fixturePassword() })
  const headers = { 'x-token': logged.token }
  const me = await json(request, '/api/starter/me', headers)
  const caps = await json(request, '/api/starter/capabilities', headers)
  if (!caps.spaces.some(space => space.kind === 'tenant' && space.tenantId === 'alpha')) {
    const tenant = await json(request, '/api/starter/platform/tenants/alpha', headers)
    await json(request, '/api/starter/platform/tenants/alpha/owners', headers, 'post', { accountId: me.account.id, tenantVersion: tenant.version, reason: 'explicit audited test operator entry' })
  }
  return headers
}
async function joinBare(page, request, headers, permissions) {
  await expect(page.getByText('尚未加入任何租户，请联系管理员')).toBeVisible()
  const me = await json(page.request, '/api/starter/me', {})
  expect(me.username).toBeFalsy()
  expect((await json(page.request, '/api/starter/capabilities', {})).spaces.filter(space => space.kind === 'tenant')).toEqual([])
  const role = (await json(request, tenantBase + '/roles', headers, 'post', { name: 'External explicit role ' + me.account.id, enabled: true, permissions, reason: 'explicit external grant' })).after
  await json(request, tenantBase + '/members', headers, 'post', { accountId: me.account.id, roleIds: [role.id], reason: 'directory selection after JIT' })
  // A visibility refresh may already have left the bare page after the grant.
  // The shell refresh is always available and waits for the same live capabilities.
  await page.getByRole('button', { name: '刷新权限', exact: true }).click()
  await expect(page.getByText('尚未加入任何租户，请联系管理员')).toBeHidden()
  await page.getByRole('combobox', { name: '当前空间', exact: true }).selectOption('alpha')
  await expect(page).toHaveURL(/#\/starter\?tenant=alpha$/)
  await page.getByRole('navigation', { name: '业务导航', exact: true }).getByRole('link', { name: '项目管理', exact: true }).click()
  await expect(page.getByRole('heading', { name: '项目管理' })).toBeVisible()
  return me
}
const business = () => Object.fromEntries(['projects', 'customers', 'attachments', 'workorders'].flatMap(module => ['read', 'create', 'update', 'delete'].map(action => [`${module}.${action}`, 'own'])))

test('external-only Keycloak browser login, scoped CRUD, CSRF rejection and logout', async ({ page, request }) => {
  test.setTimeout(60000)
  // Historical title retained: mixed enables emergency local login; OIDC identities still have no local username/password.
  const headers = await administrator(request)
  await oidcSignIn(page, 'oidc-alice')
  await expect(page.getByText('尚未加入任何租户，请联系管理员')).toBeVisible()
  const permissions = { ...business(), ...Object.fromEntries(management.map(key => [key, 'tenant'])) }
  await joinBare(page, request, headers, permissions)
  await expect(page.getByText('Bob private')).toHaveCount(0)
  const session = (await page.context().cookies()).find(cookie => cookie.name === cookieName)
  expect(session?.httpOnly).toBe(true); expect(session?.sameSite).toBe('Lax')
  expect(await page.evaluate(() => localStorage.getItem('token') || '')).toBe('')
  await json(page.request, tenantBase + '/projects', { Origin: 'https://foreign.example' }, 'post', { title: 'forged' }, 403)
  await page.getByRole('button', { name: '新建项目' }).click()
  await page.getByRole('dialog').getByRole('textbox').fill('OIDC project')
  await page.getByRole('dialog').getByRole('button', { name: '保存', exact: true }).click()
  await expect(page.getByRole('cell', { name: 'OIDC project', exact: true })).toBeVisible()
  await rowAction(page, 'OIDC project', '编辑')
  await page.getByRole('dialog').getByRole('textbox').fill('OIDC revised')
  await page.getByRole('dialog').getByRole('button', { name: '保存', exact: true }).click()
  await expect(page.getByRole('cell', { name: 'OIDC revised', exact: true })).toBeVisible()
  await rowAction(page, 'OIDC revised', '删除')
  await page.getByRole('dialog').getByRole('button', { name: '删除', exact: true }).click()
  await expect(page.getByText('暂无记录', { exact: true })).toBeVisible()
  await page.getByRole('link', { name: '成员管理', exact: true }).click()
  await expect(page.getByRole('heading', { name: '成员', exact: true })).toBeVisible()
  await json(page.request, tenantBase + '/members', { Origin: 'https://foreign.example' }, 'post', { accountId: '00000000-0000-0000-0000-000000000010', roleIds: [], reason: 'CSRF denied' }, 403)
  await page.goto('/#/starter/account?tenant=alpha')
  const security = page.getByRole('region', { name: '登录与安全' })
  await expect(page.getByText('本次通过外部登录', { exact: true })).toBeVisible()
  await expect(security.getByRole('button', { name: /修改密码|添加外部登录/ })).toHaveCount(0)
  const profile = await json(page.request, '/api/starter/me', {})
  expect(profile.externalSession).toBeTruthy()
  const unified = security.getByRole('button', { name: '统一退出（退出身份提供方）', exact: true })
  if (profile.externalSession.unifiedLogoutAvailable) {
    await unified.click()
    const confirmation = page.getByRole('dialog', { name: '统一退出（退出身份提供方）', exact: true })
    await expect(confirmation.getByRole('button', { name: '取消' })).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(unified).toBeFocused()
  } else {
    await expect(unified).toHaveCount(0)
    await expect(security.getByText(/不支持统一退出/)).toBeVisible()
  }
  await signOut(page); await expect(page).toHaveURL(/#\/login/)
  await json(page.request, '/api/starter/me', { Cookie: `${cookieName}=${session.value}` }, 'get', undefined, 401)
})

test('external realm-admin with matching email is not automatically bound', async ({ page, request }) => {
  await assertRealmAdministrator(request, '00000000-0000-0000-0000-000000000002')
  const local = await json(request, '/api/base/login', {}, 'post', { username: 'oidc-unbound', password: fixturePassword() })
  const existing = await json(request, '/api/starter/me', { 'x-token': local.token })
  await oidcSignIn(page, 'oidc-unbound')
  await expect(page.getByText('尚未加入任何租户，请联系管理员')).toBeVisible()
  const me = await json(page.request, '/api/starter/me', {})
  expect(existing.account.email).toBe('alice@example.com')
  expect(me.account.email).toBe(existing.account.email)
  expect(me.account.id).not.toBe(existing.account.id)
  expect(me.username).toBeFalsy()
  expect((await json(page.request, '/api/starter/capabilities', {})).spaces.filter(space => space.kind === 'tenant')).toEqual([])
  const caps = await json(page.request, '/api/starter/capabilities', {})
  expect(caps.spaces).toEqual([])
  await json(page.request, tenantBase + '/projects', {}, 'get', undefined, 403)
  await json(page.request, '/api/starter/platform/accounts', {}, 'get', undefined, 403)
})

test('disabling the Keycloak account rejects its next business request', async ({ page, request }) => {
  const operator = await administrator(request)
  await oidcSignIn(page, 'oidc-alice')
  await joinBare(page, request, operator, business())
  const root = new URL(process.env.STARTER_E2E_KEYCLOAK_ISSUER).origin
  const login = await request.post(`${root}/realms/master/protocol/openid-connect/token`, { form: { grant_type: 'password', client_id: 'admin-cli', username: idpUsername, password: idpPassword } })
  expect(login.ok()).toBe(true)
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` }
  const path = `${root}/admin/realms/${realm}/users/00000000-0000-0000-0000-000000000001`
  try {
    expect((await request.put(path, { headers, data: { enabled: false } })).ok()).toBe(true)
    await json(page.request, tenantBase + '/projects', {}, 'get', undefined, 401)
    await json(page.request, '/api/starter/me', {}, 'get', undefined, 401)
  } finally { expect((await request.put(path, { headers, data: { enabled: true } })).ok()).toBe(true) }
})

test('Keycloak cookie session uploads and downloads private attachments with Origin enforcement', async ({ page, request }) => {
  const headers = await administrator(request)
  await oidcSignIn(page, 'oidc-alice'); await joinBare(page, request, headers, business())
  await page.getByRole('link', { name: '业务附件', exact: true }).click()
  await expect(page.getByRole('heading', { name: '业务附件' })).toBeVisible()
  await expect(page.getByText('Bob attachment')).toHaveCount(0)
  const forged = await page.request.post(tenantBase + '/attachments', { headers: { Origin: 'https://foreign.example' }, multipart: { file: { name: 'forged.txt', mimeType: 'text/plain', buffer: Buffer.from('deny') } } })
  expect(forged.status()).toBe(403)
  await page.getByLabel('上传附件', { exact: true }).setInputFiles({ name: 'OIDC attachment.txt', mimeType: 'text/plain', buffer: Buffer.from('External session bytes') })
  await expect(page.getByRole('cell', { name: 'OIDC attachment.txt', exact: true })).toBeVisible()
  const pending = page.waitForEvent('download'); await rowAction(page, 'OIDC attachment.txt', '下载')
  const download = await pending; expect(download.suggestedFilename()).toBe('OIDC attachment.txt')
  const stream = await download.createReadStream(), chunks = []
  for await (const chunk of stream) chunks.push(chunk)
  expect(Buffer.concat(chunks).toString('utf8')).toBe('External session bytes')
  expect(await page.evaluate(() => localStorage.getItem('token') || '')).toBe('')
})

test('E+ fault-injected-live Keycloak link completion is never replayed after the response is lost', async ({ page, request }) => {
  test.setTimeout(60000)
  const admin = await administrator(request)
  const [provider] = await json(request, '/api/starter/platform/providers', admin)
  const headers = await signIn(page, 'local.bob', '/starter/account?tenant=alpha')
  const before = await json(request, '/api/starter/me', headers)
  expect(before.identities).toHaveLength(0)
  let calls = 0
  await page.route('**/account/external-login/complete', async route => {
    calls++
    if (calls === 1) {
      const response = await route.fetch()
      expect(response.status()).toBe(200)
    }
    await route.fulfill({ status: 503, json: { code: 503, msg: 'unavailable' } })
  })
  const link = page.getByRole('button', { name: '添加外部登录', exact: true })
  await link.click()
  const dialog = page.getByRole('dialog', { name: '添加外部登录', exact: true })
  await dialog.getByRole('combobox', { name: '身份提供方', exact: true }).selectOption(provider.id)
  await dialog.getByLabel('当前本地密码', { exact: true }).fill(fixturePassword())
  await dialog.getByRole('button', { name: '添加外部登录', exact: true }).click()
  await externalForm(page, 'oidc-bob')
  await expect(page.getByText(/关联结果未知/)).toBeVisible()
  await expect(page).not.toHaveURL(/link=ready/)
  expect(calls).toBe(1)
  await page.getByRole('button', { name: '刷新权限', exact: true }).click()
  const details = page.getByRole('button', { name: '关联详情', exact: true })
  await expect(details).toBeEnabled()
  await page.reload()
  await details.click()
  await expect(page.getByRole('listitem').filter({ hasText: provider.issuer })).toBeVisible()
  expect(calls).toBe(1)
  const after = await json(request, '/api/starter/me', headers)
  expect(after.account.id).toBe(before.account.id)
  expect(after.identities.map(item => item.providerId)).toEqual([provider.id])
})

test('password and Keycloak share local role management; external roles grant nothing and local revocation is immediate', async ({ page, request, browser }) => {
  test.setTimeout(60000)
  const operator = await administrator(request)
  await assertRealmAdministrator(request, '00000000-0000-0000-0000-000000000003')
  // Self-link, never manual sub binding: recent local password + real external callback.
  await page.goto('/#/login')
  await page.getByPlaceholder('请输入用户名').fill('local.bob')
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(fixturePassword())
  await page.getByRole('button', { name: /^登\s*录$/ }).click()
  await expect.poll(() => page.evaluate(() => localStorage.getItem('token'))).toMatch(/^[A-Za-z0-9_-]{43}$/)
  const token = await page.evaluate(() => localStorage.getItem('token'))
  let localHeaders = { 'x-token': token }
  const before = await json(request, '/api/starter/me', localHeaders)
  let completionCalls = 0
  page.on('request', request => { if (request.method() === 'POST' && new URL(request.url()).pathname === '/api/starter/account/external-login/complete') completionCalls++ })
  await page.goto('/#/starter/account?tenant=alpha')
  const provider = (await json(request, '/api/starter/platform/providers', operator))[0]
  await expect(page.getByText('未关联', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: '添加外部登录', exact: true }).click()
  const linkDialog = page.getByRole('dialog', { name: '添加外部登录', exact: true })
  await expect(linkDialog).toBeVisible()
  await page.getByRole('combobox', { name: '身份提供方', exact: true }).selectOption(provider.id)
  await page.getByLabel('当前本地密码', { exact: true }).fill('incorrect-current-password')
  await linkDialog.getByRole('button', { name: '添加外部登录', exact: true }).click()
  await expect(page.getByRole('alert')).toHaveText('当前密码不正确')
  await expect(page).toHaveURL(/#\/starter\/account/)
  await expect(page.getByLabel('当前本地密码', { exact: true })).toHaveValue('incorrect-current-password')
  await expect(page.getByRole('combobox', { name: '身份提供方', exact: true })).toHaveValue(provider.id)
  expect((await json(request, '/api/starter/me', localHeaders)).account.id).toBe(before.account.id)
  await page.getByLabel('当前本地密码', { exact: true }).fill(fixturePassword())
  await linkDialog.getByRole('button', { name: '添加外部登录', exact: true }).click()
  await externalForm(page, 'oidc-bob')
  await expect(page.getByText('外部登录已关联，账号与授权保持不变')).toBeVisible()
  const linked = await json(request, '/api/starter/me', localHeaders)
  expect(linked.account.id).toBe(before.account.id)
  expect(linked.authentication).toBe('local')
  const identity = linked.identities.find(item => item.providerId === provider.id)
  expect(identity?.issuer).toBe(process.env.STARTER_E2E_KEYCLOAK_ISSUER)
  expect(identity?.displayName).toBeTruthy()
  await page.getByRole('button', { name: '关联详情' }).click()
  await expect(page.getByRole('listitem').filter({ hasText: identity.issuer })).toContainText([identity.displayName, identity.email].join('来源邮箱'))
  await expect(page.getByText('未关联', { exact: true })).toHaveCount(0)
  expect(new URL(page.url()).hash).not.toContain('link=ready')
  expect(completionCalls).toBe(1)
  await page.reload()
  await page.getByRole('button', { name: '关联详情' }).click()
  await expect(page.getByRole('listitem').filter({ hasText: identity.issuer })).toContainText([identity.displayName, identity.email].join('来源邮箱'))
  expect(completionCalls).toBe(1)
  await signOut(page)
  await expect(page).toHaveURL(/#\/login/)
  await json(request, '/api/starter/me', localHeaders, 'get', undefined, 401)
  // Compare a fresh password session: the browser logout revoked its old token.
  const local = await json(request, '/api/base/login', {}, 'post', { username: 'local.bob', password: fixturePassword() })
  localHeaders = { 'x-token': local.token }
  // A new browser context ensures a fresh external authentication with no local token.
  const context = await browser.newContext({ locale: 'zh-CN', baseURL: new URL(page.url()).origin }), peer = await context.newPage()
  await oidcSignIn(peer, 'oidc-bob')
  const external = await json(peer.request, '/api/starter/me', {})
  expect(external.account.id).toBe(before.account.id)
  await json(peer.request, tenantBase + '/roles', {}, 'get', undefined, 403)
  await json(peer.request, '/api/starter/platform/accounts', {}, 'get', undefined, 403)
  const role = (await json(request, tenantBase + '/roles', operator, 'post', { name: 'Bob bounded administrator', enabled: true, permissions: Object.fromEntries([...management, 'projects.read'].map(key => [key, key === 'projects.read' ? 'own' : 'tenant'])), reason: 'explicit local administrative grant' })).after
  let member = (await json(request, tenantBase + '/members', operator)).find(row => row.accountId === before.account.id)
  const original = [...member.roleIds]
  await json(request, `${tenantBase}/members/${member.id}/assignments`, operator, 'put', { roleIds: [...original, role.id], memberVersion: member.version, assignmentVersion: member.assignmentVersion, reason: 'explicit grant, external roles ignored' })
  await json(request, tenantBase + '/roles', localHeaders)
  await json(peer.request, tenantBase + '/roles', {})
  const localCaps = await json(request, '/api/starter/capabilities', localHeaders), externalCaps = await json(peer.request, '/api/starter/capabilities', {})
  expect(externalCaps).toEqual(localCaps)
  const draft = { name: 'CSRF must not create', enabled: true, permissions: { 'projects.read': 'own' }, reason: 'origin enforcement' }
  for (const headers of [{}, { Origin: 'https://foreign.example' }]) await json(peer.request, tenantBase + '/role-preview', headers, 'post', draft, 403)
  await json(request, tenantBase + '/roles', { ...localHeaders, Cookie: `${cookieName}=invalid` }, 'get', undefined, 401)
  member = (await json(request, tenantBase + '/members', operator)).find(row => row.id === member.id)
  await json(request, `${tenantBase}/members/${member.id}/assignments`, operator, 'put', { roleIds: original, memberVersion: member.version, assignmentVersion: member.assignmentVersion, reason: 'immediate local revocation' })
  await json(request, tenantBase + '/roles', localHeaders, 'get', undefined, 403)
  await json(peer.request, tenantBase + '/roles', {}, 'get', undefined, 403)
  await json(peer.request, tenantBase + '/projects', {})
  try {
    await accountState(process.env.STARTER_E2E_ACCESS_STATE, before.account.id, 2)
    await json(request, '/api/starter/me', localHeaders, 'get', undefined, 401)
    await json(peer.request, '/api/starter/me', {}, 'get', undefined, 401)
  } finally { await accountState(process.env.STARTER_E2E_ACCESS_STATE, before.account.id, 1) }
  await context.close()
})

async function selectedOrders({ page, request, browser }, run) {
  test.setTimeout(90000)
  const admin = await administrator(request)
  await oidcSignIn(page, 'oidc-alice')
  const alice = await joinBare(page, request, admin, business())
  const origin = new URL(page.url()).origin
  const orders = tenantBase + '/workorders'
  const records = []
  for (const title of ['Cookie A', 'Cookie B']) {
    records.push(await json(page.request, orders, { Origin: origin }, 'post', { title, status: 'open', priority: 1, urgent: false }))
  }
  const peerContext = await browser.newContext({ locale: 'zh-CN', baseURL: origin })
  try {
    const peer = await peerContext.newPage()
    await oidcSignIn(peer, 'oidc-bob')
    const bob = await joinBare(peer, request, admin, { ...business(), 'workorders.read': 'tenant', 'workorders.update': 'tenant' })
    const replacement = (await peerContext.cookies()).find(cookie => cookie.name === cookieName)
    expect(replacement?.httpOnly).toBe(true)
    const capabilities = await json(peer.request, '/api/starter/capabilities', {})
    const space = capabilities.spaces.find(item => item.tenantId === 'alpha')
    expect(space.actions.workorders.update).toBe('tenant')
    await page.bringToFront()
    const requests = []
    page.on('request', req => {
      if (new URL(req.url()).pathname.startsWith(orders)) requests.push(req)
    })
    await page.goto('/#/starter/workorders?tenant=alpha&q=Cookie&sort=title&direction=asc')
    await page.getByRole('button', { name: '表格', exact: true }).click()
    await page.getByRole('checkbox', { name: '全选本页', exact: true }).check()
    await expect(page.getByText('已选 2 条')).toBeVisible()
    await run({ admin, alice, bob, peer, records, replacement, orders, requests })
    expect(requests.length).toBeGreaterThan(0)
    for (const req of requests) expect(req.headers()['if-account-match']).toBe('oidc:gva:' + alice.account.id)
  } finally { await peerContext.close() }
}

for (const sent of [false, true]) test(`E+ fault-injected-live Keycloak cookie replacement after batch ${sent ? 'submission prevents list reload' : 'preview prevents confirmation'}`, async ({ page, request, browser }) => {
  await selectedOrders({ page, request, browser }, async ({ peer, admin, records, replacement, orders, requests }) => {
    const start = requests.length
    const barrier = sent ? '/batch/status' : '/batch/preview'
    await page.route('**' + orders + barrier, async route => {
      const response = await route.fetch()
      expect(response.status()).toBe(200)
      // Change only the HttpOnly cookie after the server has processed this
      // request and before the active tab can issue a follow-up.
      await page.context().addCookies([replacement])
      await route.fulfill({ response })
    })
    await page.getByRole('button', { name: '修改状态', exact: true }).click()
    if (sent) {
      const dialog = page.getByRole('dialog', { name: '修改状态' })
      await dialog.getByRole('combobox').selectOption('closed')
      await dialog.getByRole('button', { name: '确认修改' }).click()
    }
    await expect(page).toHaveURL(/#\/login/)
    expect(requests.slice(start).map(req => new URL(req.url()).pathname)).toEqual(
      sent ? [orders + '/batch/preview', orders + '/batch/status'] : [orders + '/batch/preview'])
    for (const row of records) {
      const fresh = await json(peer.request, orders + '/' + row.id, {})
      expect(fresh.status).toBe(sent ? 'closed' : 'open')
      const events = await json(request, tenantBase + '/audit?resourceId=' + row.id, admin)
      const updates = events.filter(event => event.action === 'workorders.update')
      expect(updates.map(event => event.actor)).toEqual(sent ? [row.ownerId] : [])
    }
  })
})

for (const write of [true, false]) test(write
  ? 'E+ fault-injected-live Keycloak switch after account check rejects the status command'
  : 'E+ fault-injected-live Keycloak switch after account check rejects the first CSV read', async ({ page, request, browser }) => {
  await selectedOrders({ page, request, browser }, async ({ admin, alice, bob, peer, records, replacement, orders, requests }) => {
    if (write) {
      await page.getByRole('button', { name: '修改状态', exact: true }).click()
      await page.getByRole('dialog', { name: '修改状态' }).getByRole('combobox').selectOption('closed')
    }
    const downloads = []
    page.on('download', () => downloads.push(true))
    const start = requests.length
    let swapped = false
    // Finish the real probe as Alice, then replace only the HttpOnly cookie
    // before the UI gets its positive response. The next request uses Bob.
    await page.route('**/api/starter/me', async route => {
      const response = await route.fetch()
      expect(response.status()).toBe(200)
      expect((await response.json()).data.account.id).toBe(alice.account.id)
      await page.context().addCookies([replacement])
      swapped = true
      await route.fulfill({ response })
    }, { times: 1 })
    const first = page.waitForResponse(response => new URL(response.url()).pathname === orders + (write ? '/batch/status' : '/' + records[0].id))
    await page.getByRole('button', { name: write ? '确认修改' : '导出 CSV', exact: true }).click()
    const refused = await first
    expect(swapped).toBe(true)
    expect(refused.status()).toBe(412)
    expect(await refused.json()).toMatchObject({ code: 412, error: { key: 'account_changed' } })
    await expect(page).toHaveURL(/#\/login/)
    await expect(page.getByRole('alert').filter({ hasText: '账号或登录方式已变化' })).toBeVisible()
    expect(requests.slice(start).map(req => req.method())).toEqual([write ? 'POST' : 'GET'])
    expect(downloads).toEqual([])
    expect((await json(page.request, '/api/starter/me', {})).account.id).toBe(bob.account.id)
    for (const row of records) {
      const fresh = await json(peer.request, orders + '/' + row.id, {})
      expect(fresh).toMatchObject({ status: 'open', version: row.version, ownerId: row.ownerId })
      const events = await json(request, tenantBase + '/audit?resourceId=' + row.id, admin)
      expect(events.map(event => event.action)).toEqual(['workorders.create'])
    }
  })
})
