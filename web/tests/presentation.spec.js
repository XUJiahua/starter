// Additional mocked presentation coverage; original69 discovery remains frozen.
import { test, expect } from '@playwright/test'
import { openPageTabs } from './helpers/shell.js'
import { openAccount } from './helpers/account.js'
const me = { account: { id: '11111111-1111-4111-8111-111111111111', displayName: 'Alice' }, authenticationMode: 'mixed', authentication: 'local' }
const effective = (tenantId, actions) => ({ kind: 'tenant', tenantId, displayName: tenantId, permissions: {}, actions })
const dataActions = Object.fromEntries(['projects', 'customers', 'attachments', 'workorders'].map((id) => [id, { read: 'own', create: 'own', update: 'own', delete: 'own' }]))
const caps = { format: 'starter-capabilities/v4', fingerprint: 'fixture-effective-actions', spaces: [effective('alpha', { ...dataActions, members: { read: 'tenant', manage: 'tenant' } }), effective('beta', dataActions)], enabledModules: ['projects', 'customers', 'attachments', 'members', 'workorders'] }
async function context(page, { unified = false } = {}) {
  const mePayload = unified ? { ...me, authentication: 'oidc', externalSession: { unifiedLogoutAvailable: true } } : me
  await page.route('**/api/starter/me', (route) => route.fulfill({ json: { code: 0, data: mePayload } }))
  await page.route('**/api/starter/capabilities', (route) => route.fulfill({ json: { code: 0, data: caps } }))
  await page.route('**/api/starter/tenants/**', (route) => route.fulfill({ json: { code: 0, data: [], meta: { limit: 20, offset: 0, hasMore: false } } }))
}

test('tabs mark only the committed full tenant location as current', async ({ page }) => {
  await context(page)
  await page.goto('/#/starter/projects?tenant=alpha')
  await expect(page.getByRole('heading', { name: '项目管理' })).toBeVisible()
  await page.goto('/#/starter/projects?tenant=beta')
  await expect(page.getByRole('combobox', { name: '当前空间', exact: true })).toHaveValue('beta')
  const tabs = page.getByRole('navigation', { name: '已打开页面' })
  if (!openPageTabs) {
    await expect(tabs).toHaveCount(0)
    await page.getByRole('combobox', { name: '当前空间', exact: true }).selectOption('alpha')
    await expect(page).toHaveURL(/tenant=alpha$/)
    return
  }
  await expect(tabs.getByRole('link', { name: '项目管理', exact: true })).toHaveCount(2)
  await expect(tabs.locator('a[aria-current=page]')).toHaveCount(1)
  await expect(tabs.locator('a[aria-current=page]')).toHaveAttribute('href', /tenant=beta$/)
  await tabs.locator('a[href$="tenant=alpha"]').click()
  await expect(page.getByRole('combobox', { name: '当前空间', exact: true })).toHaveValue('alpha')
  await expect(tabs.locator('a[aria-current=page]')).toHaveCount(1)
  await expect(tabs.locator('a[aria-current=page]')).toHaveAttribute('href', /tenant=alpha$/)
})

for (const fallback of [false, true]) test(`011 account disclosure preserves keyboard, focus and dismissal${fallback ? ' without native popover' : ''}`, async ({ page }) => {
  if (fallback) await page.addInitScript(() => { delete HTMLElement.prototype.popover })
  await context(page, { unified: true })
  await page.setViewportSize({ width: 320, height: 900 })
  await page.goto('/#/starter/projects?tenant=alpha')
  const trigger = page.getByRole('button', { name: '账号 Alice', exact: true })
  await expect(trigger).toBeVisible()
  await expect(page.locator('.application-context')).toHaveCount(0)
  await expect(page.getByRole('combobox', { name: '当前空间', exact: true })).toBeVisible()
  // Header tools are visible at every width; no disclosure hides them.
  await expect(page.locator('details.starter-tools-disclosure')).toHaveCount(0)
  await page.getByRole('button', { name: '关于应用', exact: true }).focus()
  const previousHint = page.getByRole('tooltip', { name: '关于应用', exact: true })
  await expect(previousHint).toBeVisible()
  await previousHint.hover()
  await trigger.focus(); await page.keyboard.press('Enter')
  await expect(previousHint).toBeHidden()
  await expect(trigger).toHaveAttribute('aria-expanded', 'true')
  // The account menu holds the language control, then sign out.
  await page.keyboard.press('Tab')
  await expect(page.getByRole('link', { name: '我的账号', exact: true })).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(page.getByRole('combobox', { name: '语言', exact: true })).toBeFocused()
  await page.keyboard.press('Tab')
  const logout = page.getByRole('button', { name: '退出登录', exact: true })
  await expect(logout).toBeFocused()
  const measure = button => button.evaluate(node => { const r = node.getBoundingClientRect(); const style = getComputedStyle(node); return { width: r.width, height: r.height, hit: node.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)), whiteSpace: style.whiteSpace, overflow: node.scrollWidth - node.clientWidth } })
  const shape = await measure(logout)
  expect(shape.width).toBeGreaterThanOrEqual(44); expect(shape.height).toBeGreaterThanOrEqual(44); expect(shape.hit).toBe(true); expect(shape.whiteSpace).toBe('normal'); expect(shape.overflow).toBeLessThanOrEqual(1)
  const unified = page.getByRole('button', { name: '统一退出（退出身份提供方）', exact: true })
  await expect(unified).toBeVisible()
  await page.keyboard.press('Tab'); await expect(unified).toBeFocused()
  const unifiedShape = await measure(unified)
  expect(unifiedShape.width).toBeGreaterThanOrEqual(44); expect(unifiedShape.height).toBeGreaterThanOrEqual(44); expect(unifiedShape.hit).toBe(true); expect(unifiedShape.whiteSpace).toBe('normal'); expect(unifiedShape.overflow).toBeLessThanOrEqual(1)
  await page.keyboard.press('Shift+Tab'); await expect(logout).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(trigger).toBeFocused(); await expect(logout).toBeHidden()
  await page.keyboard.press('Space'); await expect(logout).toBeVisible()
  await page.locator('.preview-version').click()
  await expect(logout).toBeHidden(); await expect(trigger).toHaveAttribute('aria-expanded', 'false')
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
})

test('011 tenant header reflects only dirty-guard committed locations', async ({ page }) => {
  await context(page)
  let logouts = 0
  page.on('request', request => { if (request.url().endsWith('/auth/logout')) logouts++ })
  await page.goto('/#/starter/customers?tenant=alpha&q=retained&offset=20')
  await page.getByRole('button', { name: '新建客户', exact: true }).click()
  await page.getByRole('textbox', { name: '客户名称', exact: true }).fill('011 unsaved')
  // Dialog modality keeps the header inert. Genuine URL navigation reaches
  // the unchanged guard before any header value or records can be committed.
  const original = page.url()
  await page.evaluate(() => { location.hash = '/starter/customers?tenant=beta&q=retained&offset=20' })
  await page.getByRole('button', { name: '继续编辑', exact: true }).click()
  await expect(page.getByRole('button', { name: '继续编辑', exact: true })).toBeHidden()
  await expect(page.getByRole('textbox', { name: '客户名称', exact: true })).toHaveValue('011 unsaved')
  expect(page.url()).toBe(original)
  await expect(page.getByRole('combobox', { name: '当前空间', exact: true })).toHaveValue('alpha')
  expect(logouts).toBe(0)
  await page.evaluate(() => { location.hash = '/starter/customers?tenant=beta&q=retained&offset=20' })
  await page.getByRole('button', { name: '离开', exact: true }).click()
  await expect(page).toHaveURL(/tenant=beta/)
  const select = page.getByRole('combobox', { name: '当前空间', exact: true })
  await select.selectOption('alpha')
  await expect(page).toHaveURL(/tenant=alpha/)
  await expect(page.getByRole('combobox', { name: '当前空间', exact: true })).toHaveValue('alpha')
  await expect(select).toBeVisible()
  const account = await openAccount(page)
  await expect(account.getByText('Alice', { exact: true })).toBeVisible()
  await page.keyboard.press('Escape')
  expect(logouts).toBe(0)
})

test('011 page tabs stay real links with keyboard scrolling, close and current location', async ({ page }) => {
  await context(page); await page.setViewportSize({ width: 320, height: 900 })
  await page.goto('/#/starter/projects?tenant=alpha')
  await expect(page.getByRole('heading', { name: '项目管理', exact: true })).toBeVisible()
  for (const title of ['客户管理', '业务附件', '成员管理', '工单管理']) {
    await page.getByRole('button', { name: '打开业务导航', exact: true }).click()
    const drawer = page.getByRole('dialog', { name: '业务导航', exact: true })
    await drawer.getByRole('link', { name: title, exact: true }).click()
    await expect(drawer).toBeHidden()
    await expect(page.getByRole('heading', { name: title === '成员管理' ? '成员' : title, exact: true })).toBeVisible()
  }
  const tabs = page.getByRole('navigation', { name: '已打开页面', exact: true })
  if (!openPageTabs) {
    await expect(tabs).toHaveCount(0)
    await expect(page).toHaveURL(/workorders\?tenant=alpha$/)
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    return
  }
  await expect(tabs.getByRole('link')).toHaveCount(5)
  await expect(tabs.getByRole('tab')).toHaveCount(0)
  const current = tabs.locator('a[aria-current=page]')
  await expect(current).toHaveAttribute('href', /workorders\?tenant=alpha$/)
  await current.focus()
  const geometry = await current.evaluate(node => { const r = node.getBoundingClientRect(), port = node.closest('nav').getBoundingClientRect(); return { width: r.width, height: r.height, visible: r.left >= port.left - 1 && r.right <= port.right + 1 } })
  expect(geometry.width).toBeGreaterThanOrEqual(44); expect(geometry.height).toBeGreaterThanOrEqual(44); expect(geometry.visible).toBe(true)
  const first = tabs.getByRole('link', { name: '项目管理', exact: true })
  await first.focus(); await expect(first).toBeFocused(); await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/projects\?tenant=alpha$/)
  await tabs.getByRole('button', { name: '关闭项目管理', exact: true }).click()
  await expect(tabs.getByRole('link')).toHaveCount(4)
  await expect(tabs.locator('a[aria-current=page]')).toHaveCount(1)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
})

async function tabToLogout(page) {
  await page.keyboard.press('Tab')
  await expect(page.getByRole('link', { name: '我的账号', exact: true })).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(page.getByRole('combobox', { name: '语言', exact: true })).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(page.getByRole('button', { name: '退出登录', exact: true })).toBeFocused()
}

test('011 R1 fallback failed logout restores focus and requires explicit recovery', async ({ page }) => {
  await page.addInitScript(() => { delete HTMLElement.prototype.popover })
  await context(page)
  let logouts = 0, business = 0
  await page.route('**/api/starter/auth/logout', route => ++logouts === 1 ? route.fulfill({ status: 503, json: { code: 503, error: { key: 'internal' } } }) : route.fulfill({ json: { code: 0 } }))
  await page.route('**/api/r1-business', route => { business++; return route.fulfill({ json: { code: 0 } }) })
  await page.goto('/#/starter/projects?tenant=alpha')
  const trigger = page.getByRole('button', { name: '账号 Alice', exact: true })
  await trigger.focus(); await page.keyboard.press('Enter'); await tabToLogout(page)
  await expect(page.getByRole('button', { name: '退出登录', exact: true })).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page.getByText('退出结果未知，已锁定操作，请重试退出。', { exact: true })).toBeVisible()
  await expect(page.locator('.account-panel')).toBeHidden()
  await expect(trigger).toBeFocused(); await expect(trigger).toHaveAttribute('aria-expanded', 'false')
  expect(logouts).toBe(1)
  expect(await page.evaluate(async () => { const { default: request } = await import('/src/api/starter/client.js'); try { await request({ url: '/r1-business', method: 'post' }); return 'accepted' } catch { return 'locked' } })).toBe('locked')
  expect(business).toBe(0); expect(logouts).toBe(1)
  // Continue from the restored focus; neither a click nor an automatic replay.
  await page.keyboard.press('Space'); await tabToLogout(page)
  await expect(page.getByRole('button', { name: '退出登录', exact: true })).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/#\/login/); expect(logouts).toBe(2)
})

test('011 R1 fallback mocked dirty cancellation retains input and returns account focus', async ({ page }, info) => {
  await page.addInitScript(() => { delete HTMLElement.prototype.popover })
  await context(page)
  let logouts = 0
  await page.route('**/api/starter/auth/logout', route => { logouts++; return route.fulfill({ json: { code: 0 } }) })
  await page.goto('/#/starter/projects?tenant=alpha')
  const draft = page.getByRole('searchbox', { name: '查找项目', exact: true })
  await draft.fill('R1 retained input')
  // Settle the search navigation before injecting the independent dirty-state seam.
  await expect.poll(() => page.evaluate(() => new URLSearchParams(location.hash.split('?')[1]).get('q'))).toBe('R1 retained input')
  // Explicit mocked dirty-state seam: normal business dialogs trap focus and
  // must not be bypassed to manufacture a production header interaction.
  await page.evaluate(async () => { const { application } = await import('/src/starter/context.js'); application.dirty = true })
  await info.attach('dirty-seam', { body: 'Mocked application dirty state with a real inline input; ordinary modal editor reachability is not claimed.', contentType: 'text/plain' })
  const before = page.url(), trigger = page.getByRole('button', { name: '账号 Alice', exact: true })
  await trigger.focus(); await page.keyboard.press('Enter'); await tabToLogout(page); await page.keyboard.press('Enter')
  const confirmation = page.getByRole('dialog', { name: '退出登录', exact: true })
  await expect(confirmation).toBeVisible()
  await confirmation.getByRole('button', { name: '取消', exact: true }).focus(); await page.keyboard.press('Enter')
  await expect(confirmation).toBeHidden(); await expect(trigger).toBeFocused()
  await expect(page.locator('.account-panel')).toBeHidden(); await expect(draft).toHaveValue('R1 retained input')
  expect(page.url()).toBe(before); expect(logouts).toBe(0)
  expect(await page.evaluate(async () => (await import('/src/starter/context.js')).application.dirty)).toBe(true)
  await page.keyboard.press('Space'); await tabToLogout(page)
  await expect(page.getByRole('button', { name: '退出登录', exact: true })).toBeFocused()
  await page.keyboard.press('Escape'); await expect(trigger).toBeFocused(); expect(logouts).toBe(0)
})

test('011 R1 native successful logout hands focus over before original authentication completes', async ({ page }) => {
  await context(page)
  let logout, logouts = 0
  await page.route('**/api/starter/auth/logout', route => { logout = route; logouts++ })
  await page.goto('/#/starter/projects?tenant=alpha')
  expect(await page.evaluate(() => Object.hasOwn(HTMLElement.prototype, 'popover'))).toBe(true)
  const trigger = page.getByRole('button', { name: '账号 Alice', exact: true })
  await trigger.focus(); await page.keyboard.press('Enter'); await tabToLogout(page)
  await expect(page.locator('.account-panel')).toHaveAttribute('popover', 'auto')
  await expect(page.getByRole('button', { name: '退出登录', exact: true })).toBeFocused()
  await page.keyboard.press('Enter'); await expect.poll(() => Boolean(logout)).toBe(true)
  await expect(trigger).toBeFocused(); await expect(page.locator('.account-panel')).toBeHidden(); expect(logouts).toBe(1)
  await logout.fulfill({ json: { code: 0 } })
  await expect(page).toHaveURL(/#\/login/); await expect(page.getByPlaceholder('请输入用户名')).toBeVisible(); expect(logouts).toBe(1)
})

for (const fallback of [false, true]) test(`011 R2 rapid ${fallback ? 'fallback' : 'native'} keyboard path from header tools into the account menu`, async ({ page }) => {
  await page.addInitScript(fallback => { localStorage.setItem('starter.locale', 'en-US'); if (fallback) delete HTMLElement.prototype.popover }, fallback)
  await context(page); await page.setViewportSize({ width: 320, height: 900 })
  await page.goto('/#/starter/projects?tenant=alpha')
  await expect(page.getByRole('heading', { name: 'Projects', exact: true })).toBeVisible()
  const trigger = page.getByRole('button', { name: 'Account Alice', exact: true })
  await page.getByRole('button', { name: 'Refresh permissions', exact: true }).focus()
  // Real rapid path: consecutive public Tab actions with no waits in between.
  for (let i = 0; i < 3; i++) await page.keyboard.press('Tab')
  await expect(trigger).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(trigger).toHaveAttribute('aria-expanded', 'true')
  await expect(page.locator('.account-panel')).toBeVisible()
  await page.keyboard.press('Tab')
  await expect(page.getByRole('link', { name: 'My account', exact: true })).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(page.getByRole('combobox', { name: 'Language', exact: true })).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(page.getByRole('button', { name: 'Sign out', exact: true })).toBeFocused()
  await page.keyboard.press('Escape'); await expect(trigger).toBeFocused()
  await expect(page.locator('.account-panel')).toBeHidden()
})
