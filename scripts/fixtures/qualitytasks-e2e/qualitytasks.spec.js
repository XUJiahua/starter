import { test, expect } from '@playwright/test'
import { readFileSync } from 'node:fs'
const personas = JSON.parse(readFileSync(process.env.STARTER_E2E_PERSONAS, 'utf8'))
const nameLabel = '任务的完整业务名称与编号说明（必填）'
const statusLabel = '当前任务的处理状态与异常说明'
// Row actions live in a per-record menu whose trigger names the record.
async function rowAction(page, name, action) {
  await page.getByRole('button', { name: `“${name}”的更多操作`, exact: true }).filter({ visible: true }).click()
  await page.getByRole('menuitem', { name: action, exact: true }).filter({ visible: true }).click()
}
// Language is switched from the account menu; the tabs bar is an optional, off-by-default shell feature.
async function chooseLanguage(page, language) {
  const trigger = page.getByRole('button', { name: /^(账号 |Account )/ })
  if (await trigger.getAttribute('aria-expanded') !== 'true') await trigger.click()
  await page.locator('.account-panel').getByRole('combobox', { name: /^(语言|Language)$/ }).selectOption(language)
  await page.keyboard.press('Escape')
}
async function login(page, user = 'alice') {
  await page.goto('/#/starter/qualitytasks?tenant=alpha')
  await page.getByPlaceholder('请输入用户名').fill(personas.usernames[user])
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(personas.password)
  await page.getByRole('button', { name: /登\s*录/ }).click()
  await expect(page.getByRole('heading', { name: '产品质量任务管理' })).toBeVisible()
}
async function create(page) {
  await page.getByRole('button', { name: '新建产品质量任务' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: nameLabel }).fill('质量任务编号 Q-006')
  const response = page.waitForResponse((res) => res.request().method() === 'POST' && res.url().endsWith('/qualitytasks'))
  await dialog.getByRole('button', { name: '保存', exact: true }).click()
  const result = await response
  expect(result.status()).toBe(200)
  await expect(dialog).not.toBeVisible()
  return (await result.json()).data
}
for (const width of [320, 390, 1280]) test(`untouched generated long labels and declared captions at ${width}`, async ({ page }, info) => {
  await page.setViewportSize({ width, height: 900 })
  await login(page)
  const record = await create(page)
  await expect(page.getByText('待处理 & "复核"', { exact: true }).filter({ visible: true })).toBeVisible()
  await rowAction(page, '质量任务编号 Q-006', '编辑')
  const dialog = page.getByRole('dialog')
  const combo = dialog.getByRole('combobox', { name: statusLabel })
  await combo.press('Enter')
  await page.getByRole('listbox').getByRole('option', { name: '已关闭 / 完成', exact: true }).click()
  await expect(page.getByRole('listbox')).not.toBeVisible()
  const geometry = await dialog.evaluate((el) => {
    const bounds = (node) => { const r = node.getBoundingClientRect(); return { x: r.x, y: r.y, right: r.right, bottom: r.bottom, width: r.width, height: r.height } }
    return { viewport: innerWidth, dialog: bounds(el), labels: [...el.querySelectorAll('label')].map((label) => ({ text: label.textContent, font: getComputedStyle(label).fontSize, box: bounds(label) })), controls: [...el.querySelectorAll('input,button,[role="switch"]')].map(bounds) }
  })
  expect(geometry.dialog.width).toBeLessThanOrEqual(width)
  expect(geometry.dialog.x).toBeGreaterThanOrEqual(0)
  for (const label of geometry.labels) expect(label.box.right).toBeLessThanOrEqual(width)
  await info.attach('geometry-normal-text-size', { body: JSON.stringify(geometry), contentType: 'application/json' })
  await page.screenshot({ path: info.outputPath('long-label-form.png'), fullPage: true, animations: 'disabled' })
  const response = page.waitForResponse((res) => res.request().method() === 'PATCH' && res.url().endsWith('/' + record.id))
  await dialog.getByRole('button', { name: '保存', exact: true }).focus()
  await page.keyboard.press('Enter')
  expect((await (await response).json()).data.status).toBe('closed')
  await expect(dialog).toBeHidden()
  await expect(page.getByText('已关闭 / 完成', { exact: true }).filter({ visible: true })).toBeVisible()
})
test('declared constructor enum key retains caption and neutral tone through real CRUD', async ({ page }, info) => {
  await login(page)
  const record = await create(page), caption = '构造阶段（默认色调）'
  await rowAction(page, '质量任务编号 Q-006', '编辑')
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('combobox', { name: statusLabel }).press('Enter')
  await page.getByRole('listbox').getByRole('option', { name: caption, exact: true }).click()
  const updated = page.waitForResponse((res) => res.request().method() === 'PATCH' && res.url().endsWith('/' + record.id))
  await dialog.getByRole('button', { name: '保存', exact: true }).click()
  const response = await updated
  expect(response.status()).toBe(200)
  expect((await response.json()).data.status).toBe('constructor')
  const cell = page.getByRole('cell', { name: caption, exact: true })
  await expect(cell).toBeVisible()
  await expect(cell.locator('[data-tone]')).toHaveAttribute('data-tone', 'neutral')
  await rowAction(page, '质量任务编号 Q-006', '编辑')
  await expect(dialog.getByText(caption, { exact: true })).toBeVisible()
  await dialog.getByRole('button', { name: '取消', exact: true }).click()
  await page.goto(`/#/starter/qualitytasks/${record.id}?tenant=alpha`)
  expect(record.title).toBe('质量任务编号 Q-006')
  await expect(page.getByRole('complementary').getByRole('heading', { name: record.title, exact: true })).toBeVisible()
  await expect(page.getByRole('complementary').getByText(caption, { exact: true })).toBeVisible()
  await expect(page.getByRole('complementary').locator('[data-tone]')).toHaveAttribute('data-tone', 'neutral')
  await page.screenshot({ path: info.outputPath('normal-constructor-neutral.png'), fullPage: true, animations: 'disabled' })
})
test('hidden detail deep link, refresh, Back, invalid IDs and dirty tenant cancellation', async ({ page }) => {
  await login(page)
  const record = await create(page)
  const detail = `/#/starter/qualitytasks/${record.id}?tenant=alpha`
  await page.goto(detail)
  await expect(page.getByRole('heading', { name: '质量任务编号 Q-006', exact: true })).toBeVisible()
  await expect(page.getByRole('complementary', { name: '质量任务编号 Q-006', exact: true })).toBeVisible()
  const navigation = page.getByRole('navigation', { name: '业务导航' })
  await expect(navigation.getByRole('link', { name: '产品质量任务详情' })).toHaveCount(0)
  await expect(navigation.getByRole('link', { name: '产品质量任务管理' })).toHaveAttribute('aria-current', 'location')
  // 011 removes the redundant shell breadcrumb; the real detail return anchor
  // and current page tab retain its location and reverse-navigation contract.
  await expect(page.getByRole('navigation', { name: '面包屑' })).toHaveCount(0)
  // Wide viewports show the detail beside the list; the list itself is the return path.
  await expect(page.getByRole('main').getByRole('link', { name: '质量任务编号 Q-006', exact: true })).toHaveAttribute('aria-current', 'true')
  await expect(page.getByRole('button', { name: '关闭详情', exact: true })).toBeVisible()
  // Location lives in the URL; the optional tabs bar is off by default.
  await expect(page).toHaveURL(new RegExp(record.id + '\\?tenant=alpha$'))
  await expect(page.getByRole('navigation', { name: '已打开页面' })).toHaveCount(0)
  await page.reload()
  await expect(page.getByRole('heading', { name: '质量任务编号 Q-006', exact: true })).toBeVisible()
  await expect(page.getByRole('complementary').getByText('质量任务编号 Q-006', { exact: true })).toBeVisible()
  await page.screenshot({ path: test.info().outputPath('normal-live-detail.png'), fullPage: true, animations: 'disabled' })
  await page.getByRole('complementary').getByRole('button', { name: '编辑', exact: true }).click()
  await page.getByRole('textbox', { name: nameLabel }).fill('尚未保存')
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  const refreshed = page.waitForResponse((res) => res.url().endsWith('/starter/capabilities'))
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await (await refreshed).finished()
  await page.evaluate(() => new Promise(requestAnimationFrame))
  await expect(page.getByRole('textbox', { name: nameLabel })).toHaveValue('尚未保存')
  await page.evaluate(() => { location.hash = '/starter/qualitytasks?tenant=beta' })
  const leaveDialog = page.getByRole('dialog').filter({ has: page.getByRole('button', { name: '继续编辑', exact: true }) })
  await leaveDialog.getByRole('button', { name: '继续编辑', exact: true }).click()
  await expect(leaveDialog).toBeHidden()
  await expect(page).toHaveURL(/tenant=alpha/)
  await expect(page.getByRole('textbox', { name: nameLabel })).toHaveValue('尚未保存')
  await page.evaluate(() => { location.hash = '/starter/qualitytasks?tenant=alpha' })
  await page.getByRole('dialog').getByRole('button', { name: '离开', exact: true }).click()
  await expect(page.getByRole('dialog', { name: '编辑产品质量任务', exact: true })).toBeHidden()
  await expect(page).toHaveURL(/\/qualitytasks\?tenant=alpha$/)
  await expect(page.getByRole('heading', { name: '产品质量任务管理' })).toBeVisible()
  await page.goBack()
  await expect(page.getByRole('heading', { name: '质量任务编号 Q-006', exact: true })).toBeVisible()
  for (const id of ['invalid', '00000000-0000-0000-0000-000000000001']) {
    await page.goto('/#/starter/qualitytasks/' + id + '?tenant=alpha')
    await expect(page.getByRole('alert')).toContainText(id === 'invalid' ? '请求内容无效' : '记录不存在')
  }
  await page.goto('/#/starter/qualitytasks?tenant=alpha')
  await page.getByRole('combobox', { name: '当前空间', exact: true }).selectOption('beta')
  await expect(page).toHaveURL(/tenant=beta/)
  await expect(page.getByRole('combobox', { name: '当前空间', exact: true })).toHaveValue('beta')
  const betaList = page.waitForResponse(response => response.request().method() === 'GET' && new URL(response.url()).pathname === '/api/starter/tenants/beta/qualitytasks')
  await page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '产品质量任务管理', exact: true }).click()
  const betaResponse = await betaList; expect(betaResponse.status()).toBe(200); expect((await betaResponse.json()).data).toEqual([])
  await expect(page.getByRole('heading', { name: '产品质量任务管理', exact: true })).toBeVisible()
  await expect(page.getByRole('cell', { name: '质量任务编号 Q-006', exact: true })).toHaveCount(0)

})
test('hidden detail ownership grants no read/create permissions', async ({ page }) => {
  await login(page, 'writer')
  await expect(page.getByRole('button', { name: '新建产品质量任务' })).toBeEnabled()
  await page.goto('/#/starter/qualitytasks/00000000-0000-0000-0000-000000000001?tenant=alpha')
  await expect(page.getByText('403：没有此租户的页面访问权限')).toBeVisible()
  await expect(page.getByRole('button', { name: '保存详情' })).toHaveCount(0)
})
test('fault-injected-live unknown enum stays identifiable and is never silently replaced', async ({ page }) => {
  await login(page)
  const record = await create(page)
  await page.route('**/api/starter/tenants/alpha/qualitytasks?*', async (route) => {
    const response = await route.fetch(), body = await response.json()
    body.data = body.data.map((row) => row.id === record.id ? { ...row, status: 'unexpected_key' } : row)
    await route.fulfill({ response, json: body })
  })
  await page.getByRole('button', { name: '刷新数据', exact: true }).click()
  await expect(page.getByRole('cell', { name: '未知当前任务的处理状态与异常说明（unexpected_key）', exact: true })).toBeVisible()
  await rowAction(page, '质量任务编号 Q-006', '编辑')
  await expect(page.getByRole('dialog').getByText('未知当前任务的处理状态与异常说明（unexpected_key）', { exact: true }).last()).toBeVisible()
  let writes = 0
  page.on('request', request => { if (request.method() === 'PATCH') writes++ })
  await page.getByRole('dialog').getByRole('button', { name: '保存', exact: true }).click()
  await expect(page.getByRole('dialog').getByRole('alert')).toContainText(statusLabel)
  expect(writes).toBe(0)
  const token = await page.evaluate(() => localStorage.getItem('token'))
  const rejected = await page.request.patch(`/api/starter/tenants/alpha/qualitytasks/${record.id}`, { headers: { 'x-token': token }, data: { ...Object.fromEntries(['title', 'status', 'priority', 'urgent'].filter(key => key in record).map(key => [key, record[key]])), status: 'unexpected_key', version: record.version } })
  expect(rejected.status()).toBe(400)

})

test('fault-injected-live late detail response cannot restore revoked data or navigation ownership', async ({ page }) => {
  await login(page)
  const record = await create(page)
  const signedIn = await page.request.post('/api/base/login', { data: { username: personas.usernames.manager, password: personas.password } })
  const headers = { 'x-token': (await signedIn.json()).data.token }
  const access = '/api/starter/tenants/alpha'
  const rolesResponse = await page.request.get(access + '/roles', { headers })
  const roles = (await rolesResponse.json()).data
  const role = roles.find((r) => r.name === 'Module reader ' + personas.subjects.alice)
  expect(role).toBeTruthy()
  const permissions = { ...role.permissions }
  delete permissions['qualitytasks.read']
  const change = { name: role.name, description: role.description, enabled: role.enabled, version: role.version, permissions, reason: 'explicit narrow read revocation' }
  const preview = await page.request.post(access + '/role-preview', { headers, data: { id: role.id, ...change } })
  expect(preview.status()).toBe(200)
  expect((await preview.json()).data.after.permissions['qualitytasks.read']).toBeUndefined()
  let release, fetched
  const barrier = new Promise((resolve) => { fetched = resolve })
  const delayed = new Promise((resolve) => { release = resolve })
  await page.route(`**/api/starter/tenants/alpha/qualitytasks/${record.id}`, async (route) => {
    const response = await route.fetch()
    expect(response.status()).toBe(200)
    fetched()
    await delayed
    await route.fulfill({ response })
  })
  const lateResponse = page.waitForResponse((res) => res.url().endsWith('/qualitytasks/' + record.id) && res.request().method() === 'GET')
  await page.goto(`/#/starter/qualitytasks/${record.id}?tenant=alpha`)
  await barrier
  const applied = await page.request.patch(access + '/roles/' + role.id, { headers, data: change })
  expect(applied.status()).toBe(200)
  await page.getByRole('button', { name: '刷新权限', exact: true }).click()
  await expect(page.getByText('403：没有此租户的页面访问权限')).toBeVisible()
  release()
  await (await lateResponse).finished()
  await page.evaluate(() => new Promise(requestAnimationFrame))
  await expect(page.getByRole('heading', { name: '质量任务编号 Q-006' })).toHaveCount(0)
  await expect(page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '产品质量任务管理' })).not.toHaveAttribute('aria-current', 'location')
  await expect(page).toHaveURL(new RegExp(record.id + '[?]tenant=alpha$'))
})

test('absent generated read key denies until a distinct zero-data manager explicitly authorizes through role UI', async ({ page, browser }, info) => {
  await login(page)
  const record = await create(page)
  const operatorLogin = await page.request.post('/api/base/login', { data: { username: personas.usernames.manager, password: personas.password } })
  const operatorHeaders = { 'x-token': (await operatorLogin.json()).data.token }
  const access = '/api/starter/tenants/alpha'
  const roles = (await (await page.request.get(access + '/roles', { headers: operatorHeaders })).json()).data
  const role = roles.find((r) => r.name === 'Module reader ' + personas.subjects.alice)
  const permissions = { ...role.permissions }
  delete permissions['qualitytasks.read']
  const change = { name: role.name, description: role.description, enabled: role.enabled, version: role.version, permissions, reason: 'explicit narrow read revocation' }
  const preview = await page.request.post(access + '/role-preview', { headers: operatorHeaders, data: { id: role.id, ...change } })
  expect(preview.status()).toBe(200)
  expect((await preview.json()).data.after.permissions['qualitytasks.read']).toBeUndefined()
  expect((await page.request.patch(access + '/roles/' + role.id, { headers: operatorHeaders, data: change })).status()).toBe(200)
  await page.goto(`/#/starter/qualitytasks/${record.id}?tenant=alpha`)
  await expect(page.getByText('403：没有此租户的页面访问权限')).toBeVisible()
  const context = await browser.newContext({ locale: 'zh-CN', baseURL: new URL(page.url()).origin })
  const admin = await context.newPage()
  try {
    await login(admin, 'manager')
    const signedIn = await admin.request.post('/api/base/login', { data: { username: personas.usernames.manager, password: personas.password } })
    const headers = { 'x-token': (await signedIn.json()).data.token }
    const ownList = await admin.request.get('/api/starter/tenants/alpha/qualitytasks', { headers }); expect(ownList.status()).toBe(200); expect((await ownList.json()).data).toEqual([])
    expect((await admin.request.get('/api/starter/tenants/alpha/qualitytasks/' + record.id, { headers })).status()).toBe(404)
    expect((await admin.request.post('/api/starter/tenants/alpha/qualitytasks', { headers, data: { title: 'denied', status: 'open', priority: 1, urgent: false } })).status()).toBe(403)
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
    const read = admin.getByRole('combobox', { name: 'qualitytasks · 读取', exact: true })
    await expect(read).toHaveValue('none')
    await read.selectOption('own')
    await admin.getByLabel('变更原因', { exact: true }).fill('explicit own read restore')
    await admin.getByRole('button', { name: '预览影响', exact: true }).click()
    const confirmation = admin.getByRole('dialog', { name: '角色变更影响预览', exact: true })
    await expect(confirmation).toContainText('qualitytasks.read')
    const applied = admin.waitForResponse((response) => response.request().method() === 'PATCH' && response.url().endsWith('/roles/' + role.id))
    await confirmation.getByRole('button', { name: '确认保存', exact: true }).click()
    const result = await applied
    expect(result.status()).toBe(200)
    expect(result.request().postDataJSON().name).toBe(role.name)
    expect(result.request().postDataJSON().permissions['qualitytasks.read']).toBe('own')
    await info.attach('explicit-generated-key-role-ui', { body: JSON.stringify({ actor: personas.subjects.manager, beneficiary: personas.subjects.alice, key: 'qualitytasks.read', scope: 'own', status: result.status() }), contentType: 'application/json' })
  } finally { await context.close() }
  await page.getByRole('button', { name: '刷新权限', exact: true }).click()
  await expect(page.getByRole('heading', { name: '质量任务编号 Q-006', exact: true })).toBeVisible()
})


test('unmodified rich product bilingual 65-row query, read-only deep link and return state', async ({ page, browser }, info) => {
  test.setTimeout(60000)
  await login(page)
  const token = await page.evaluate(() => localStorage.getItem('token'))
  for (let i = 0; i < 65; i++) {
    const response = await page.request.post('/api/starter/tenants/alpha/qualitytasks', { headers: { 'x-token': token }, data: { title: `Product ${String(i).padStart(2, '0')}`, status: i % 2 ? 'open' : 'closed', priority: 2, urgent: false } })
    expect(response.status()).toBe(200)
  }
  await chooseLanguage(page, 'en-US')
  await page.getByRole('searchbox', { name: 'Search Product quality tasks', exact: true }).fill('Product')
  await page.getByRole('searchbox', { name: 'Search Product quality tasks', exact: true }).press('Enter')
  await page.getByRole('columnheader', { name: /Full business task name/ }).getByRole('button').click()
  await expect(page).toHaveURL(/sort=title&direction=asc/)
  // Filters apply when changed.
  await page.getByRole('combobox', { name: 'Current task status and exception notes', exact: true }).selectOption('open')
  await expect(page).toHaveURL(/filter.status=open/)
  await expect(page.getByRole('link', { name: 'Product 01', exact: true })).toBeVisible()
  const timings = [], writes = []
  page.on('request', request => { if (request.url().includes('/qualitytasks') && ['POST', 'PATCH', 'DELETE'].includes(request.method())) writes.push(request.method()) })
  for (const language of ['zh-CN', 'en-US']) {
    await chooseLanguage(page, language)
    for (let i = 0; i < 20; i++) {
      const query = i % 2 ? 'Product' : 'Product 0'
      const input = page.getByRole('searchbox', { name: language === 'zh-CN' ? '查找产品质量任务' : 'Search Product quality tasks', exact: true })
      await input.fill(query)
      const pending = page.waitForResponse(response => { const url = new URL(response.url()); return response.request().method() === 'GET' && url.pathname.endsWith('/qualitytasks') && url.searchParams.get('q') === query })
      const started = performance.now()
      await input.press('Enter')
      const response = await pending, body = await response.json()
      expect(response.status()).toBe(200)
      expect(body.data).toHaveLength(i % 2 ? 20 : 5)
      expect(body.meta.hasMore).toBe(Boolean(i % 2))
      await expect(page.getByRole('status').filter({ hasText: i % 2 ? /1–20/ : /1–5/ })).toBeVisible()
      timings.push({ language, query, ms: performance.now() - started, rows: body.data.length, responseBytes: Buffer.byteLength(JSON.stringify(body)) })
    }
  }
  expect(writes).toEqual([])
  const browserMetrics = await page.evaluate(() => ({ userAgent: navigator.userAgent, hardwareConcurrency: navigator.hardwareConcurrency, navigation: performance.getEntriesByType('navigation').map(entry => ({ duration: entry.duration, domContentLoaded: entry.domContentLoadedEventEnd, transferSize: entry.transferSize })), resources: performance.getEntriesByType('resource').filter(entry => /\.(js|css)(?:$|[?])/.test(entry.name)).map(entry => ({ path: new URL(entry.name).pathname, transferSize: entry.transferSize, decodedBodySize: entry.decodedBodySize, duration: entry.duration })) }))
  await info.attach('production-query-performance', { body: JSON.stringify({ format: 'starter-browser-query-performance/v1', fixtureRows: 65, measurements: timings, browserMetrics, scope: 'actual embedded authorized enum-filtered queries,20 interactions per language; private loopback device measurement, no cold-cache or general SLA claim' }), contentType: 'application/json' })
  await page.getByRole('button', { name: 'Next', exact: true }).click()
  await expect(page).toHaveURL(/offset=20/)
  const link = page.getByRole('link', { name: /^Product \d/ }).first()
  const href = await link.getAttribute('href'), label = await link.textContent()
  await link.click()
  await expect(page.getByRole('heading', { name: label, exact: true })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('heading', { name: label, exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Close details', exact: true }).click()
  await expect(page).toHaveURL(/offset=20/)
  const context = await browser.newContext({ locale: 'zh-CN', baseURL: new URL(page.url()).origin })
  try {
    const reader = await context.newPage()
    await login(reader, 'reader')
    await reader.goto(href)
    await expect(reader.getByRole('heading', { name: label, exact: true })).toBeVisible()
    await expect(reader.getByRole('complementary').getByRole('button', { name: '编辑', exact: true })).toHaveCount(0)
    await reader.reload()
    await expect(reader.getByRole('heading', { name: label, exact: true })).toBeVisible()
  } finally { await context.close() }
})
test('unmodified rich product real conflict retains draft until explicit version adoption', async ({ page }) => {
  await login(page)
  const record = await create(page)
  await rowAction(page, '质量任务编号 Q-006', '编辑')
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: nameLabel }).fill('My preserved input')
  const token = await page.evaluate(() => localStorage.getItem('token'))
  const concurrent = await page.request.patch(`/api/starter/tenants/alpha/qualitytasks/${record.id}`, { headers: { 'x-token': token }, data: { title: 'Concurrent value', status: record.status, priority: record.priority, urgent: record.urgent, version: record.version } })
  expect(concurrent.status()).toBe(200)
  await dialog.getByRole('button', { name: '保存', exact: true }).click()
  await expect(dialog.getByRole('button', { name: '保存', exact: true })).toBeDisabled()
  await expect(dialog.getByRole('textbox', { name: nameLabel })).toHaveValue('My preserved input')
  await dialog.getByRole('button', { name: '读取当前记录用于对照', exact: true }).click()
  await expect(dialog.getByRole('definition').filter({ hasText: /^Concurrent value\s*已变化$/ })).toBeVisible()
  await dialog.getByRole('button', { name: '保留我的输入，基于最新版本继续编辑', exact: true }).click()
  await dialog.getByRole('button', { name: '保存', exact: true }).click()
  await expect(dialog).toBeHidden()
})
test('fault-injected-live unmodified rich product commit followed by gateway 502 never replays POST', async ({ page }) => {
  await login(page)
  let writes = 0
  await page.route('**/api/starter/tenants/alpha/qualitytasks', async route => {
    if (route.request().method() !== 'POST') return route.continue()
    writes++
    const response = await route.fetch()
    expect(response.status()).toBe(200)
    await route.fulfill({ status: 502, contentType: 'text/plain', body: 'Bad Gateway' })
  })
  await page.getByRole('button', { name: '新建产品质量任务', exact: true }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: nameLabel }).fill('Committed gateway failure')
  await dialog.getByRole('button', { name: '保存', exact: true }).click()
  await expect(dialog.getByRole('button', { name: '保存', exact: true })).toBeDisabled()
  await expect(dialog.getByRole('textbox', { name: nameLabel })).toHaveValue('Committed gateway failure')
  await dialog.locator('form').evaluate(form => form.requestSubmit())
  expect(writes).toBe(1)
  const token = await page.evaluate(() => localStorage.getItem('token'))
  const records = await page.request.get('/api/starter/tenants/alpha/qualitytasks?q=Committed%20gateway%20failure', { headers: { 'x-token': token } })
  expect(records.status()).toBe(200)
  expect((await records.json()).data).toHaveLength(1)
})
