import { test, expect } from '@playwright/test'
import { execFileSync, spawnSync } from 'node:child_process'
import { readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
// Row actions live in a per-record menu whose trigger names the record.
async function rowAction(page, name, action) {
  await page.getByRole('button', { name: `“${name}”的更多操作`, exact: true }).filter({ visible: true }).click()
  await page.getByRole('menuitem', { name: action, exact: true }).filter({ visible: true }).click()
}

let state, binary
const server = fileURLToPath(new URL('../../server/', import.meta.url))
const password = 'browser-test-only-initial-password'
const firstUUID = '00000000-0000-4000-8000-000000000020'
const subject = 'gva:' + firstUUID
const cli = (command, args = [], extraEnv = {}) => execFileSync(binary, [command, '-driver', 'sqlite', ...args], {
  env: { ...process.env, STARTER_DATABASE_DSN: state.dsn, ...extraEnv }, encoding: 'utf8'
})
function planFile(name, uuid, mode) {
  const path = join(state.root, `${name}.json`)
  writeFileSync(path, JSON.stringify({ format: 'starter-account-provision/v1', uuid, username: name, nickname: name, mode }), { mode: 0o600 })
  return path
}

test.beforeAll(() => {
  test.setTimeout(90000)
  state = JSON.parse(readFileSync(process.env.STARTER_E2E_PROVISIONING_STATE, 'utf8'))
  binary = join(state.root, 'starterctl')
  execFileSync('go', ['build', '-o', binary, './cmd/starterctl'], { cwd: server, env: process.env })
})

test('fresh production account: reviewed CLI plan, no grants, explicit grant, browser CRUD and safe replay', async ({ page, request }) => {
  test.setTimeout(90000)
  const path = planFile('firstuser', firstUUID, 'local-password')
  const checked = JSON.parse(cli('account-check', ['-plan', path]))
  expect(checked).toMatchObject({ status: 'ready', subject })
  const unreviewed = spawnSync(binary, ['account-apply', '-driver', 'sqlite', '-plan', path], {
    env: { ...process.env, STARTER_DATABASE_DSN: state.dsn }, encoding: 'utf8'
  })
  expect(unreviewed.status).not.toBe(0)
  const args = ['-plan', path, '-plan-sha256', checked.planSha256]
  const applied = JSON.parse(cli('account-apply', [...args, '-password-env', 'STARTER_ACCOUNT_PASSWORD'], { STARTER_ACCOUNT_PASSWORD: password }))
  expect(applied).toMatchObject({ status: 'provisioned', subject })
  expect(applied.userId).toBeGreaterThan(0)
  await page.goto('/#/starter/projects')
  await expect(page).toHaveURL(/#\/login/)
  await page.getByPlaceholder('请输入用户名').fill('firstuser')
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(password)
  await page.getByRole('button', { name: /登\s*录/ }).click()
  await expect(page.getByRole('heading', { name: '项目管理' })).toBeVisible()
  await expect(page.getByText('403：没有此租户的页面访问权限')).toBeVisible()
  await expect(page.getByRole('link', { name: '成员管理', exact: true })).toHaveCount(0)
  const headers = { 'x-token': await page.evaluate(() => localStorage.getItem('token')) }
  expect((await page.request.get('/api/starter/tenants/alpha/projects', { headers })).status()).toBe(403)
  const me = await (await page.request.get('/api/starter/me', { headers })).json()
  expect(me.data).toMatchObject({ principal: { subject }, memberships: [] })
  const capabilities = await (await page.request.get('/api/starter/capabilities', { headers })).json()
  expect(capabilities.data.managedTenants).toEqual([])
  expect((await page.request.get('/api/starter/tenants/alpha/members', { headers })).status()).toBe(403)
  expect((await page.request.post('/api/starter/tenants/alpha/projects', { headers, data: { title: 'must not create before explicit grant' } })).status()).toBe(403)

  for (const route of ['/api/user/admin_register', '/api/init/initdb', '/api/starter/account-apply']) {
    expect((await page.request.post(route, { headers, data: {} })).status()).toBe(404)
  }

  const adminPlan = planFile('setupadmin', '00000000-0000-4000-8000-000000000022', 'local-password')
  const adminCheck = JSON.parse(cli('account-check', ['-plan', adminPlan]))
  cli('account-apply', ['-plan', adminPlan, '-plan-sha256', adminCheck.planSha256, '-password-env', 'STARTER_ACCOUNT_PASSWORD'], { STARTER_ACCOUNT_PASSWORD: password })
  const bootstrap = JSON.parse(readFileSync(fileURLToPath(new URL('../../contracts/access/local-example.json', import.meta.url)), 'utf8').replaceAll('gva:10000000-0000-4000-8000-000000000001', adminCheck.subject))
  bootstrap.tenant = 'alpha'
  bootstrap.members[0].readScope = 'none'; bootstrap.members[0].writeScope = 'none'
  bootstrap.bindings[0].items = bootstrap.bindings[0].items.filter((item) => item.roleId === bootstrap.roles[0].id)
  const accessFile = join(state.root, 'explicit-access.json')
  function accessPlan(input) {
    writeFileSync(accessFile, JSON.stringify(input), { mode: 0o600 })
    const checked = JSON.parse(cli('access-check', ['-plan', accessFile]))
    return JSON.parse(cli('access-apply', ['-plan', accessFile, '-plan-sha256', checked.planSha256]))
  }
  const initialized = accessPlan(bootstrap)
  cli('grant', ['-tenant', 'alpha', '-subject', subject, '-read', 'own', '-write', 'own'])
  expect((await page.request.get('/api/starter/tenants/alpha/projects', { headers })).status()).toBe(403)
  const dbProof = execFileSync('python3', ['-c', `import sqlite3,json,sys
with sqlite3.connect(sys.argv[1]) as db:
 print(json.dumps({'bindings':db.execute('SELECT count(*) FROM starter_access_bindings WHERE subject=?',(sys.argv[2],)).fetchone()[0]}))
`, state.dsn, subject], { encoding: 'utf8' })
  expect(JSON.parse(dbProof).bindings).toBe(0)
  accessPlan({ format: 'starter-access-plan/v1', tenant: 'alpha', expectedRevision: initialized.namespace.revision + 1, bindings: [{ subject, setHash: bootstrap.bindings[0].setHash, items: [{ roleId: bootstrap.roles[1].id, enabled: true }] }] })

  await page.reload()
  await expect(page.getByText('暂无记录')).toBeVisible()
  await page.getByRole('button', { name: '新建项目' }).click()
  await page.getByRole('dialog').getByRole('textbox').fill('First production project')
  await page.getByRole('dialog').getByRole('button', { name: /OK|确定|确认|保存/i }).click()
  await expect(page.getByRole('cell', { name: 'First production project', exact: true })).toBeVisible()
  const listed = await (await page.request.get('/api/starter/tenants/alpha/projects', { headers })).json()
  expect(listed.data).toHaveLength(1)
  expect(listed.data[0]).toMatchObject({ ownerId: subject, tenantId: 'alpha' })
  await rowAction(page, 'First production project', '编辑')
  await page.getByRole('dialog').getByRole('textbox').fill('First revised project')
  await page.getByRole('dialog').getByRole('button', { name: /OK|确定|确认|保存/i }).click()
  await expect(page.getByRole('cell', { name: 'First revised project', exact: true })).toBeVisible()
  await rowAction(page, 'First revised project', '删除')
  await page.getByRole('dialog').getByRole('button', { name: '删除', exact: true }).click()
  await expect(page.getByText('暂无记录')).toBeVisible()
  const replay = JSON.parse(cli('account-apply', [...args, '-password-env', 'STARTER_ACCOUNT_PASSWORD'], { STARTER_ACCOUNT_PASSWORD: 'must-not-reset-existing-password' }))
  expect(replay).toMatchObject({ status: 'already_provisioned', userId: applied.userId })
  const oldLogin = await request.post(`http://127.0.0.1:${process.env.STARTER_E2E_BACKEND_PORT || 18888}/base/login`, { data: { username: 'firstuser', password } })
  const logged = await oldLogin.json()
  expect(logged.code).toBe(0)
  // Identity projection is not authorization; the distinct no-role and explicit-role stages above verify actual access.
  expect(logged.data.user).toMatchObject({ uuid: firstUUID, userName: 'firstuser', nickName: 'firstuser' })
  const wrongLogin = await request.post(`http://127.0.0.1:${process.env.STARTER_E2E_BACKEND_PORT || 18888}/base/login`, { data: { username: 'firstuser', password: 'must-not-reset-existing-password' } })
  expect((await wrongLogin.json()).code).not.toBe(0)
})

test('external-only provisioning creates no local password or implicit business access', async ({ request }) => {
  const path = planFile('externaluser', '00000000-0000-4000-8000-000000000021', 'external-only')
  const checked = JSON.parse(cli('account-check', ['-plan', path]))
  const applied = JSON.parse(cli('account-apply', ['-plan', path, '-plan-sha256', checked.planSha256]))
  expect(applied).toMatchObject({ status: 'provisioned', mode: 'external-only' })
  const login = await request.post(`http://127.0.0.1:${process.env.STARTER_E2E_BACKEND_PORT || 18888}/base/login`, { data: { username: 'externaluser', password: 'test-password-cannot-be-accepted' } })
  const body = await login.json()
  expect(body.code).not.toBe(0)
  expect(body.data?.token).toBeFalsy()
  expect((await request.get(`http://127.0.0.1:${process.env.STARTER_E2E_BACKEND_PORT || 18888}/starter/me`)).status()).toBe(401)
})
