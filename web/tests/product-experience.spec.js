import { test, expect } from '@playwright/test'
import { openPageTabs } from './helpers/shell.js'
import { chooseLanguage } from './helpers/account.js'
import { createRole, fixturePassword, freshAccount, json, loginToken, signIn, tenantBase } from './helpers/identity.js'

for (const module of ['customers', 'projects', 'attachments', 'workorders']) test(`R1 SP2 fault-injected-live ${module} failed next page never relabels old records`, async ({ page }, info) => {
  await login(page)
  const token = await page.evaluate(() => localStorage.getItem('token')), headers = { 'x-token': token }
  const field = ['projects', 'workorders'].includes(module) ? 'title' : 'name'
  for (let i = 0; i < 41; i++) {
    const name = `R1 Page ${String(i).padStart(2, '0')}`
    const options = module === 'attachments' ? { multipart: { file: { name, mimeType: 'text/plain', buffer: Buffer.from('R1 pagination fixture') } } } : { data: module === 'workorders' ? { title: name, status: 'open', priority: 1, urgent: false } : { [field]: name, ...(module === 'customers' ? { phone: '' } : {}) } }
    expect((await page.request.post(`/api/starter/tenants/alpha/${module}`, { headers, ...options })).status()).toBe(200)
  }
  await page.goto(`/#/starter/${module}?tenant=alpha&q=R1%20Page&sort=${field}&direction=asc&offset=0`)
  await expect(page.getByRole('link', { name: 'R1 Page 00', exact: true }).filter({ visible: true })).toBeVisible()
  // The count is authorized and filtered server-side: exactly the 41 seeded rows.
  await expect(page.getByRole('status').filter({ hasText: '第 1–20 条，共 41 条' })).toBeVisible()
  let intercepted = 0, secondPage
  await page.route(`**/starter/tenants/alpha/${module}?*`, async route => {
    if (new URL(route.request().url()).searchParams.get('offset') !== '20') return route.continue()
    const response = await route.fetch()
    expect(response.status()).toBe(200)
    const data = await response.json(); expect(data.data).toHaveLength(20); expect(data.meta).toMatchObject({ offset: 20, hasMore: true })
    secondPage = data.data.map(row => row[field]); intercepted++
    await route.fulfill({ status: 500, json: { code: 500, error: { key: 'internal' } } })
  })
  await page.getByRole('button', { name: '下一页', exact: true }).click()
  await expect(page.getByRole('alert')).toBeVisible()
  await expect(page).toHaveURL(/offset=20/)
  expect(intercepted).toBe(1)
  await expect(page.getByRole('status').filter({ hasText: '21–40' })).toHaveCount(0)
  await expect(page.getByRole('status').filter({ hasText: '共 41 条' })).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'R1 Page 00', exact: true }).filter({ visible: true })).toHaveCount(0)
  await expect(page.getByRole('button', { name: '下一页', exact: true })).toBeDisabled()
  await page.screenshot({ path: info.outputPath('failed-next-page.png'), fullPage: true, animations: 'disabled' })
  await page.unroute(`**/starter/tenants/alpha/${module}?*`)
  await page.getByRole('button', { name: '重试', exact: true }).click()
  await expect(page.getByRole('status').filter({ hasText: '21–40' })).toBeVisible()
  await expect(page.getByRole('link', { name: secondPage[0], exact: true }).filter({ visible: true })).toBeVisible()
  await expect(page.getByRole('button', { name: '下一页', exact: true })).toBeEnabled()
})
// Row actions live in a per-record menu whose trigger names the record.
async function rowAction(page, name, action) {
  await page.getByRole('button', { name: `“${name}”的更多操作`, exact: true }).filter({ visible: true }).click()
  await page.getByRole('menuitem', { name: action, exact: true }).filter({ visible: true }).click()
}
async function login(page, username = 'alice') {
  await signIn(page, username, '/starter/customers?tenant=alpha')
  await page.goto('/#/starter/customers?tenant=alpha')
  await expect(page.getByRole('heading', { name: '客户管理', exact: true })).toBeVisible()
}
test('E+ fault-injected-live cold retry restores the authorized work order link', async ({ page }) => {
  await login(page, 'local.bob')
  const { path } = await createWorkspaceRows(page, 'workorders', Array.from({ length: 21 }, (_, i) => ({
    title: 'Retry ' + String(i).padStart(2, '0'), status: 'open', priority: 1, urgent: false
  })))
  const link = '/#/starter/workorders?tenant=alpha&q=Retry&sort=title&direction=asc&offset=20'
  await page.goto(link)
  const last = page.getByRole('link', { name: 'Retry 20', exact: true })
  await expect(last).toBeVisible()
  const reads = []
  page.on('request', request => {
    const url = new URL(request.url())
    if (url.pathname.endsWith('/workorders')) reads.push([url.pathname, url.searchParams.get('offset')])
  })
  for (const endpoint of ['me', 'capabilities']) {
    // Keep interception active while the router imports the page modules.
    // Removing the last route on the 503 can stall a concurrent Vite request.
    let injected = false
    await page.route('**/starter/' + endpoint, route => {
      if (injected) return route.continue()
      injected = true
      return route.fulfill({ status: 503, json: { code: 503 } })
    })
    // Enter from a fresh document so the tenant has not yet been resolved.
    if (endpoint === 'me') await page.reload()
    else {
      await page.goto('about:blank')
      await page.goto(link.replace('tenant=alpha', 'tenant=absent'))
    }
    const retry = page.getByRole('button', { name: '重试', exact: true })
    await expect(retry).toBeVisible()
    expect(injected).toBe(true)
    expect(reads).toEqual([])
    await retry.click()
    await expect(last).toBeVisible()
    await expect(page).toHaveURL(link)
    expect(reads.splice(0)).toEqual([[path, '20']])
    if (endpoint === 'capabilities') await expect(page.getByRole('status').filter({ hasText: 'absent' })).toBeVisible()
  }
})

test('E+ fault-injected-live unrelated module changes keep the customer draft', async ({ page }) => {
  await login(page)
  const tab = page.getByRole('navigation', { name: '已打开页面' }).getByRole('link', { name: '客户管理', exact: true })
  if (openPageTabs) await expect(tab).toBeVisible()
  await page.getByRole('button', { name: '新建客户' }).click()
  const draft = page.getByRole('dialog').getByRole('textbox', { name: '客户名称', exact: true })
  await draft.fill('Keep this customer')
  let removed = 'tunnel'
  await page.route('**/starter/capabilities', async route => {
    const response = await route.fetch()
    const json = await response.json()
    const modules = json.data.enabledModules
    if (removed === 'tunnel' && !modules.includes(removed)) modules.push(removed)
    else json.data.enabledModules = modules.filter(name => name !== removed)
    await route.fulfill({ response, json })
  })
  const refresh = async () => {
    const loaded = page.waitForResponse('**/starter/capabilities')
    await page.evaluate(() => window.dispatchEvent(new Event('focus')))
    await loaded
  }
  await refresh()
  await expect(draft).toBeEnabled()
  await expect(draft).toHaveValue('Keep this customer')
  removed = 'customers'
  await refresh()
  await expect(draft).toHaveCount(0)
  await expect(page.locator('.starter-shell-state')).toBeVisible()
  if (openPageTabs) await expect(tab).toHaveCount(0)
})

test('PX04 read-only customer deep link refresh and new tab use real GET', async ({ page, context }) => {
  await login(page, 'reader')
  const link = page.getByRole('link', { name: 'Imported customer', exact: true })
  const href = await link.getAttribute('href')
  await link.click()
  await expect(page.getByRole('heading', { name: 'Imported customer', exact: true })).toBeVisible()
  await expect(page.getByRole('complementary').getByText('+1 legacy', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: '编辑', exact: true })).toHaveCount(0)
  await page.reload()
  await expect(page.getByRole('complementary', { name: 'Imported customer', exact: true }).getByText('+1 legacy', { exact: true })).toBeVisible()
  const tab = await context.newPage()
  await tab.goto(href)
  await expect(tab.getByRole('complementary', { name: 'Imported customer', exact: true }).getByText('+1 legacy', { exact: true })).toBeVisible()
  await tab.close()
  // Wide viewports show the detail next to the list; closing returns to the list URL.
  await page.getByRole('button', { name: '关闭详情', exact: true }).click()
  await expect(page).toHaveURL(/#\/starter\/customers\?/)
  await expect(page.getByRole('link', { name: 'Imported customer', exact: true })).toBeFocused()
})
test('PX05 real 65-row authorized query restores sorting and page after detail', async ({ page }) => {
  await login(page)
  const token = await page.evaluate(() => localStorage.getItem('token'))
  const longContact = 'C'.repeat(64)
  for (let i = 0; i < 65; i++) {
    const response = await page.request.post('/api/starter/tenants/alpha/customers', { headers: { 'x-token': token }, data: { name: `Product ${String(i).padStart(2, '0')}`, phone: i === 20 ? longContact : '' } })
    expect(response.status()).toBe(200)
  }
  await expect(page.getByRole('search', { name: '查找客户' })).toBeVisible()
  await page.getByRole('searchbox', { name: '查找客户' }).fill('Product')
  await page.getByRole('searchbox', { name: '查找客户' }).press('Enter')
  await expect(page).toHaveURL(/q=Product/)
  await page.getByRole('button', { name: '表格', exact: true }).click()
  await page.getByRole('columnheader', { name: /客户名称/ }).getByRole('button').click()
  await expect(page).toHaveURL(/sort=name&direction=asc/)
  await expect(page.getByRole('columnheader', { name: /客户名称/ })).toHaveAttribute('aria-sort', 'ascending')
  await expect(page.getByRole('link', { name: 'Product 00', exact: true })).toBeVisible()
  await page.getByRole('button', { name: '下一页' }).click()
  await expect(page).toHaveURL(/offset=20/)
  const link = page.getByRole('link', { name: /^Product / }).first()
  await expect(link).toHaveText('Product 20')
  const name = await link.textContent()
  await link.click()
  await expect(page.getByRole('heading', { name, exact: true })).toBeVisible()
  const table = page.getByRole('region', { name: /客户列表/ })
  await expect(table.getByRole('cell', { name: longContact })).toBeVisible()
  expect(await table.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.getByRole('button', { name: '关闭详情', exact: true }).click()
  await expect(page).toHaveURL(/offset=20/)
  if (openPageTabs) await expect(page.getByRole('navigation', { name: '已打开页面' }).getByRole('link', { name: '客户管理', exact: true })).toHaveCount(1)
  await expect(page.getByRole('link', { name, exact: true })).toBeVisible()
  await page.setViewportSize({ width: 320, height: 900 })
  const card = page.locator('.starter-data-card-main').filter({ hasText: longContact })
  await expect(card.getByText(longContact, { exact: true })).toBeVisible()
  expect(await card.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.getByRole('searchbox', { name: '查找客户' }).fill('no-match')
  await page.getByRole('searchbox', { name: '查找客户' }).press('Enter')
  await expect(page).toHaveURL(/q=no-match/)
  await expect(page).not.toHaveURL(/offset=/)
  await expect(page.getByText('没有匹配的记录，请调整查询。')).toBeVisible()
  const reset = page.getByRole('button', { name: '重置', exact: true })
  await expect(reset).toHaveCount(1)
  await reset.click()
  await expect(page.getByRole('searchbox', { name: '查找客户' })).toHaveValue('')
  await expect(page.getByRole('status').filter({ hasText: '第 1–20 条' })).toBeVisible()
})
test('PX08 required customer field reports an error and retains contact input', async ({ page }) => {
  await login(page)
  await page.getByRole('button', { name: '新建客户' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: '联系方式' }).fill('kept-contact')
  await dialog.getByRole('button', { name: '保存', exact: true }).click()
  await expect(dialog.getByRole('textbox', { name: '客户名称', exact: true })).toBeFocused()
  // The error summary and the inline message both name the rule.
  await expect(dialog.getByRole('alert')).toContainText('请输入客户名称，最多 200 个字符，不能包含换行或制表符。')
  await expect(dialog.getByText('请输入客户名称，最多 200 个字符，不能包含换行或制表符。')).toHaveCount(2)
  await expect(dialog.getByRole('textbox', { name: '联系方式' })).toHaveValue('kept-contact')
})

for (const failure of ['lost response', 'gateway 502', 'internal 500']) test(`PX09 fault-injected-live committed create with ${failure} locks the draft against replay`, async ({ page }) => {
  await login(page)
  let posts = 0
  await page.route('**/starter/tenants/alpha/customers', async route => {
    if (route.request().method() !== 'POST') return route.continue()
    posts++
    const response = await route.fetch()
    expect(response.status()).toBe(200) // Real service, transaction and audit committed.
    if (failure === 'lost response') await route.abort('failed') // Only the response is lost.
    else if (failure === 'gateway 502') await route.fulfill({ status: 502, contentType: 'text/plain', body: 'Bad Gateway' })
    else await route.fulfill({ status: 500, json: { code: 500, data: null, msg: 'internal server error', error: { key: 'internal' } } })
  })
  await page.getByRole('button', { name: '新建客户' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: '客户名称', exact: true }).fill('Committed response lost')
  await dialog.getByRole('textbox', { name: '联系方式' }).fill('preserved-contact')
  await dialog.getByRole('button', { name: '保存', exact: true }).click()
  await expect(dialog.getByText(/当前草稿已锁定/)).toBeVisible()
  await expect(dialog.getByRole('textbox', { name: '联系方式' })).toHaveValue('preserved-contact')
  await dialog.getByRole('button', { name: '刷新权限', exact: true }).click()
  await expect(dialog.getByRole('button', { name: '保存', exact: true })).toBeDisabled()
  const bounds = await dialog.getByRole('button', { name: '保存', exact: true }).boundingBox()
  await page.mouse.click(bounds.x + bounds.width / 2, bounds.y + bounds.height / 2)
  await dialog.locator('form').evaluate(form => form.requestSubmit())
  expect(posts).toBe(1)
  const token = await page.evaluate(() => localStorage.getItem('token'))
  const records = await page.request.get('/api/starter/tenants/alpha/customers?q=Committed%20response%20lost', { headers: { 'x-token': token } })
  expect(records.status()).toBe(200)
  expect((await records.json()).data).toHaveLength(1)
})

test('PX09 real version conflict requires reading and explicitly adopting a version before saving', async ({ page }) => {
  await login(page)
  const token = await page.evaluate(() => localStorage.getItem('token'))
  const headers = { 'x-token': token }
  const response = await page.request.post('/api/starter/tenants/alpha/customers', { headers, data: { name: 'Compare original', phone: 'original' } })
  const original = (await response.json()).data
  await page.getByRole('button', { name: '刷新数据', exact: true }).click()
  await rowAction(page, 'Compare original', '编辑')
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: '联系方式' }).fill('my preserved draft')
  expect((await page.request.patch(`/api/starter/tenants/alpha/customers/${original.id}`, { headers, data: { name: 'Concurrent name', phone: 'server contact', version: original.version } })).status()).toBe(200)
  await dialog.getByRole('button', { name: '保存', exact: true }).click()
  await expect(dialog.getByRole('textbox', { name: '联系方式' })).toHaveValue('my preserved draft')
  await expect(dialog.getByRole('button', { name: '保存', exact: true })).toBeDisabled()
  await dialog.getByRole('button', { name: '读取当前记录用于对照' }).click()
  await expect(dialog.getByRole('definition').filter({ hasText: /^server contact\s*已变化$/ })).toBeVisible()
  await expect(dialog.getByRole('definition').filter({ hasText: /^Concurrent name\s*已变化$/ })).toBeVisible()
  await dialog.getByRole('button', { name: '保留我的输入，基于最新版本继续编辑' }).click()
  await expect(dialog.getByRole('textbox', { name: '联系方式' })).toHaveValue('my preserved draft')
  await dialog.getByRole('button', { name: '保存', exact: true }).click()
  await expect(dialog).not.toBeVisible()
  const saved = await page.request.get(`/api/starter/tenants/alpha/customers/${original.id}`, { headers })
  const record = (await saved.json()).data
  expect(record.version).toBe(original.version + 2)
  expect(record.phone).toBe('my preserved draft')
})

test('PX11 language switches only from the global entry and the editor follows it without writes', async ({ page }) => {
  await login(page)
  let writes = 0
  page.on('request', request => { if (request.url().includes('/customers') && ['POST', 'PATCH', 'DELETE'].includes(request.method())) writes++ })
  await page.getByRole('button', { name: '新建客户' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: '客户名称', exact: true }).fill('Language draft')
  // Decision: no language control inside edit containers (011 SH08 mapping updated).
  await expect(dialog.getByRole('combobox', { name: '语言', exact: true })).toHaveCount(0)
  await dialog.getByRole('button', { name: '取消', exact: true }).click()
  await page.getByRole('dialog').filter({ hasText: '离开' }).getByRole('button', { name: '离开', exact: true }).click()
  await chooseLanguage(page, 'en-US')
  await expect(page.locator('html')).toHaveAttribute('lang', 'en-US')
  await page.getByRole('button', { name: 'New customer', exact: true }).click()
  await expect(dialog.getByRole('textbox', { name: 'Customer name', exact: true })).toHaveValue('')
  await expect(dialog.getByRole('textbox', { name: 'Contact details (optional)', exact: true })).toBeVisible()
  await expect(dialog.getByRole('button', { name: 'Save', exact: true })).toBeVisible()
  expect(writes).toBe(0)
})

test('PX03 PX14 desktop actions and compact identifiers leave room for mobile customer tasks', async ({ page }) => {
  await login(page)
  const row = page.getByRole('row').filter({ has: page.getByRole('link', { name: 'Imported customer', exact: true }) })
  const geometry = await row.evaluate(element => {
    const buttons = [...element.querySelectorAll('button')].map(button => { const rect = button.getBoundingClientRect(); return { label: button.getAttribute('aria-label'), width: rect.width, height: rect.height } })
    return { height: element.getBoundingClientRect().height, buttons }
  })
  expect(geometry.height).toBeLessThanOrEqual(80)
  // One named overflow menu per row; no identifier column.
  expect(geometry.buttons).toHaveLength(1)
  expect(geometry.buttons[0].label).toBe('“Imported customer”的更多操作')
  for (const button of geometry.buttons) { expect(button.width).toBeGreaterThanOrEqual(44); expect(button.height).toBeGreaterThanOrEqual(44) }
  await expect(page.getByRole('columnheader', { name: '完整标识' })).toHaveCount(0)
  for (const width of [390, 320]) {
    await page.setViewportSize({ width, height: 900 })
    await chooseLanguage(page, 'en-US')
    // Header tools stay visible on narrow screens; no extra disclosure.
    await expect(page.getByRole('button', { name: 'Refresh permissions', exact: true })).toBeVisible()
    await expect(page.getByRole('searchbox', { name: 'Search Customers' })).toBeVisible()
    const headerHeight = await page.locator('.application-header').evaluate(element => element.getBoundingClientRect().height)
    expect(headerHeight).toBeLessThan(220)
    const card = page.locator('.starter-data-cards > li').filter({ has: page.getByRole('link', { name: 'Imported customer', exact: true }) })
    await expect(card).toBeVisible()
    await expect(card.getByText('+1 legacy', { exact: true })).toBeVisible()
    // Cards have no column headers, so sorting is a visible select plus a direction toggle.
    await page.getByRole('combobox', { name: 'Sort by', exact: true }).selectOption('name')
    await expect(page).toHaveURL(/sort=name/)
    if (!/direction=desc/.test(page.url())) await page.getByRole('button', { name: /^Sort direction/ }).click()
    await expect(page).toHaveURL(/sort=name.*direction=desc/)
    await card.getByRole('link', { name: 'Imported customer', exact: true }).click()
    // One page h1 (the module); the record name heads the detail section.
    await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1)
    await expect(page.getByRole('heading', { level: 2, name: 'Imported customer', exact: true })).toBeVisible()
    await page.getByRole('link', { name: 'Back to Customers' }).press('Enter')
    await expect(page).toHaveURL(/sort=name.*direction=desc/)
    const record = card.getByRole('link', { name: 'Imported customer', exact: true })
    await expect(record).toBeFocused()
    await expect(record).toBeInViewport()
    await expect(card.getByRole('button')).toBeEnabled()
    await page.keyboard.press('Tab')
    await expect(card.getByRole('button')).toBeFocused()
  }
})

async function createWorkspaceRows(page, module, records) {
  const headers = { 'x-token': await page.evaluate(() => localStorage.getItem('token')) }
  const path = '/api/starter/tenants/alpha/' + module
  const rows = []
  for (const data of records) {
    const result = await page.request.post(path, { headers, data })
    expect(result.status()).toBe(200)
    rows.push((await result.json()).data)
  }
  return { rows, headers, path }
}

test('E+ projects keep the current record through split, table drawer and keyboard return', async ({ page }) => {
  await login(page)
  const { rows } = await createWorkspaceRows(page, 'projects', [{ title: 'Site project A' }, { title: 'Site project B' }])
  const query = '?tenant=alpha&q=Site%20project&sort=title&direction=asc'
  await page.goto('/#/starter/projects' + query)
  const second = page.getByRole('link', { name: rows[1].title, exact: true }).filter({ visible: true })
  await expect(page.getByRole('complementary', { name: rows[0].title, exact: true })).toBeVisible()
  await second.press('Enter')
  const heading = page.getByRole('heading', { name: rows[1].title, exact: true })
  await expect(heading).toBeFocused()
  await page.getByRole('button', { name: '表格', exact: true }).click()
  await expect(page.getByRole('columnheader', { name: /项目名称/ })).toHaveAttribute('aria-sort', 'ascending')
  await expect(page.getByRole('checkbox')).toHaveCount(0)
  await second.press('Enter')
  await expect(page.getByRole('dialog').getByRole('heading', { name: rows[1].title })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(second).toBeFocused()
  await page.getByRole('button', { name: '双栏', exact: true }).click()
  await expect(page.getByRole('complementary', { name: rows[1].title, exact: true })).toBeVisible()
  await expect(page.getByRole('searchbox')).toHaveValue('Site project')
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined }))
  await rowAction(page, rows[1].title, '复制 ID')
  await expect(page.getByRole('alert').filter({ hasText: '无法自动复制' })).toContainText(rows[1].id)
  const search = page.getByRole('searchbox')
  await search.fill('no matching E+ project')
  await search.press('Enter')
  await expect(second).toHaveCount(0)
  await page.locator('[role=search]').getByRole('button', { name: '重置', exact: true }).click()
  await expect(search).toBeFocused()
  await expect(search).toHaveValue('')
})

for (const moveFocus of [false, true]) test(`E+ returning before a project list arrives respects focus on ${moveFocus ? 'new search' : 'original row'}`, async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 780 })
  await login(page)
  const { rows, path } = await createWorkspaceRows(page, 'projects', [{ title: 'Wait A' }, { title: 'Wait B' }])
  const release = Promise.withResolvers()
  await page.route(url => url.pathname === path, async route => {
    const response = await route.fetch()
    await release.promise
    await route.fulfill({ response })
  })
  const search = page.getByRole('searchbox')
  try {
    await page.goto('/#/starter/projects/' + rows[1].id + '?tenant=alpha&q=Wait&sort=title&direction=asc')
    await expect(page.getByRole('heading', { name: rows[1].title, exact: true })).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(search).toBeVisible()
    if (moveFocus) await search.focus()
  } finally { release.resolve() }
  const second = page.getByRole('link', { name: rows[1].title, exact: true }).filter({ visible: true })
  await expect(second).toBeVisible()
  await expect(moveFocus ? search : second).toBeFocused()
})

test('E+ an older project list arriving after the detail rechecks membership and order once', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 780 })
  await login(page)
  const { rows, path, headers } = await createWorkspaceRows(page, 'projects', [{ title: 'Race A' }, { title: 'Race B' }])
  const target = path + '/' + rows[1].id
  const edited = Promise.withResolvers(), release = Promise.withResolvers()
  const title = 'Race B updated'
  let lists = 0
  await page.route(url => url.pathname === path, async route => {
    if (++lists !== 1) return route.continue()
    const response = await route.fetch()
    const result = await page.request.patch(target, { headers, data: { title, version: rows[1].version } })
    edited.resolve(result.status())
    await release.promise
    await route.fulfill({ response })
  })
  await page.route(url => url.pathname === target, async route => {
    await edited.promise
    await route.continue()
  })
  try {
    await page.goto('/#/starter/projects/' + rows[1].id + '?tenant=alpha&q=Race&sort=title&direction=asc')
    await expect(page.getByRole('heading', { name: title, exact: true })).toBeFocused()
    expect(await edited.promise).toBe(200)
  } finally { release.resolve() }
  await expect.poll(() => lists).toBe(2)
  await page.keyboard.press('Escape')
  const updated = page.getByRole('link', { name: title, exact: true }).filter({ visible: true })
  await expect(updated).toBeFocused()
  await expect(page.getByRole('link', { name: rows[1].title, exact: true })).toHaveCount(0)
  expect(lists).toBe(2)
})

test('E+ long brand leaves navigation usable and a reopened role starts at the top', async ({ page }) => {
  await signIn(page, 'alice', '/starter/access?tenant=alpha')
  await page.setViewportSize({ width: 1280, height: 720 })
  await page.locator('.application-brand .application-name').evaluate(element => {
    element.textContent = '远泽电子产业园协同办公及业务管理平台'.repeat(4)
    document.documentElement.style.fontSize = '28px'
  })
  await expect(page.locator('aside.application-sidebar')).toBeInViewport()
  await page.evaluate(() => { document.documentElement.style.fontSize = '' })
  await page.setViewportSize({ width: 320, height: 680 })
  const add = page.getByRole('button', { name: '新建角色', exact: true })
  await add.click()
  const drawer = page.getByRole('dialog', { name: '新建角色' })
  const heading = drawer.getByRole('heading', { name: '新建角色' })
  await expect(heading).toBeFocused()
  await page.keyboard.press('Shift+Tab')
  const preview = drawer.getByRole('button', { name: '预览影响' })
  await expect(preview).toBeFocused()
  await expect(preview).toBeInViewport({ ratio: 0.95 })
  await page.keyboard.press('Escape')
  await expect(drawer).toBeHidden()
  await add.click()
  await expect(heading).toBeFocused()
  await expect(drawer.getByRole('textbox', { name: '角色名称' })).toBeInViewport()
})

test('E+ adds a newly created local account without requiring an unrelated search', async ({ page }) => {
  const headers = await signIn(page, 'alice', '/starter/members?tenant=alpha')
  await page.getByRole('button', { name: '添加成员', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: '添加成员', exact: true })
  const search = dialog.getByLabel('显示名或邮箱', { exact: true })
  await dialog.getByRole('button', { name: '新建本地账号并选择' }).click()
  const local = page.getByRole('dialog', { name: '新建本地账号', exact: true })
  const name = 'inline.' + Date.now().toString(36)
  await local.getByLabel('本地用户名', { exact: true }).fill(name)
  await local.getByLabel('显示名', { exact: true }).fill(name)
  await local.getByLabel('创建原因', { exact: true }).fill('inline creation')
  await local.getByRole('button', { name: '创建裸账号' }).click()
  await local.getByRole('button', { name: '我已安全保存，关闭' }).click()
  await expect(dialog).toContainText(name)
  await expect(search).toHaveValue('')
  await dialog.getByLabel('加入原因', { exact: true }).fill('explicit admission')
  await dialog.getByRole('button', { name: '添加成员', exact: true }).click()
  await expect(dialog).toBeHidden()
  const members = await json(page.request, tenantBase + '/members', headers)
  expect(members.filter(row => row.displayName === name)).toMatchObject([{ enabled: true, roleIds: [] }])
})

test('E+ fault-injected-live role edits invalidate a pending preview before confirmation', async ({ page }) => {
  const headers = await signIn(page, 'alice', '/starter/access?tenant=alpha')
  await page.getByRole('button', { name: '新建角色', exact: true }).click()
  await page.getByLabel('角色名称', { exact: true }).fill('Preview snapshot')
  const read = page.getByRole('combobox', { name: '项目 · 读取', exact: true })
  await read.selectOption('own')
  await page.getByLabel('变更原因', { exact: true }).fill('review this action')
  let release
  const gate = new Promise(resolve => { release = resolve })
  await page.route('**/alpha/role-preview', async route => {
    const response = await route.fetch()
    await gate
    await route.fulfill({ response })
  }, { times: 1 })
  const preview = page.getByRole('button', { name: '预览影响', exact: true })
  const pending = page.waitForRequest('**/alpha/role-preview')
  await preview.click()
  try {
    expect((await pending).postDataJSON().permissions).toEqual({ 'projects.read': 'own' })
    await page.getByRole('combobox', { name: '项目 · 新建', exact: true }).selectOption('own')
  } finally { release() }
  await expect(page.getByRole('alert')).toContainText('请重新预览')
  const dialog = page.getByRole('dialog', { name: '角色变更影响预览', exact: true })
  await expect(dialog).toBeHidden()
  await preview.click()
  const change = dialog.getByRole('listitem').filter({ hasText: '项目 · 新建' })
  await expect(change).toContainText('无权限 → 仅自己的')
  await expect(change.locator('code')).toHaveText('projects.create')
  await dialog.getByRole('button', { name: '确认保存' }).click()
  await expect(dialog).toBeHidden()
  const roles = await json(page.request, tenantBase + '/roles', headers)
  expect(roles.find(role => role.name === 'Preview snapshot').permissions).toEqual({ 'projects.read': 'own', 'projects.create': 'own' })
})

test('E+ narrow audit filters retain local instants across resize and reset', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 720 })
  await signIn(page, 'alice', '/starter/audit?tenant=alpha')
  const from = page.getByLabel('开始时间', { exact: true })
  const to = page.getByLabel('结束时间', { exact: true })
  const advanced = page.getByRole('button', { name: /更多筛选/ })
  await expect(from).toBeHidden()
  await expect(advanced).toHaveAttribute('aria-expanded', 'false')
  await advanced.press('Enter')
  await expect(advanced).toHaveAttribute('aria-expanded', 'true')
  const start = '2026-01-10T09:30', end = '2026-06-11T17:45'
  await from.fill(start)
  await page.setViewportSize({ width: 1280, height: 900 })
  await expect(from).toHaveValue(start)
  await page.setViewportSize({ width: 320, height: 720 })
  await to.fill(end)
  await page.setViewportSize({ width: 1280, height: 900 })
  await expect(from).toHaveCount(0)
  await page.setViewportSize({ width: 320, height: 720 })
  await expect(from).toHaveValue(start)
  await expect(to).toHaveValue(end)
  const echoes = page.locator('.identity-instant time')
  await expect(echoes).toHaveText(['2026-01-10 09:30', '2026-06-11 17:45'])
  // At normal text size the native editor fits. Enlarging the text makes
  // the fallback necessary even though the viewport itself has not changed.
  await page.evaluate(() => { document.documentElement.style.fontSize = '28px' })
  await expect(echoes.first()).toBeVisible()
  await expect(echoes.last()).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.evaluate(() => { document.documentElement.style.fontSize = '' })
  await advanced.press('Enter')
  await expect(from).toBeHidden()
  await expect(advanced).toContainText('2')
  await expect(page.getByText(/筛选条件已更改/)).toContainText('2026-01-10 09:30')
  const waitForAudit = () => page.waitForResponse(r => new URL(r.url()).pathname === tenantBase + '/audit')
  const response = waitForAudit()
  await page.getByRole('button', { name: '查询', exact: true }).click()
  const result = await response
  expect(result.status()).toBe(200)
  const params = new URL(result.url()).searchParams
  const times = await page.evaluate(values => values.map(value => new Date(value).toISOString()), [start, end])
  expect([params.get('from'), params.get('to')]).toEqual(times)
  const summary = page.getByRole('status').filter({ hasText: '已生效' })
  await expect(summary).toContainText('开始时间 2026-01-10 09:30')
  await expect(summary).toContainText('结束时间 2026-06-11 17:45')
  await expect(page.getByText(/筛选条件已更改/)).toHaveCount(0)
  const reset = waitForAudit()
  await page.getByRole('button', { name: '重置', exact: true }).click()
  const cleared = new URL((await reset).url()).searchParams
  expect(cleared.has('from') || cleared.has('to')).toBe(false)
  await expect(summary).toHaveCount(0)
  await expect(advanced).toHaveAccessibleName('更多筛选')
  await advanced.press('Enter')
  await expect(from).toHaveValue('')
  await expect(to).toHaveValue('')
  await expect(echoes).toHaveCount(0)
  // Partial native fields have badInput=true even though their DOM value is ''.
  for (const field of [from, to]) {
    await field.press('Home')
    await page.keyboard.type('08')
    expect(await field.evaluate(input => input.validity.badInput)).toBe(true)
    const clearing = waitForAudit()
    await page.getByRole('button', { name: '重置', exact: true }).click()
    expect((await clearing).status()).toBe(200)
    expect(await field.evaluate(input => input.validity.valid)).toBe(true)
  }
  await advanced.click()
  await expect(from).toBeHidden()
  const next = waitForAudit()
  await page.getByRole('button', { name: '查询', exact: true }).click()
  expect((await next).status()).toBe(200)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
})

test('E+ fault-injected-live audit preserves the previous summary when a changed search fails', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await signIn(page, 'alice', '/starter/audit?tenant=alpha')
  const advanced = page.getByRole('button', { name: /更多筛选/ })
  await advanced.click()
  const object = page.getByLabel('对象 ID', { exact: true })
  await object.fill('first-record')
  const search = page.getByRole('button', { name: '查询', exact: true })
  await search.click()
  const summary = page.getByRole('status').filter({ hasText: '已生效' })
  await expect(summary).toContainText('对象 ID first-record')
  await object.fill('second-record')
  await advanced.click()
  const firstId = '12345678-1234-1234-1234-dededeabcdef'
  const nextId = '98765432-1234-1234-1234-dededeabcdef'
  await page.route('**/starter/tenants/alpha/audit?*', route => {
    if (!['second-record', nextId].includes(new URL(route.request().url()).searchParams.get('resourceId'))) return route.continue()
    return route.fulfill({ status: 503, json: { code: 503, msg: 'unavailable' } })
  })
  await search.click()
  const unavailable = page.getByRole('alert').filter({ hasText: '数据可能已过期' })
  await expect(unavailable).toBeVisible()
  await page.getByRole('button', { name: '刷新权限', exact: true }).click()
  await expect(unavailable).toHaveCount(0)
  await expect(page.getByRole('alert').filter({ hasText: '请稍后重试读取' })).toBeVisible()
  await expect(summary).toContainText('对象 ID first-record')
  await expect(page.getByText(/筛选条件已更改/)).toContainText('对象 ID second-record')
  await page.getByRole('button', { name: '重置', exact: true }).click()
  await expect(summary).toHaveCount(0)
  await expect(page.getByRole('alert')).toHaveCount(0)
  await expect(page.getByText(/筛选条件已更改/)).toHaveCount(0)
  await advanced.click()
  await object.fill(firstId)
  await search.click()
  await expect(summary).toContainText('…abcdef')
  await object.fill(nextId)
  await advanced.click()
  await search.click()
  await expect(unavailable).toBeVisible()
  await expect(summary).toContainText('1234…abcdef')
  await expect(page.getByText(/筛选条件已更改/)).toContainText('9876…abcdef')
  await expect(advanced.locator('xpath=ancestor::*[@inert]')).toHaveCount(1)
  await page.getByRole('button', { name: '刷新权限', exact: true }).click()
  await expect(unavailable).toHaveCount(0)
  await page.locator('.audit-applied-id summary').press('Enter')
  await expect(page.locator('.audit-applied-id code')).toBeVisible()
  await expect(page.locator('.audit-applied-id code')).toHaveText(firstId)
  await advanced.click()
  await expect(object).toHaveValue(nextId)
})

test('E+ narrow account page keeps the complete ID and copy action in reach', async ({ page, context }) => {
  await page.setViewportSize({ width: 320, height: 720 })
  const headers = await signIn(page, 'alice', '/starter/account?tenant=alpha')
  const { account, tenantRoles } = await json(page.request, '/api/starter/me', headers)
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  const space = tenantRoles.find(item => item.tenantId === 'alpha')
  const role = space.roleNames[0]
  expect(role).toMatch(/^Fixture role [a-f0-9-]{36}$/)
  const main = page.getByRole('main')
  const currentSpace = main.locator('.account-row').filter({ has: page.locator('.account-current') })
  await expect(currentSpace.getByText(space.displayName || space.tenantId, { exact: true })).toBeVisible()
  await expect(currentSpace.getByText('角色：Fixture role', { exact: true })).toBeVisible()
  expect(await main.innerText()).not.toMatch(/gva:|[a-f0-9]{8}-[a-f0-9]{4}/i)
  const current = currentSpace.getByRole('button', { name: '角色详情', exact: true })
  await current.press('Enter')
  const roleCopy = page.getByRole('button', { name: '复制角色名 ' + role, exact: true })
  await expect(roleCopy).toBeVisible()
  await roleCopy.press('Enter')
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(role)
  await current.press('Enter')
  await expect(roleCopy).toBeHidden()
  const identifier = page.locator('.account-id')
  const reveal = identifier.locator('summary')
  await expect(identifier.locator('code')).toBeHidden()
  await page.getByRole('button', { name: '资料说明' }).focus()
  await page.keyboard.press('Tab')
  await expect(reveal).toBeFocused()
  await reveal.press('Enter')
  await expect(identifier.locator('code')).toBeVisible()
  await expect(identifier.locator('code')).toHaveText(account.id)
  await reveal.press('Enter')
  await expect(identifier.locator('code')).toBeHidden()
  await page.keyboard.press('Tab')
  await expect(identifier.getByRole('button')).toHaveAccessibleName('复制 ID')
  await expect(identifier.getByRole('button')).toBeFocused()
  await expect(identifier.getByRole('button')).toBeInViewport()
  await page.keyboard.press('Enter')
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(account.id)
  expect(await page.locator('.starter-viewport, .account-group, .account-row, .entity-id').evaluateAll(
    nodes => nodes.every(n => n.scrollWidth <= n.clientWidth + 1)
  )).toBe(true)
})

test('E+ role choices and same-name accounts preserve the exact identities through admission', async ({ page, context }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  const headers = await signIn(page, 'alice', '/starter/members?tenant=alpha')
  const name = '同名测试' + Date.now().toString(36)
  const accounts = []
  for (const suffix of ['a', 'b']) {
    accounts.push(await json(page.request, tenantBase + '/accounts', headers, 'post', {
      username: 'pick.' + suffix + Date.now().toString(36), displayName: name, reason: 'same-name candidates'
    }))
  }
  const role = await createRole(page.request, headers, 'gva:' + accounts[0].id)
  const label = '自定义角色 …' + role.id.slice(-6)
  await page.reload()
  await page.getByRole('button', { name: '添加成员', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: '添加成员', exact: true })
  await dialog.getByLabel('显示名或邮箱', { exact: true }).fill(name)
  await dialog.getByRole('button', { name: '搜索账号', exact: true }).click()
  const candidates = dialog.getByRole('radio')
  await expect(candidates).toHaveCount(2)
  const target = accounts[1]
  const code = '账号 …' + target.id.slice(-6)
  const row = dialog.getByRole('listitem').filter({ has: page.getByRole('radio', { name: new RegExp(code) }) })
  await expect(row).toContainText(name)
  const other = dialog.getByRole('listitem').filter({ has: page.getByRole('radio', { name: new RegExp(accounts[0].id.slice(-6)) }) })
  const reference = other.locator('summary')
  await reference.press('Enter')
  await expect(other.locator('code')).toHaveText(accounts[0].id)
  await reference.press('Enter')
  await expect(dialog.getByRole('radio', { checked: true })).toHaveCount(0)
  await row.getByRole('radio').check()
  await expect(dialog.locator('.selection summary')).toHaveText(code)
  const checkbox = dialog.getByRole('checkbox', { name: label, exact: true })
  const choice = dialog.locator('.identity-role-choice').filter({ has: page.getByRole('checkbox', { name: label, exact: true }) })
  await expect(checkbox).toBeVisible()
  expect(await dialog.innerText()).not.toMatch(/gva:|[a-f0-9]{8}-[a-f0-9]{4}/i)
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  const inspect = choice.getByRole('button', { name: '查看原名', exact: true })
  await expect(inspect).toHaveAccessibleDescription(label)
  await inspect.press('Enter')
  await choice.getByRole('button', { name: /^复制角色名/ }).click()
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(role.name)
  await expect(checkbox).not.toBeChecked()
  await inspect.press('Enter')
  await checkbox.check()
  await dialog.getByLabel('加入原因', { exact: true }).fill('explicitly selected the second identity')
  await dialog.getByRole('button', { name: '添加成员', exact: true }).click()
  await expect(dialog).toBeHidden()
  const members = await json(page.request, tenantBase + '/members', headers)
  expect(members.filter(m => m.displayName === name)).toMatchObject([{ accountId: target.id, roleIds: [role.id] }])
  await expect(page.getByRole('main').getByText('1 个自定义角色', { exact: true }).first()).toBeVisible()
  await page.goto('/#/starter/access?tenant=alpha')
  const edit = page.getByRole('row').filter({ hasText: label }).getByRole('button', { name: '查看 / 编辑' })
  await edit.click()
  const drawer = page.getByRole('dialog', { name: '角色详情', exact: true })
  const original = drawer.getByRole('textbox', { name: '角色名称', exact: true })
  await expect(original).toHaveCount(0)
  await drawer.getByRole('button', { name: '查看或修改原名' }).click()
  await expect(original).toHaveValue(role.name)
  await expect(original).toBeFocused()
  await drawer.getByLabel('变更原因', { exact: true }).fill('role verification')
  await drawer.getByRole('button', { name: '预览影响' }).click()
  const impact = page.getByRole('dialog', { name: '角色变更影响预览' })
  await impact.locator('summary', { hasText: '核对角色原名和 ID' }).press('Enter')
  for (const value of [role.id, role.name]) await expect(impact.getByText(value, { exact: true })).toBeVisible()
  await expect(impact.locator('.account-reference summary')).toHaveText(code)
})

test('E+ assignment previews distinguish a real role name matching a technical alias', async ({ page }) => {
  const headers = await signIn(page, 'alice', '/starter/members?tenant=alpha')
  const account = await freshAccount(page, headers, 'alias')
  const a = await createRole(page.request, headers, 'gva:' + account.id)
  const b = await createRole(page.request, headers, '自定义角色 …' + a.id.slice(-6), { 'customers.read': 'own' })
  await json(page.request, tenantBase + '/members', headers, 'post', {
    accountId: account.id, roleIds: [a.id], reason: 'technical role before'
  })
  await page.reload()
  await page.getByRole('row').filter({ hasText: account.displayName }).getByRole('button', { name: '成员详情' }).click()
  const drawer = page.getByRole('dialog', { name: '成员详情' })
  const previous = drawer.locator(`input[value="${a.id}"]`)
  await expect(previous).toBeChecked()
  const firstName = await previous.locator('..').innerText()
  expect(firstName.trim()).not.toBe(b.name)
  await previous.uncheck()
  await drawer.getByRole('checkbox', { name: b.name, exact: true }).check()
  await drawer.getByLabel('变更原因', { exact: true }).fill('replace one role with the other')
  await drawer.getByRole('button', { name: '预览分配影响' }).click()
  const preview = page.getByRole('dialog', { name: '分配变更影响预览' })
  await expect(preview.getByText('当前角色：' + firstName.trim(), { exact: true })).toBeVisible()
  await expect(preview.getByText('目标角色：' + b.name, { exact: true })).toBeVisible()
  await preview.locator('summary', { hasText: '核对角色原名和 ID' }).press('Enter')
  for (const value of [a.id, a.name, b.id, b.name]) await expect(preview.getByText(value, { exact: true }).and(preview.locator('code'))).toBeVisible()
  await preview.getByRole('button', { name: '确认保存分配' }).click()
  await expect(preview).toBeHidden()
  const members = await json(page.request, tenantBase + '/members', headers)
  expect(members.find(member => member.accountId === account.id).roleIds).toEqual([b.id])
})

test('E+ first owner keeps a late search closed and scrolls to the active candidate', async ({ page }) => {
  const headers = await signIn(page, 'operator', '/starter/platform/tenants?space=platform')
  const stem = 'first.' + Date.now().toString(36)
  for (let n = 0; n < 8; n++) {
    const username = stem + n
    await json(page.request, '/api/starter/platform/accounts', headers, 'post', { username, displayName: username, reason: 'owner choices' })
  }
  await page.getByRole('button', { name: '新建租户', exact: true }).first().click()
  const dialog = page.getByRole('dialog', { name: '新建租户', exact: true })
  const picker = dialog.getByRole('combobox')
  const result = page.waitForResponse(r => new URL(r.url()).searchParams.get('q') === stem)
  await picker.fill(stem)
  await picker.press('Tab')
  expect((await result).status()).toBe(200)
  const items = dialog.locator('[role=option]')
  await expect(items).toHaveCount(8)
  await expect(picker).toHaveAttribute('aria-expanded', 'false')
  for (let n = 0; n < 8; n++) await picker.press('ArrowDown')
  await expect(items.last()).toHaveAttribute('aria-selected', 'true')
  await expect(items.last()).toBeInViewport({ ratio: 0.95 })
  const candidate = await items.last().innerText()
  await picker.press('Enter')
  await expect(dialog.locator('.identity-combobox-chip')).toContainText(candidate.match(/…[a-f0-9]{6}/)[0])
})

test('E+ fault-injected-live platform appointment keeps the confirmed tenant during version lookup', async ({ page }) => {
  const headers = await signIn(page, 'operator', '/starter/platform/accounts?space=platform')
  const base = '/api/starter/platform'
  const { account } = await json(page.request, '/api/starter/me', headers)
  const username = 'appoint.' + Date.now().toString(36)
  const recipient = await json(page.request, base + '/accounts', headers, 'post', {
    username, displayName: username, reason: 'two same-name tenants'
  })
  const displayName = 'harbor-digital-sales-region'
  const create = () => json(page.request, base + '/tenants', headers, 'post', {
    displayName, initialOwnerAccountId: account.id, reason: 'appointment preview'
  })
  const a = await create(), b = await create()
  expect(a.id).not.toBe(b.id)
  expect(a.version).toBe(b.version)
  await page.reload()
  await page.getByRole('row').filter({ hasText: username }).getByRole('button', { name: '账号详情' }).click()
  const drawer = page.getByRole('dialog', { name: '账号详情', exact: true })
  const target = drawer.getByRole('combobox', { name: '租户', exact: true })
  const reason = drawer.getByRole('textbox', { name: '操作原因', exact: true })
  await target.selectOption(a.id)
  await reason.fill('confirmed for the first tenant')
  const options = await target.locator('option').filter({ hasText: displayName }).allTextContents()
  let release, reached
  const pending = new Promise(resolve => { release = resolve })
  const waiting = new Promise(resolve => { reached = resolve })
  // Delay the real read, keeping its exact body and status. Both versions are valid.
  await page.route('**' + base + '/tenants/' + a.id, async route => {
    const response = await route.fetch()
    reached()
    await pending
    await route.fulfill({ response })
  })
  await drawer.getByRole('button', { name: '指派为租户所有者', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: '确认平台指派', exact: true })
  const confirmation = await dialog.innerText()
  const saved = page.waitForResponse(response => response.request().method() === 'POST' && response.url().endsWith('/owners'))
  await dialog.getByRole('button', { name: '确认指派', exact: true }).click()
  await waiting
  const locked = await target.isDisabled() && await reason.isDisabled()
  try {
    if (await target.isEnabled()) await target.selectOption(b.id)
    if (await reason.isEnabled()) await reason.fill('a later edit')
  } finally { release() }
  const response = await saved
  expect(new URL(response.url()).pathname).toBe(base + '/tenants/' + a.id + '/owners')
  expect(response.status()).toBe(200)
  expect(response.request().postDataJSON()).toEqual({ accountId: recipient.id, reason: 'confirmed for the first tenant', tenantVersion: a.version })
  expect(locked).toBe(true)
  expect(new Set(options).size).toBe(2)
  expect(confirmation).toContain(username)
  expect(confirmation).toContain(a.id)
  const joined = await json(page.request, base + '/accounts/' + recipient.id + '/tenants', headers)
  expect(joined).toMatchObject([{ tenantId: a.id, owner: true }])
})

test('E+ fault-injected-live tenant appointment keeps the picker locked through the final read', async ({ page }) => {
  const headers = await signIn(page, 'operator', '/starter/platform/tenants?space=platform')
  const base = '/api/starter/platform'
  const username = 'member.' + Date.now().toString(36)
  const person = await json(page.request, base + '/accounts', headers, 'post', {
    username, displayName: username, reason: 'tenant appointment'
  })
  const { account } = await json(page.request, '/api/starter/me', headers)
  const tenant = await json(page.request, base + '/tenants', headers, 'post', {
    displayName: 'Selection lock', initialOwnerAccountId: account.id, reason: 'tenant appointment'
  })
  await page.reload()
  await page.getByRole('row').filter({ hasText: tenant.displayName }).getByRole('button', { name: '租户详情' }).click()
  const drawer = page.getByRole('dialog', { name: '租户详情', exact: true })
  const query = drawer.getByLabel('显示名或邮箱', { exact: true })
  const reason = drawer.getByLabel('变更原因', { exact: true })
  await reason.fill('reviewed membership')
  await query.fill(username)
  await drawer.getByRole('button', { name: '搜索账号' }).click()
  const candidate = drawer.getByRole('radio', { name: username })
  await candidate.check()
  await drawer.getByRole('button', { name: '加入所选账号（零角色）' }).click()
  const dialog = page.getByRole('dialog', { name: '确认加入租户' })
  await expect(dialog).toContainText(username)
  await expect(dialog).toContainText(tenant.displayName)
  let release, reached
  const pending = new Promise(resolve => { release = resolve })
  const waiting = new Promise(resolve => { reached = resolve })
  // Hold the real read after a committed write. Do not allow a new draft to be silently cleared.
  await page.route('**' + base + '/tenants/' + tenant.id, async route => {
    const response = await route.fetch()
    reached()
    await pending
    await route.fulfill({ response })
  })
  const saved = page.waitForResponse(r => r.request().method() === 'POST' && r.url().endsWith('/members'))
  await dialog.getByRole('button', { name: '确认指派' }).click()
  const response = await saved
  expect(new URL(response.url()).pathname).toBe(base + '/tenants/' + tenant.id + '/members')
  expect(response.status()).toBe(200)
  expect(response.request().postDataJSON()).toEqual({ accountId: person.id, reason: 'reviewed membership', tenantVersion: tenant.version })
  await waiting
  try {
    expect(await Promise.all([reason, query, candidate].map(input => input.isDisabled()))).toEqual([true, true, true])
  } finally { release() }
  await expect(reason).toBeEnabled()
  await expect(reason).toHaveValue('')
  await expect(query).toBeEnabled()
  await expect(candidate).toBeEnabled()
  const joined = await json(page.request, base + '/accounts/' + person.id + '/tenants', headers)
  expect(joined).toMatchObject([{ tenantId: tenant.id, owner: false }])
})

test('E+ audit keeps event context visible and diagnostic identifiers available on demand', async ({ page }) => {
  const headers = await signIn(page, 'alice', '/starter/audit?tenant=alpha')
  const { account } = await json(page.request, '/api/starter/me', headers)
  const role = await createRole(page.request, headers, 'gva:' + account.id)
  await page.reload()
  const row = page.getByRole('row').filter({ hasText: 'disposable browser acceptance' }).first()
  await expect(row).toBeVisible()
  expect(await row.innerText()).not.toContain(role.name)
  await expect(row).toContainText('角色 …' + role.id.slice(-6))
  await row.getByRole('button', { name: '详情' }).click()
  const details = page.getByRole('dialog', { name: '审计详情' })
  await expect(details.getByText('role.create', { exact: true })).toBeVisible()
  expect(await details.innerText()).not.toMatch(/gva:|[a-f0-9]{8}-[a-f0-9]{4}/i)
  await details.locator('summary', { hasText: '原始变更记录' }).press('Enter')
  await expect(details.getByText('变更后', { exact: true })).toBeVisible()
  await details.locator('summary', { hasText: '排查信息' }).press('Enter')
  await expect(details.getByText('请求 ID', { exact: true })).toBeVisible()
  const identifier = details.locator('.entity-id').filter({ has: page.getByRole('button', { name: '复制标识 ' + role.id, exact: true }) })
  await identifier.locator('summary').press('Enter')
  await expect(identifier.locator('code')).toHaveText(role.id)
  await page.keyboard.press('Escape')
  await expect(details).toBeHidden()
  const actor = page.getByRole('combobox', { name: '人员', exact: true })
  await actor.selectOption(account.id)
  await page.getByRole('button', { name: '查询', exact: true }).click()
  await expect(page.locator('.audit-summary[role=status]')).toContainText('…' + account.id.slice(-6))
  await expect(actor).toHaveValue(account.id)
})

test('E+ account keeps local actions by their status, clears cancelled credentials and signs out once', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 720 })
  const headers = await signIn(page, 'alice', '/starter/account?tenant=alpha')
  const posts = []
  page.on('request', request => { if (request.method() === 'POST') posts.push(new URL(request.url()).pathname) })
  const security = page.getByRole('region', { name: '登录与安全' })
  const password = security.getByRole('button', { name: '修改密码', exact: true })
  const exit = security.getByRole('button', { name: '退出登录', exact: true })
  await expect(password).toBeInViewport()
  await expect(exit).toBeInViewport()
  await expect(security.getByRole('button', { name: /统一退出|添加外部登录/ })).toHaveCount(0)
  await expect(page.getByLabel('当前密码', { exact: true })).toHaveCount(0)
  await password.press('Enter')
  const current = page.getByLabel('当前密码', { exact: true })
  await expect(current).toBeFocused()
  await current.fill('discard-on-close')
  await page.getByRole('button', { name: '显示当前密码', exact: true }).click()
  await expect(current).toHaveAttribute('type', 'text')
  await page.getByLabel('新密码', { exact: true }).fill('short')
  await page.getByRole('button', { name: '修改密码并重新登录' }).click()
  await expect(page.getByRole('dialog').getByRole('alert')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(password).toBeFocused()
  await password.press('Enter')
  await expect(current).toHaveAttribute('type', 'password')
  await expect(current).toHaveValue('')
  await expect(page.getByLabel('新密码', { exact: true })).toHaveValue('')
  await expect(current).toBeFocused()
  await page.getByRole('button', { name: '取消', exact: true }).click()
  await expect(page.getByRole('dialog')).toBeHidden()
  await exit.press('Enter')
  const confirmation = page.getByRole('dialog', { name: '退出登录', exact: true })
  await expect(confirmation.getByRole('button', { name: '取消' })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(exit).toBeFocused()
  expect(posts).toEqual([])
  await exit.press('Enter')
  await confirmation.getByRole('button', { name: '确认退出', exact: true }).click()
  await expect(page).toHaveURL(/#\/login/)
  expect(posts.filter(path => path === '/api/starter/auth/logout')).toHaveLength(1)
  await json(page.request, '/api/starter/me', headers, 'get', undefined, 401)
})

test('E+ fault-injected-live failed focus refresh dismisses an unsubmitted visible password', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 780 })
  await signIn(page, 'alice', '/starter/account?tenant=alpha')
  const change = page.getByRole('button', { name: '修改密码', exact: true })
  const current = page.getByLabel('当前密码', { exact: true })
  await change.click()
  let writes = 0
  page.on('request', request => { if (request.method() === 'POST') writes++ })
  await current.fill('temporary-input')
  await page.getByRole('button', { name: '显示当前密码' }).click()
  await expect(current).toHaveAttribute('type', 'text')
  await page.route('**/starter/me', route => route.fulfill({ status: 503, json: { code: 503 } }), { times: 1 })
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await expect(page.getByRole('alert')).toContainText('账号信息可能已过期')
  await expect(page.locator('input[autocomplete=current-password]')).toHaveCount(0)
  await page.getByRole('button', { name: '刷新权限', exact: true }).click()
  await change.click()
  await expect(current).toHaveAttribute('type', 'password')
  await expect(current).toHaveValue('')
  expect(writes).toBe(0)
})

test('E+ first password recovery after another tab signs in leaves the replacement intact', async ({ page, context }) => {
  const account = await freshAccount(page, { 'x-token': await loginToken(page.request) }, 'replaced')
  await page.goto('/#/login')
  await page.getByPlaceholder('请输入用户名').fill(account.username)
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(account.temporaryPassword)
  await page.getByRole('button', { name: /^登\s*录$/ }).click()
  await expect(page.getByRole('button', { name: '修改密码并重新登录' })).toBeEnabled()
  const writes = []
  page.on('request', request => {
    if (/\/auth\/(logout|change-password)$/.test(request.url())) writes.push(request.method())
  })
  const peer = await context.newPage()
  await signIn(peer, 'alice', '/login')
  await peer.goto('/#/starter/account?tenant=alpha')
  const accountTitle = peer.getByRole('heading', { name: '我的账号' })
  await expect(accountTitle).toBeVisible()
  await page.getByRole('button', { name: '退出', exact: true }).click()
  await expect(page).toHaveURL(/#\/login/)
  await expect(page.getByRole('alert')).toContainText('账号或登录方式已变化')
  await page.getByRole('button', { name: '刷新', exact: true }).click()
  await expect(page.getByPlaceholder('请输入用户名')).toBeVisible()
  await peer.reload()
  await expect(accountTitle).toBeVisible()
  expect(writes).toEqual([])
  await peer.close()
})

test('E+ fault-injected-live first password logout remains pinned and exclusive until recovery', async ({ page }) => {
  const account = await freshAccount(page, { 'x-token': await loginToken(page.request) }, 'restricted')
  await page.goto('/#/login')
  await page.getByPlaceholder('请输入用户名').fill(account.username)
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(account.temporaryPassword)
  await page.getByRole('button', { name: /^登\s*录$/ }).click()
  const change = page.getByRole('button', { name: '修改密码并重新登录' })
  const logout = page.getByRole('button', { name: '退出', exact: true })
  await expect(change).toBeEnabled()
  const exits = [], changes = []
  page.on('request', request => {
    if (request.url().endsWith('/auth/change-password')) changes.push(request.headers()['if-account-match'])
  })
  await page.route('**/auth/logout', async route => {
    exits.push(route.request().headers()['if-account-match'])
    if (exits.length === 1) await route.abort('failed')
    else await route.continue()
  })
  await page.getByLabel('当前临时密码', { exact: true }).fill(account.temporaryPassword)
  await page.getByLabel('新密码', { exact: true }).fill(fixturePassword())
  await page.getByLabel('再次输入新密码', { exact: true }).fill(fixturePassword())
  await logout.click()
  await expect(page.getByRole('alert')).toContainText('退出结果未知')
  await expect(change).toBeDisabled()
  await page.locator('.identity-first-password form').evaluate(form => form.requestSubmit())
  await logout.click()
  await expect(page).toHaveURL(/#\/login/)
  const match = 'local:gva:' + account.id
  expect(exits).toEqual([match, match])
  expect(changes).toEqual([])
  await signIn(page, 'alice', '/starter/account?tenant=alpha')
  await page.evaluate(() => { window.location.hash = '/change-password' })
  await expect(page.getByRole('heading', { name: '我的账号' })).toBeVisible()
  await expect(page).toHaveURL(/#\/starter\/account/)
  await expect(change).toHaveCount(0)
})

for (const [switched, title] of [
  ['during', 'E+ fault-injected-live password cleanup never signs out a replacement session'],
  ['later', 'E+ fault-injected-live password recovery refuses a later session change'],
  ['', 'E+ fault-injected-live confirmed password change retries only the failed sign-out']
]) test(title, async ({ page }) => {
  const admin = { 'x-token': await loginToken(page.request) }
  const account = await freshAccount(page, admin, 'cleanup')
  const first = await json(page.request, '/api/base/login', {}, 'post', { username: account.username, password: account.temporaryPassword })
  await json(page.request, '/api/starter/auth/change-password', { 'x-token': first.token }, 'post', { currentPassword: account.temporaryPassword, newPassword: fixturePassword() })
  const previous = await signIn(page, account.username, '/starter/account')
  await page.getByRole('button', { name: '修改密码', exact: true }).click()
  let changes = 0, exits = 0
  page.on('request', request => {
    if (request.url().endsWith('/auth/change-password')) changes++
    if (request.url().endsWith('/auth/logout')) exits++
  })
  await page.route('**/auth/logout', async route => {
    if (switched === 'during') await page.evaluate(token => localStorage.setItem('token', token), admin['x-token'])
    await route.fulfill({ status: 503, json: { code: 503 } })
  }, { times: switched ? 1 : 2 })
  await page.getByLabel('当前密码', { exact: true }).fill(fixturePassword())
  await page.getByLabel('新密码', { exact: true }).fill('browser-new-password')
  await page.getByRole('button', { name: '修改密码并重新登录' }).click()
  await expect(page).toHaveURL(/#\/login/)
  await json(page.request, '/api/starter/me', previous, 'get', undefined, 401)
  expect([changes, exits]).toEqual([1, 1])
  const retry = page.getByRole('button', { name: '重试结束会话' })
  if (switched === 'later') {
    await expect(retry).toBeEnabled()
    await page.evaluate(token => localStorage.setItem('token', token), admin['x-token'])
    await retry.click()
  }
  if (switched) {
    await expect(page.getByRole('alert')).toContainText('其他页面已切换会话')
    await expect(retry).toHaveCount(0)
    await expect(page.getByPlaceholder('请输入用户名')).toHaveCount(0)
    await page.getByRole('button', { name: '刷新', exact: true }).click()
    await expect(page.getByPlaceholder('请输入用户名')).toBeVisible()
    expect(await page.evaluate(token => localStorage.getItem('token') === token, admin['x-token'])).toBe(true)
    await json(page.request, '/api/starter/me', admin)
    expect([changes, exits]).toEqual([1, 1])
    return
  }
  await expect(page.getByText(/密码已修改，退出尚未确认/)).toBeVisible()
  const loginButton = page.getByRole('button', { name: /^登\s*录$/ })
  await expect(loginButton).toBeDisabled()
  await retry.click()
  await expect(page.locator('#login-error')).toBeVisible()
  await expect(loginButton).toBeDisabled()
  expect([changes, exits]).toEqual([1, 2])
  await retry.click()
  await expect(loginButton).toBeEnabled()
  await expect(page.locator('#login-error')).toHaveCount(0)
  await expect(page.getByText('密码已修改，请使用新密码登录。')).toBeVisible()
  expect([changes, exits]).toEqual([1, 3])
  const signedIn = await json(page.request, '/api/base/login', {}, 'post', { username: account.username, password: 'browser-new-password' })
  expect((await json(page.request, '/api/starter/me', { 'x-token': signedIn.token })).account.id).toBe(account.id)
})

test('E+ fault-injected-live unknown password response clears the form and cannot be replayed after refresh', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 780 })
  await signIn(page, 'alice', '/starter/account?tenant=alpha')
  let attempts = 0
  await page.route('**/starter/auth/change-password', route => {
    attempts++
    return route.fulfill({ status: 503, json: { code: 503, msg: 'unavailable' } })
  })
  const change = page.getByRole('button', { name: '修改密码', exact: true })
  await change.click()
  await page.getByLabel('当前密码', { exact: true }).fill('temporary-input')
  await page.getByLabel('新密码', { exact: true }).fill('replacement-input')
  await page.getByRole('button', { name: '修改密码并重新登录' }).click()
  await expect(page.getByRole('alert').filter({ hasText: '账号信息可能已过期' })).toBeVisible()
  await expect(page.locator('input[autocomplete$="-password"]')).toHaveCount(0)
  await page.getByRole('button', { name: '刷新权限', exact: true }).click()
  await expect(page.getByRole('alert').filter({ hasText: '密码修改结果未知，密码输入已清空' })).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(change).toBeDisabled()
  await expect(page.getByRole('main').getByRole('button', { name: '退出登录', exact: true })).toBeEnabled()
  expect(attempts).toBe(1)
})

test('E+ customer split steps across pages, edits in place and returns to the updated record', async ({ page }) => {
  await login(page)
  const { rows, headers, path } = await createWorkspaceRows(page, 'customers',
    Array.from({ length: 30 }, (_, index) => ({ name: '星港 ' + String(index + 1).padStart(2, '0'), phone: '' })))
  const me = await json(page.request, '/api/starter/me', headers)
  const requests = []
  page.on('request', req => { if (new URL(req.url()).pathname.startsWith(path)) requests.push(req) })
  await page.goto('/#/starter/customers?tenant=alpha&q=星港&offset=20')
  const grip = page.getByRole('separator', { name: '调整列表宽度' })
  await expect(grip).toBeVisible()
  await grip.press('End')
  expect(await grip.getAttribute('aria-valuenow')).toEqual(await grip.getAttribute('aria-valuemax'))
  await grip.press('Home')
  expect(await grip.getAttribute('aria-valuenow')).toEqual(await grip.getAttribute('aria-valuemin'))
  await grip.press('Enter')
  const first = page.getByRole('link', { name: /^星港 / }).first()
  await first.press('/')
  await expect(page.getByRole('searchbox')).toBeFocused()
  await first.press('ArrowDown')
  await expect(page.getByRole('link', { name: /^星港 / }).nth(1)).toBeFocused()
  await page.keyboard.press('ArrowUp')
  await expect(first).toBeFocused()
  const previous = page.getByRole('button', { name: '上一条客户' })
  const next = page.getByRole('button', { name: '下一条客户' })
  await first.press('Enter')
  const info = page.locator('.starter-detail-info')
  await expect(info).toBeVisible()
  await expect(info).not.toHaveAttribute('open', '')
  await info.locator(':scope > summary').press('Enter')
  await expect(info.locator('.entity-id summary')).toHaveCount(2)
  await info.locator('.entity-id summary').first().press('Enter')
  await expect(info.locator('.entity-id code').first()).toBeVisible()
  await previous.click()
  await expect(page).not.toHaveURL(/offset=/)
  await expect(info).not.toHaveAttribute('open', '')
  await expect(info.locator('.entity-id code').first()).toBeHidden()
  await expect(previous).toBeFocused()
  await next.click()
  await expect(page).toHaveURL(/offset=20/)
  await expect(next).toBeFocused()
  const last = page.getByRole('link', { name: /^星港 / }).last()
  await last.press('Enter')
  const name = await last.innerText()
  await expect(page.getByRole('heading', { name, exact: true })).toBeFocused()
  await expect(next).toHaveAttribute('aria-disabled', 'true')
  await page.keyboard.press('Tab')
  await expect(page.getByRole('button', { name: '编辑', exact: true })).toBeFocused()
  await page.keyboard.press('Enter')
  const dialog = page.getByRole('dialog')
  const phone = dialog.getByRole('textbox', { name: /联系方式/ })
  await expect(phone).toBeFocused()
  await phone.fill('分机 221')
  await dialog.getByRole('button', { name: '保存', exact: true }).click()
  await expect(dialog).toBeHidden()
  const record = rows.find(row => row.name === name)
  const saved = await page.request.get(path + '/' + record.id, { headers })
  expect((await saved.json()).data).toMatchObject({ phone: '分机 221', version: 2 })
  const link = page.getByRole('link', { name, exact: true })
  await expect(link).toBeInViewport()
  await expect(page.getByText('已保留原位置')).toBeVisible()
  await expect(page).toHaveURL(/offset=20/)
  await expect(page.locator('.starter-detail-panel :focus')).toHaveCount(1)
  await page.keyboard.press('Escape')
  await expect(link).toBeFocused()
  await page.getByRole('button', { name: '重新排序' }).click()
  await expect(first).toHaveText(name)
  await expect(link).toBeInViewport()
  await expect(page).not.toHaveURL(/offset=/)
  expect(requests.some(req => req.method() === 'PATCH')).toBe(true)
  expect(requests.some(req => req.method() === 'GET' && new URL(req.url()).pathname === path)).toBe(true)
  expect(requests.some(req => req.method() === 'GET' && new URL(req.url()).pathname !== path)).toBe(true)
  for (const req of requests) expect(req.headers()['if-account-match']).toBe('local:gva:' + me.account.id)
})

test('E+ closing a refreshed or deleted customer never restores the old preview', async ({ page }) => {
  await login(page)
  const name = 'Local preview'
  const { rows, headers, path } = await createWorkspaceRows(page, 'customers', [{ name, phone: 'first' }])
  const endpoint = path + '/' + rows[0].id
  await page.goto('/#/starter/customers?tenant=alpha&q=Local%20preview')
  const link = page.getByRole('link', { name, exact: true })
  const contact = page.locator('.starter-contact')
  const close = page.getByRole('button', { name: '关闭详情' })
  await expect(contact).toHaveText('first')
  expect((await page.request.patch(endpoint, { headers, data: { name, phone: 'updated', version: 1 } })).status()).toBe(200)
  await link.click()
  await expect(contact).toHaveText('updated')
  await close.click()
  await expect(link).toBeFocused()
  await expect(contact).toHaveText('updated')
  expect((await page.request.delete(endpoint, { headers, data: { version: 2 } })).status()).toBe(200)
  const denied = page.waitForResponse(res => res.url().endsWith(endpoint) && res.request().method() === 'GET')
  await link.click()
  expect((await denied).status()).toBe(404)
  await expect(page.getByRole('alert')).toBeVisible()
  await close.click()
  await expect(page).toHaveURL(/customers\?tenant=alpha/)
  await expect(link).toHaveCount(0)
  await expect(contact).toHaveCount(0)
  await expect(page.getByRole('button', { name: '编辑', exact: true })).toHaveCount(0)
})

test('E+ sorting a held customer onto the next page keeps adjacent records and return focus reachable', async ({ page }) => {
  await login(page)
  await createWorkspaceRows(page, 'customers', Array.from({ length: 22 }, (_, index) => ({
    name: 'Edge ' + String(index + 1).padStart(2, '0'), phone: ''
  })))
  await page.goto('/#/starter/customers?tenant=alpha&q=Edge&sort=name&direction=asc')
  await page.getByRole('link', { name: 'Edge 20' }).click()
  await expect(page.getByRole('heading', { name: 'Edge 20' })).toBeFocused()
  await page.keyboard.press('e')
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: /客户名称/ }).fill('Edge 21Z')
  await dialog.getByRole('button', { name: '保存' }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByText('已保留原位置')).toBeVisible()
  await page.getByRole('button', { name: '下一条客户' }).click()
  await expect(page).toHaveURL(/offset=20/)
  await expect(page.getByRole('heading', { name: 'Edge 22' })).toBeVisible()
  await page.getByRole('button', { name: '上一条客户' }).click()
  await expect(page.getByRole('heading', { name: 'Edge 21Z' })).toBeVisible()
  await page.getByRole('button', { name: '关闭详情' }).click()
  await expect(page.getByRole('link', { name: 'Edge 21Z' })).toBeFocused()
})

test('E+ work order filters and version preflight never submit an obsolete selection', async ({ page }) => {
  await login(page)
  const { rows, headers, path } = await createWorkspaceRows(page, 'workorders', [
    { title: 'Follow up A', status: 'open', priority: 1, urgent: true },
    { title: 'Follow up B', status: 'open', priority: 2, urgent: false },
    { title: 'Follow up C', status: 'closed', priority: 3, urgent: true }
  ])
  await page.goto('/#/starter/workorders?tenant=alpha&q=Follow%20up&sort=title&direction=asc')
  const actions = page.getByRole('search')
  await actions.getByRole('combobox', { name: '状态', exact: true }).selectOption('open')
  await actions.getByRole('button', { name: '只看紧急' }).click()
  const links = page.getByRole('link', { name: /^Follow up/ })
  await expect(links).toHaveText(['Follow up A'])
  await actions.getByRole('button', { name: '非紧急' }).click()
  await expect(links).toHaveText(['Follow up B'])
  await actions.getByRole('button', { name: '非紧急' }).click()
  await expect(links).toHaveText(['Follow up A', 'Follow up B'])
  await links.first().press('Enter')
  const heading = name => page.getByRole('heading', { name, exact: true })
  await expect(heading('Follow up A')).toBeFocused()
  await page.keyboard.press('ArrowRight')
  await expect(heading('Follow up B')).toBeFocused()
  await page.keyboard.press('e')
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('textbox', { name: '标题', exact: true })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  await page.getByRole('button', { name: '表格', exact: true }).click()
  await page.getByRole('checkbox', { name: '全选本页', exact: true }).check()
  const result = await page.request.patch(path + '/' + rows[1].id, { headers, data: {
    title: 'Follow up B revised', priority: 3, status: 'open', urgent: false, version: 1
  } })
  expect(result.status()).toBe(200)
  const writes = []
  page.on('request', req => { if (req.method() === 'PATCH' || req.url().endsWith('/batch/status')) writes.push(req.url()) })
  await page.getByRole('button', { name: '修改状态', exact: true }).click()
  const alert = page.getByRole('alert').filter({ hasText: '选中的记录已变化' })
  await expect(alert).toBeVisible()
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('checkbox', { checked: true })).toHaveCount(0)
  await alert.getByRole('button', { name: '刷新数据' }).click()
  await expect(links).toHaveText(['Follow up A', 'Follow up B revised'])
  expect(writes).toHaveLength(0)
})

test('E+ fault-injected-live permission refresh interrupts preflight without writing', async ({ page }) => {
  await login(page)
  const { path } = await createWorkspaceRows(page, 'workorders', ['A', 'B', 'C'].map(letter => ({
    title: 'Check ' + letter, status: 'open', priority: 1, urgent: false
  })))
  await page.goto('/#/starter/workorders?tenant=alpha&q=Check')
  await page.getByRole('button', { name: '表格', exact: true }).click()
  await page.getByRole('checkbox', { name: '全选本页', exact: true }).check()
  await expect(page.getByText('已选 3 条')).toBeVisible()
  const requests = []
  await page.route('**' + path + '/batch/*', async route => {
    requests.push(new URL(route.request().url()).pathname)
    await route.fulfill({ status: 403, json: { code: 403 } })
  })
  await page.getByRole('button', { name: '修改状态', exact: true }).click()
  const alert = page.getByRole('alert').filter({ hasText: '权限核对中断，未提交修改' })
  await expect(alert).toBeVisible()
  await expect(page.getByRole('dialog')).toBeHidden()
  await expect(page.getByRole('checkbox', { checked: true })).toHaveCount(0)
  await alert.getByRole('button', { name: '刷新权限' }).click()
  await expect(page.getByRole('checkbox', { name: '全选本页', exact: true })).toBeEnabled()
  expect(requests).toEqual([path + '/batch/preview'])

  // An unavailable session is recovered outside the inert workspace. Once
  // that succeeds the previous selection stays cleared, with no second retry.
  await page.setViewportSize({ width: 390, height: 844 })
  await page.unroute('**' + path + '/batch/*')
  await page.route('**' + path + '/batch/*', async route => {
    requests.push(new URL(route.request().url()).pathname)
    await route.fulfill({ status: 503, json: { code: 503 } })
  })
  const all = page.getByRole('checkbox', { name: '全选本页', exact: true })
  await all.check()
  await page.getByRole('button', { name: '修改状态', exact: true }).click()
  const recovery = page.getByRole('button', { name: '刷新权限并核对' })
  await expect(recovery).toBeFocused()
  await recovery.press('Enter')
  await expect(all).toBeEnabled()
  await expect(all).toBeFocused()
  await expect(page.getByRole('checkbox', { checked: true })).toHaveCount(0)
  await expect(page.getByText('权限已刷新，未提交修改。请重新选择。')).toBeVisible()
  await expect(alert).toHaveCount(0)
  await all.check()
  await expect(page.getByText('已选 3 条')).toBeVisible()
  expect(requests).toEqual([path + '/batch/preview', path + '/batch/preview'])
})

test('E+ table selection survives pagination and drawer navigation, with safe copy and CSV', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await login(page, 'local.bob')
  await createWorkspaceRows(page, 'customers', Array.from({ length: 21 }, (_, index) => ({
    name: 'Transfer ' + String(index).padStart(2, '0'), phone: index === 20 ? '=SUM(2,3)' : '+1 "123"'
  })))
  // Single-tenant deep links can omit the tenant. Paging adds the same resolved tenant.
  await page.goto('/#/starter/customers?q=Transfer&sort=name&direction=asc')
  await page.getByRole('button', { name: '表格', exact: true }).click()
  const all = page.getByRole('checkbox', { name: '全选本页', exact: true })
  await page.getByRole('checkbox', { name: '选择“Transfer 00”' }).check()
  await expect(all).toHaveJSProperty('indeterminate', true)
  await page.getByRole('button', { name: '下一页' }).click()
  await expect(page.getByRole('link', { name: 'Transfer 20' })).toBeVisible()
  await all.check()
  await expect(page.getByText('已选 2 条')).toBeVisible()
  const link = page.getByRole('link', { name: 'Transfer 20' })
  await link.press('Enter')
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('heading', { name: 'Transfer 20' })).toBeFocused()
  await dialog.getByRole('button', { name: '关闭详情' }).click()
  await expect(link).toBeFocused()
  await page.getByRole('button', { name: '复制', exact: true }).click()
  await expect(page.getByText('已复制 2 条记录。')).toBeVisible()
  const text = await page.evaluate(() => navigator.clipboard.readText())
  expect(text.split('\n')).toHaveLength(3)
  expect(text).toContain("Transfer 20\t'=SUM(2,3)")
  expect(text).toContain("Transfer 00\t'+1")
  const file = page.waitForEvent('download')
  await page.getByRole('button', { name: '导出 CSV' }).click()
  const stream = await (await file).createReadStream()
  const chunks = []
  for await (const chunk of stream) chunks.push(chunk)
  const csv = Buffer.concat(chunks).toString('utf8')
  expect(csv).toContain(`"Transfer 00","'+1 ""123"""`)
  expect(csv).toContain(`"Transfer 20","'=SUM(2,3)"`)
  expect(csv).not.toContain('gva:')
  await page.getByRole('button', { name: /排序方向/ }).click()
  await expect(page.getByText('已选 2 条')).toHaveCount(0)
})

for (const uncertain of [false, true]) test(`E+ ${uncertain ? 'fault-injected-live committed 500' : 'live concurrent conflict'} stops the work order batch without replay`, async ({ page }) => {
  await login(page)
  const { rows, headers, path } = await createWorkspaceRows(page, 'workorders',
    ['A', 'B', 'C', 'D'].map((letter, i) => ({ title: 'Batch ' + letter, priority: i + 1, urgent: !!(i % 2), status: i === 3 ? 'closed' : 'open' })))
  if (uncertain) await page.setViewportSize({ width: 320, height: 900 })
  await page.goto('/#/starter/workorders?tenant=alpha&q=Batch&sort=title&direction=asc')
  await page.getByRole('button', { name: '表格', exact: true }).click()
  await page.getByRole('checkbox', { name: '全选本页', exact: true }).check()
  await expect(page.getByText('已选 4 条')).toBeVisible()
  const writes = []
  page.on('request', req => {
    if (req.method() === 'PATCH' || req.url().endsWith(path + '/batch/status')) writes.push(req.postDataJSON())
  })
  const change = page.getByRole('button', { name: '修改状态', exact: true })
  const dialog = page.getByRole('dialog', { name: '修改状态' })
  await change.press('Enter')
  await dialog.getByRole('combobox').press('Escape')
  await expect(dialog).toBeHidden()
  await expect(change).toBeFocused()
  await expect(page.getByText('已选 4 条')).toBeVisible()
  await page.keyboard.press('Enter')
  await dialog.getByRole('combobox').selectOption('closed')
  await expect(dialog).toContainText('将修改 3 条，跳过状态相同的 1 条。')
  expect(writes).toHaveLength(0)
  const second = path + '/' + rows[1].id
  if (uncertain) {
    await page.route('**' + path + '/batch/status', async route => {
      const committed = await route.fetch()
      expect(committed.status()).toBe(200)
      await route.fulfill({ status: 500, json: { code: 500 } })
    })
  } else {
    const result = await page.request.patch(second, { headers, data: { title: 'Batch B updated elsewhere', priority: 5, urgent: true, status: 'open', version: rows[1].version } })
    expect(result.status()).toBe(200)
  }
  await dialog.getByRole('button', { name: '确认修改' }).click()
  const alert = page.getByRole('alert')
  if (uncertain) await expect(alert).not.toContainText('已修改')
  else await expect(alert).toContainText('已修改 1 条，跳过 1 条，未执行 1 条。')
  await expect(alert).toContainText(uncertain ? '保存结果未知' : '已被修改')
  const read = async row => (await (await page.request.get(path + '/' + row.id, { headers })).json()).data
  expect(await read(rows[0])).toMatchObject({ status: 'closed', version: 2, priority: 1 })
  expect(await read(rows[1])).toMatchObject(uncertain ? { status: 'closed', version: 2 } : { title: 'Batch B updated elsewhere', priority: 5, status: 'open', version: 2 })
  expect(await read(rows[2])).toMatchObject(uncertain ? { status: 'closed', version: 2 } : { status: 'open', version: 1 })
  expect(await read(rows[3])).toMatchObject({ status: 'closed', version: 1 })
  if (uncertain) {
    const create = page.getByRole('button', { name: '新建工单' })
    await expect(create).toBeDisabled()
    await page.getByRole('button', { name: '刷新数据', exact: true }).click()
    await expect(create).toBeDisabled()
    await alert.getByText('查看本次提交的 3 张工单').click()
    await expect(alert.getByRole('link')).toHaveText(['Batch A', 'Batch B', 'Batch C'])
    await alert.getByRole('link', { name: 'Batch B' }).click()
    await expect(page.getByRole('heading', { name: 'Batch B', exact: true })).toBeVisible()
    await expect(create).toBeDisabled()
  }
  expect(writes).toEqual([{ status: 'closed', items: rows.slice(0, 3).map(({ id, version }) => ({ id, version })) }])
})

test('E+ short mobile work order selection fits without a nested card scroller', async ({ page }) => {
  await login(page)
  await createWorkspaceRows(page, 'workorders', Array.from({ length: 21 }, (_, i) => ({
    title: 'Compact ' + i, status: 'open', priority: 1, urgent: false
  })))
  await page.setViewportSize({ width: 375, height: 667 })
  await page.goto('/#/starter/workorders?tenant=alpha&q=Compact')
  const table = page.getByRole('button', { name: '表格', exact: true })
  await table.click()
  await page.getByRole('checkbox', { name: '全选本页' }).check()
  const selected = page.getByText('已选 20 条', { exact: true })
  const clear = page.getByRole('button', { name: '取消选择', exact: true })
  for (const width of [375, 320]) {
    await page.setViewportSize({ width, height: width === 375 ? 667 : 640 })
    const count = await selected.boundingBox()
    const cancel = await clear.boundingBox()
    expect(Math.abs(count.y + count.height / 2 - cancel.y - cancel.height / 2)).toBeLessThan(4)
    const cards = page.locator('.starter-data-cards')
    expect(await cards.evaluate(el => el.scrollHeight <= el.clientHeight + 1)).toBe(true)
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1)).toBe(true)
  }
  await expect(table).toHaveAccessibleDescription('可批量选择')
  await page.getByRole('button', { name: '下一页' }).press('Enter')
  await expect(page.getByRole('status').filter({ hasText: '21–21' })).toBeVisible()
  await clear.click()
  await expect(selected).toBeHidden()
})

test('E+ role editor explains a disabled switch above the permission matrix', async ({ page }) => {
  await login(page)
  await page.goto('/#/starter/access?tenant=alpha')
  const owner = page.getByRole('row').filter({ hasText: '内置' }).getByRole('button', { name: '查看 / 编辑' })
  await owner.click()
  await page.setViewportSize({ width: 390, height: 844 })
  const drawer = page.getByRole('dialog', { name: '角色详情' })
  const enable = drawer.getByRole('checkbox', { name: '启用角色' })
  await expect(enable).toBeDisabled()
  await expect(drawer.getByText('内置所有者不可编辑。')).toBeInViewport()
  await expect(enable).toHaveAccessibleDescription('内置所有者不可编辑。')
})

test('E+ twenty cross-page status changes use one preview and one command', async ({ page }) => {
  await login(page)
  const { path, rows, headers } = await createWorkspaceRows(page, 'workorders', Array.from({ length: 21 }, (_, i) => ({
    title: 'Dispatch ' + String(i).padStart(2, '0'), status: 'open', urgent: i % 2 === 0, priority: 3
  })))
  await page.goto('/#/starter/workorders?tenant=alpha&q=Dispatch&sort=title&direction=asc')
  await page.getByRole('button', { name: '表格', exact: true }).click()
  const all = page.getByRole('checkbox', { name: '全选本页', exact: true })
  await all.check()
  await page.getByRole('checkbox', { name: '选择“Dispatch 19”' }).uncheck()
  await page.getByRole('button', { name: '下一页' }).press('Enter')
  await expect(page.getByRole('link', { name: 'Dispatch 20' })).toBeFocused()
  await all.check()
  await expect(page.getByText('已选 20 条')).toBeVisible()
  const requests = []
  page.on('request', req => {
    if (new URL(req.url()).pathname.startsWith('/api/starter/')) requests.push(req)
  })
  const reloaded = page.waitForResponse(res => res.request().method() === 'GET' && new URL(res.url()).pathname === path)
  await confirmBatch(page)
  await expect(page.getByText('已修改 20 条，跳过状态相同的 0 条。')).toBeVisible()
  expect((await reloaded).status()).toBe(200)
  const calls = requests.filter(req => new URL(req.url()).pathname.startsWith(path))
  expect(calls.map(req => [req.method(), new URL(req.url()).pathname])).toEqual([
    ['POST', path + '/batch/preview'], ['POST', path + '/batch/status'], ['GET', path]
  ])
  expect(requests.length).toBeLessThanOrEqual(7)
  const selected = rows.filter((_, i) => i !== 19)
  const items = selected.map(({ id, version }) => ({ id, version }))
  expect(calls[0].postDataJSON()).toEqual({ items })
  expect(calls[1].postDataJSON()).toEqual({ items, status: 'closed' })
  for (const req of calls) expect(req.headers()['if-account-match']).toBe('local:' + rows[0].ownerId)
  for (const [i, row] of rows.entries()) {
    const saved = await json(page.request, path + '/' + row.id, headers)
    expect(saved).toMatchObject({ title: row.title, priority: row.priority, urgent: row.urgent, ownerId: row.ownerId,
      status: i === 19 ? 'open' : 'closed', version: i === 19 ? 1 : 2 })
  }
})

async function openBatch(page, name) {
  await page.goto('/#/starter/workorders?tenant=alpha&q=' + name + '&sort=title&direction=asc')
  await page.getByRole('button', { name: '表格', exact: true }).click()
  await page.getByRole('checkbox', { name: '全选本页', exact: true }).check()
  await expect(page.getByText('已选 3 条')).toBeVisible()
}

async function confirmBatch(page) {
  await page.getByRole('button', { name: '修改状态', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: '修改状态' })
  await dialog.getByRole('combobox').selectOption('closed')
  await dialog.getByRole('button', { name: '确认修改' }).click()
}

test('E+ fault-injected-live unverified 403 progress requires anonymous outcome review', async ({ page }) => {
  await login(page)
  const { path } = await createWorkspaceRows(page, 'workorders', ['A', 'B', 'C'].map(letter => ({
    title: 'Damaged ' + letter, status: 'open', priority: 1, urgent: false
  })))
  await openBatch(page, 'Damaged')
  const writes = []
  await page.route('**' + path + '/batch/status', async route => {
    writes.push((await route.fetch()).status())
    await route.fulfill({ status: 403, json: { code: 403, progress: { updated: 1, skipped: 0, remaining: 0 } } })
  })
  await confirmBatch(page)
  const alert = page.getByRole('alert').filter({ hasText: '保存结果未知' })
  const create = page.getByRole('button', { name: '新建工单' })
  await expect(alert).toBeVisible()
  await expect(alert).not.toContainText(/Damaged|已修改/)
  await expect(alert.getByRole('link')).toHaveCount(0)
  await expect(create).toBeDisabled()
  await alert.getByRole('button', { name: '结束未知提交核对' }).click()
  await page.getByRole('dialog').getByRole('button', { name: '确定' }).click()
  await expect(create).toBeEnabled()
  expect(writes).toEqual([200])
})

test('E+ fault-injected-live uncertain bulk changes allow read-only cross-page review', async ({ page }) => {
  await login(page)
  const { path } = await createWorkspaceRows(page, 'workorders', Array.from({ length: 21 }, (_, i) => ({
    title: 'Cross ' + String(i).padStart(2, '0'), status: 'open', priority: 1, urgent: false
  })))
  await page.goto('/#/starter/workorders?tenant=alpha&q=Cross&sort=title&direction=asc')
  await page.getByRole('button', { name: '表格', exact: true }).click()
  await page.getByRole('checkbox', { name: '选择“Cross 19”' }).check()
  await page.getByRole('button', { name: '下一页' }).click()
  await page.getByRole('checkbox', { name: '选择“Cross 20”' }).check()
  const writes = []
  await page.route('**' + path + '/batch/status', async route => {
    const committed = await route.fetch()
    writes.push(committed.status())
    await route.fulfill({ status: 503, json: { code: 503 } })
  })
  await confirmBatch(page)
  await page.getByRole('button', { name: '刷新权限并核对' }).click()
  const alert = page.getByRole('alert').filter({ hasText: '保存结果未知' })
  const create = page.getByRole('button', { name: '新建工单' })
  await expect(create).toBeDisabled()
  await expect(page.getByRole('button', { name: '上一页', exact: true })).toBeEnabled()
  await page.getByRole('button', { name: '上一页', exact: true }).press('Enter')
  await expect(page.getByRole('link', { name: 'Cross 00', exact: true })).toBeFocused()
  await expect(alert).toContainText('本次拟改为“已关闭”')
  await expect(create).toBeDisabled()
  await page.getByRole('link', { name: 'Cross 19', exact: true }).click()
  await page.getByRole('button', { name: '下一条工单' }).click()
  await expect(page.getByRole('heading', { name: 'Cross 20', exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: '编辑', exact: true }).filter({ visible: true }).first()).toBeDisabled()
  await page.getByRole('button', { name: '关闭详情', exact: true }).click()
  await expect(alert).toContainText('保存结果未知')
  await expect(create).toBeDisabled()
  expect(writes).toEqual([200])
})

test('E+ fault-injected-live unknown batch remains paused after a real permission change', async ({ page }) => {
  await login(page, 'local.bob')
  const { headers, path } = await createWorkspaceRows(page, 'workorders', ['A', 'B', 'C'].map(letter => ({
    title: 'Recovery ' + letter, status: 'open', priority: 1, urgent: false
  })))
  const admin = { 'x-token': await loginToken(page.request, 'alice') }
  const role = await createRole(page.request, admin, 'Own work orders without deletion', {
    'workorders.read': 'own', 'workorders.create': 'own', 'workorders.update': 'own'
  })
  const me = await json(page.request, '/api/starter/me', headers)
  const member = (await json(page.request, tenantBase + '/members', admin)).find(row => row.accountId === me.account.id)
  await openBatch(page, 'Recovery')
  const writes = []
  await page.route('**' + path + '/batch/status', async route => {
    const committed = await route.fetch()
    writes.push(committed.status())
    await route.fulfill({ status: 503, json: { code: 503 } })
  })
  await confirmBatch(page)
  const alert = page.getByRole('alert').filter({ hasText: '保存结果未知' })
  const create = page.getByRole('button', { name: '新建工单' })
  await expect(alert).toBeVisible()
  await expect(create).toBeDisabled()
  await expect(alert.getByText('查看本次提交的 3 张工单')).toBeVisible()
  await expect(page.getByText(/请刷新权限后再提交/)).toHaveCount(0)
  await page.getByRole('button', { name: '刷新权限并核对' }).click()
  const resolve = alert.getByRole('button', { name: '结束未知提交核对' })
  await expect(resolve).toBeEnabled()
  const buttonHeight = await resolve.evaluate(button => button.offsetHeight)
  await alert.getByText('查看本次提交的 3 张工单').click()
  await expect(alert.getByRole('link', { name: 'Recovery B' })).toBeVisible()
  expect(await resolve.evaluate(button => button.offsetHeight)).toBe(buttonHeight)
  await alert.getByRole('link', { name: 'Recovery B' }).click()
  await expect(page.getByRole('heading', { name: 'Recovery B', exact: true })).toBeVisible()
  await page.getByRole('button', { name: '关闭详情', exact: true }).click()
  await expect(create).toBeDisabled()
  await json(page.request, tenantBase + '/members/' + member.id + '/assignments', admin, 'put', {
    memberVersion: member.version, assignmentVersion: member.assignmentVersion, roleIds: [role.id], reason: 'limit the workspace'
  })
  await page.getByRole('button', { name: '刷新权限', exact: true }).click()
  // The new permissions still allow creating. Only the outcome check should
  // keep it disabled. No previous titles or detail links may cross the remount.
  await expect(page.getByRole('link', { name: 'Recovery B', exact: true })).toBeVisible()
  await expect(alert).toContainText('原清单已隐藏')
  await expect(alert.getByRole('link')).toHaveCount(0)
  await expect(alert).not.toContainText('Recovery')
  await expect(alert).not.toContainText('本次拟改为')
  await expect(alert).toContainText('保存结果未知')
  await expect(create).toBeDisabled()
  const finish = alert.getByRole('button', { name: '结束未知提交核对' })
  const dialog = page.getByRole('dialog', { name: '结束未知提交核对' })
  await finish.click()
  await dialog.getByRole('button', { name: '取消' }).click()
  await expect(create).toBeDisabled()
  await finish.click()
  await dialog.getByRole('button', { name: '确定' }).click()
  await expect(create).toBeEnabled()
  await expect(alert).toBeHidden()
  expect(writes).toEqual([200])
})

test('E+ fault-injected-live real revocation after preview preserves anonymous counts across remount', async ({ page }) => {
  await login(page, 'local.bob')
  const { rows, headers, path } = await createWorkspaceRows(page, 'workorders', ['A', 'B', 'C'].map(letter => ({
    title: 'Revoke ' + letter, status: 'open', priority: 1, urgent: false
  })))
  const admin = { 'x-token': await loginToken(page.request, 'alice') }
  const role = await createRole(page.request, admin, 'Read own work orders', { 'workorders.read': 'own' })
  const me = await json(page.request, '/api/starter/me', headers)
  const member = (await json(page.request, tenantBase + '/members', admin)).find(row => row.accountId === me.account.id)
  await openBatch(page, 'Revoke')
  const writes = []
  // Withdraw the role after preview and just before the command. The service
  // tests additionally revoke between two committed revisions.
  await page.route('**' + path + '/batch/status', async route => {
    await json(page.request, tenantBase + '/members/' + member.id + '/assignments', admin, 'put', {
      memberVersion: member.version, assignmentVersion: member.assignmentVersion, roleIds: [role.id], reason: 'withdraw edit permission'
    })
    const response = await route.fetch()
    writes.push(response.status())
    await route.fulfill({ response })
  })
  await confirmBatch(page)
  const alert = page.getByRole('alert').filter({ hasText: '修改被拒绝' })
  await expect(page.getByRole('link', { name: 'Revoke B' })).toBeVisible()
  await expect(page.getByRole('button', { name: '新建工单' })).toBeDisabled()
  await expect(page.getByRole('button', { name: '编辑“Revoke B”' })).toHaveCount(0)
  await expect(alert).toContainText('已修改 0 条，跳过 0 条，未执行 2 条。')
  await expect(alert).not.toContainText('Revoke')
  await expect(alert.getByRole('link')).toHaveCount(0)
  expect(writes).toEqual([403])
  const statuses = await Promise.all(rows.map(row => json(page.request, path + '/' + row.id, headers)))
  expect(statuses.map(row => row.status)).toEqual(['open', 'open', 'open'])
  await page.getByRole('link', { name: 'Revoke B' }).click()
  await expect(alert).toHaveCount(0)
})

for (const write of [true, false]) test(`E+ fault-injected-live second tab account change stops ${write ? 'status confirmation' : 'CSV delivery'}`, async ({ page, context }) => {
  await login(page)
  const { path, rows, headers } = await createWorkspaceRows(page, 'workorders', ['A', 'B', 'C'].map(letter => ({
    title: 'Isolate ' + letter, status: 'open', priority: 1, urgent: false
  })))
  const other = await context.newPage()
  await other.goto('/#/starter?tenant=alpha')
  await expect(other.getByRole('combobox', { name: '当前空间' })).toBeVisible()
  await page.bringToFront()
  await openBatch(page, 'Isolate')
  const replacement = await loginToken(page.request, 'local.bob')
  const requests = [], downloads = []
  page.on('download', file => downloads.push(file.suggestedFilename()))
  await page.route('**' + path + (write ? '/batch/*' : '/*'), async route => {
    if (route.request().method() !== (write ? 'POST' : 'GET')) return route.continue()
    requests.push(route.request().method())
    const response = await route.fetch()
    if (requests.length === 1) await other.evaluate(token => localStorage.setItem('token', token), replacement)
    await route.fulfill({ response })
  })
  const confirmed = page.waitForResponse(res => res.url().endsWith('/api/starter/me') && res.request().headers()['x-token'] === replacement)
  if (write) await page.getByRole('button', { name: '修改状态', exact: true }).click()
  else await page.getByRole('button', { name: '导出 CSV' }).click()
  expect((await confirmed).status()).toBe(200)
  await expect(page.getByRole('dialog')).toBeHidden()
  await expect(page.getByText('已选 3 条')).toHaveCount(0)
  await expect(page.getByRole('link', { name: /^Isolate / })).toHaveCount(0)
  const fresh = await Promise.all(rows.map(row => json(page.request, path + '/' + row.id, headers)))
  expect(fresh.map(row => row.version)).toEqual([1, 1, 1])
  expect(requests).toEqual([write ? 'POST' : 'GET'])
  expect(downloads).toEqual([])
})

test('E+ English work order filters and confirmation fit at enlarged text sizes', async ({ page }) => {
  await login(page)
  await createWorkspaceRows(page, 'workorders', [
    { title: 'Text zoom check', status: 'closed', priority: 1, urgent: false },
    { title: 'Text zoom second', status: 'open', priority: 2, urgent: false },
    { title: 'Text zoom third', status: 'open', priority: 3, urgent: false }
  ])
  await page.goto('/#/starter/workorders?tenant=alpha&q=Text%20zoom')
  await chooseLanguage(page, 'en-US')
  // CSS enlargement exercise for the live workspace, separate from native
  // Firefox text-only zoom. Check nested scroll containers as well as body.
  await page.evaluate(() => { document.documentElement.style.fontSize = '28px' })
  const fits = () => expect.poll(() => page.evaluate(() =>
    [...document.querySelectorAll('body,.starter-layout,.application-main,.starter-crud-list,.starter-list-query,.starter-list-query-main,.starter-list-query-options,.starter-sort-select,.starter-urgency,.starter-batch,.starter-batch-dialog,.starter-batch-dialog form')]
      .filter(el => el.scrollWidth > el.clientWidth + 1).map(el => el.className))).toEqual([])
  for (const width of [390, 320]) {
    await page.setViewportSize({ width, height: 900 })
    await expect(page.getByRole('link', { name: 'Text zoom check', exact: true })).toBeVisible()
    await fits()
  }
  await page.getByRole('button', { name: 'Not urgent' }).click()
  await expect(page.getByRole('button', { name: 'Not urgent' })).toHaveAttribute('aria-pressed', 'true')
  await page.getByRole('button', { name: 'Table', exact: true }).click()
  await page.getByRole('checkbox', { name: 'Select this page' }).check()
  await fits()
  await page.setViewportSize({ width: 320, height: 640 })
  const change = page.getByRole('button', { name: 'Change status' })
  await change.press('Enter')
  const dialog = page.getByRole('dialog', { name: 'Change status' })
  const plan = dialog.getByRole('status')
  await dialog.getByRole('combobox').press('ArrowDown')
  await expect(plan).toContainText('Set 1 to “Open and awaiting review”. Skip 2 already in this state.')
  await page.keyboard.press('Tab')
  await page.keyboard.press('Tab')
  await expect(dialog.getByRole('button', { name: 'Apply changes' })).toBeFocused()
  await expect(plan).toBeInViewport({ ratio: 1 })
  await fits()
  await page.keyboard.press('Shift+Tab')
  await expect(dialog.getByRole('button', { name: 'Cancel', exact: true })).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(dialog).toBeHidden()
  await expect(change).toBeFocused()
})
