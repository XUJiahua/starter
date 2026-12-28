import { test, expect } from '@playwright/test'
import { readFileSync } from 'node:fs'
const personas = JSON.parse(readFileSync(process.env.STARTER_E2E_PERSONAS, 'utf8'))
async function login(page, name) {
  await page.goto('/#/starter?tenant=alpha'); await page.getByPlaceholder('请输入用户名').fill(personas.usernames[name])
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(personas.password)
  await page.getByRole('button', { name: /登\s*录/ }).click()
  await expect(page.getByRole('heading', { name: '工作台' })).toBeVisible()
}
async function token(request, name) {
  const response = await request.post('/api/base/login', { data: { username: personas.usernames[name], password: personas.password } })
  expect(response.status()).toBe(200); const body = await response.json(); expect(body.code).toBe(0); return body.data.token
}
test('module contribution discovers stocktasks; explicit command grant preserves owner and read-only ceilings', async ({ page, browser }, testInfo) => {
  await login(page, 'alice')
  await page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '库存任务管理' }).click()
  const endpoint = '/api/starter/tenants/alpha/stocktasks'
  const alice = await token(page.request, 'alice'), bob = await token(page.request, 'bob')
  const foreign = await page.request.post(endpoint, { headers: { 'x-token': bob }, data: { stock: 21, enabled: false } })
  expect(foreign.status()).toBe(200)
  await page.getByRole('button', { name: '新建库存任务' }).click()
  await page.getByRole('dialog').getByRole('spinbutton', { name: '库存量' }).fill('9')
  const created = page.waitForResponse((response) => response.request().method() === 'POST' && response.url().endsWith('/stocktasks'))
  await page.getByRole('dialog').getByRole('button', { name: '保存' }).click()
  const record = (await (await created).json()).data
  const row = page.getByRole('row').filter({ has: page.getByRole('cell', { name: '9', exact: true }) })
  await expect(row).toBeVisible(); await expect(page.getByRole('cell', { name: '21', exact: true })).toHaveCount(0)
  // The module command lives on the record's detail view.
  await row.getByRole('link').click()
  const command = page.getByRole('complementary').getByRole('button', { name: '启用库存任务', exact: true })
  await expect(command).toBeDisabled()
  expect((await page.request.post(endpoint + '/' + record.id + '/activate', { headers: { 'x-token': alice }, data: { version: record.version } })).status()).toBe(403)
  const managerToken = await token(page.request, 'manager'), headers = { 'x-token': managerToken }, access = '/api/starter/tenants/alpha'
  const rolesResponse = await page.request.get(access + '/roles', { headers }); expect(rolesResponse.status()).toBe(200)
  const role = (await rolesResponse.json()).data.find(value => value.name === 'Module reader ' + personas.subjects.alice)
  expect(role).toBeTruthy()
  const change = { id: role.id, name: role.name, description: role.description, enabled: role.enabled, version: role.version, permissions: { ...role.permissions, 'stocktasks.activate': 'own' }, reason: 'bounded generated command grant' }
  const preview = await page.request.post(access + '/role-preview', { headers, data: change }); expect(preview.status()).toBe(200)
  expect((await preview.json()).data.after.permissions['stocktasks.activate']).toBe('own')
  // The distinct manager holds precisely the own ranges it grants. Its own
  // empty list and foreign-row denial prove it cannot read Alice's business data.
  expect(personas.subjects.manager).not.toBe(personas.subjects.alice)
  expect(personas.subjects.manager).not.toBe(personas.subjects.operator)
  const adminContext = await browser.newContext({ baseURL: new URL(page.url()).origin }), admin = await adminContext.newPage()
  try {
    await login(admin, 'manager')
    const adminToken = await token(admin.request, 'manager')
    const principal = await admin.request.get('/api/starter/me', { headers: { 'x-token': adminToken } })
    expect('gva:' + (await principal.json()).data.account.id).toBe(personas.subjects.manager)
    const ownList = await admin.request.get(endpoint, { headers: { 'x-token': adminToken } }); expect(ownList.status()).toBe(200); expect((await ownList.json()).data).toEqual([])
    expect((await admin.request.get(endpoint + '/' + record.id, { headers: { 'x-token': adminToken } })).status()).toBe(404)
    expect((await admin.request.post(endpoint, { headers: { 'x-token': adminToken }, data: { stock: 99, enabled: false } })).status()).toBe(403)
    await admin.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '角色与授权', exact: true }).click()
    // The list shows the readable title and a short role reference. Verify
    // the exact generated name and role ID in the real editor before granting.
    const roleRow = admin.getByRole('row').filter({ has: admin.getByRole('cell', { name: /^Module reader / }) })
    await expect(roleRow).toHaveCount(1)
    await expect(roleRow).toContainText('…' + role.id.slice(-6))
    await expect(roleRow).not.toContainText(role.name)
    await roleRow.getByRole('button', { name: '查看 / 编辑', exact: true }).click()
    const details = admin.getByRole('dialog', { name: '角色详情', exact: true })
    await details.getByRole('button', { name: '查看或修改原名', exact: true }).click()
    await expect(details.getByRole('textbox', { name: '角色名称', exact: true })).toHaveValue(role.name)
    await expect(details.getByText(role.id, { exact: true })).toBeVisible()
    const command = admin.getByRole('combobox', { name: 'stocktasks.activate', exact: true })
    await expect(command).toHaveValue('none')
    await command.selectOption('own')
    await testInfo.attach('stocktasks-real-role-matrix', { body: await admin.screenshot({ fullPage: true }), contentType: 'image/png' })
    await admin.getByLabel('变更原因', { exact: true }).fill('bounded own command grant')
    await admin.getByRole('button', { name: '预览影响', exact: true }).click()
    const confirmation = admin.getByRole('dialog', { name: '角色变更影响预览', exact: true })
    await expect(confirmation).toContainText('stocktasks.activate')
    const applied = admin.waitForResponse(response => response.request().method() === 'PATCH' && response.url().endsWith('/roles/' + role.id))
    await confirmation.getByRole('button', { name: '确认保存', exact: true }).click()
    const appliedResponse = await applied
    expect(appliedResponse.status()).toBe(200)
    expect(appliedResponse.request().postDataJSON().name).toBe(role.name)
    expect(appliedResponse.request().postDataJSON().permissions['stocktasks.activate']).toBe('own')
    await testInfo.attach('stocktasks-role-ui-request', { body: Buffer.from(JSON.stringify({ actor: personas.subjects.manager, beneficiary: personas.subjects.alice, method: appliedResponse.request().method(), url: appliedResponse.url(), status: appliedResponse.status(), roleId: role.id, permission: 'stocktasks.activate', scope: 'own' })), contentType: 'application/json' })
    await expect(admin.getByRole('status').filter({ hasText: '角色已保存' })).toBeVisible()
  } finally { await adminContext.close() }
  await page.getByRole('button', { name: '刷新权限', exact: true }).click()
  const activated = page.waitForResponse(response => response.request().method() === 'POST' && response.url().endsWith('/' + record.id + '/activate'))
  await command.click()
  const activatedResponse = await activated
  expect(activatedResponse.status()).toBe(200)
  expect((await activatedResponse.json()).data.enabled).toBe(true)
  await testInfo.attach('stocktasks-alice-activation-request', { body: Buffer.from(JSON.stringify({ actor: personas.subjects.alice, method: activatedResponse.request().method(), url: activatedResponse.url(), status: activatedResponse.status(), recordId: record.id })), contentType: 'application/json' })
  await expect(row.getByRole('cell', { name: '是', exact: true })).toBeVisible()
  expect((await page.request.post(endpoint + '/' + record.id + '/activate', { headers: { 'x-token': alice }, data: { version: record.version } })).status()).toBe(409)
  const context = await browser.newContext({ baseURL: new URL(page.url()).origin }), reader = await context.newPage()
  try {
    await login(reader, 'reader'); await reader.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '库存任务管理' }).click()
    await expect(reader.getByRole('button', { name: '新建库存任务' })).toBeDisabled()
    await reader.goto(`/#/starter/stocktasks/${record.id}?tenant=alpha`)
    await expect(reader.getByRole('complementary').getByRole('button', { name: '启用库存任务', exact: true })).toBeDisabled()
    const readerToken = await token(reader.request, 'reader')
    expect((await reader.request.post(endpoint + '/' + record.id + '/activate', { headers: { 'x-token': readerToken }, data: { version: record.version + 1 } })).status()).toBe(403)
  } finally { await context.close() }
})
