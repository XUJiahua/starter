import { signOut, openAccount } from './helpers/account.js'
import { mkdir } from 'node:fs/promises'
import { test, expect } from '@playwright/test'
import { openPageTabs } from './helpers/shell.js'
import { translate } from '../src/starter/locales/messages.js'
const me = { account: { id: '11111111-1111-4111-8111-111111111111', displayName: 'Alice' }, authenticationMode: 'mixed', authentication: 'local' }
const effective = (tenantId, actions) => ({ kind: 'tenant', tenantId, displayName: tenantId, permissions: {}, actions })
const dataActions = Object.fromEntries(['projects', 'customers', 'attachments', 'workorders'].map((id) => [id, { read: 'own', create: 'own', update: 'own', delete: 'own' }]))
const caps = { format: 'starter-capabilities/v4', fingerprint: 'fixture-effective-actions', spaces: [effective('alpha', { ...dataActions, members: { read: 'tenant', manage: 'tenant' } }), effective('beta', dataActions)], enabledModules: ['projects', 'customers', 'attachments', 'members', 'workorders'] }
async function context(page) {
  await page.route('**/api/starter/me', (route) => route.fulfill({ json: { code: 0, data: me } }))
  await page.route('**/api/starter/capabilities', (route) => route.fulfill({ json: { code: 0, data: caps } }))
  await page.route('**/api/starter/tenants/**', (route) => route.fulfill({ json: { code: 0, data: [], meta: { limit: 20, offset: 0, hasMore: false } } }))
}
async function customerDraft(page) {
  await context(page)
  await page.goto('/#/starter/customers?tenant=alpha')
  await page.getByRole('button', { name: '新建客户' }).click()
  await page.getByRole('textbox', { name: '客户名称' }).fill('未保存客户')
}

for (const language of ['zh-CN', 'en-US']) test(`R1 ST1 captcha failures use safe localized messages in ${language}`, async ({ page }) => {
  await context(page)
  await page.addInitScript(language => localStorage.setItem('starter.locale', language), language)
  let authentication = 0
  let opened = false
  page.on('request', request => { if (/\/auth\/logout|\/base\/login/.test(request.url())) authentication++ })
  for (const failure of ['network', 'http', 'application', 'invalid-id', 'long-id']) {
    await page.unroute('**/api/base/captcha')
    const marker = `SYNTHETIC-CAPTCHA-DIAGNOSTIC-${failure}`
    const id = failure === 'invalid-id' ? 'invalid/id' : failure === 'long-id' ? 'a'.repeat(101) : 'captcha-reference-123'
    await page.route('**/api/base/captcha', route => failure === 'network' ? route.abort('failed') : route.fulfill({ status: failure === 'application' ? 200 : 500, headers: { 'x-request-id': id }, json: { code: 7, msg: marker } }))
    if (opened) await page.reload()
    else { await page.goto('/#/login'); opened = true }
    await expect(page.locator('html')).toHaveAttribute('lang', language)
    const safeId = !['network', 'invalid-id', 'long-id'].includes(failure)
    const message = translate(language, failure === 'network' ? 'login.verificationUnavailable' : 'error.internal') + (safeId ? ' ' + translate(language, 'error.reference', { id }) : '')
    await expect(page.getByRole('alert').filter({ hasText: message })).toBeVisible()
    await expect(page.getByText(translate(language, 'error.unknown'), { exact: true })).toHaveCount(0)
    await expect(page.getByText(marker, { exact: false })).toHaveCount(0)
    if (!safeId) await expect(page.getByText(id, { exact: false })).toHaveCount(0)
    if (failure === 'network') {
      await page.unroute('**/api/base/captcha')
      await page.route('**/api/base/captcha', route => route.fulfill({ json: { code: 0, data: { openCaptcha: false } } }))
      const ready = page.waitForResponse('**/api/base/captcha')
      await page.getByRole('button', { name: translate(language, 'common.retry'), exact: true }).click()
      expect((await ready).status()).toBe(200)
      await expect(page.getByRole('alert')).toHaveCount(0)
      await expect(page.locator('input[autocomplete="username"]')).toHaveValue('')
      await expect(page.locator('input[autocomplete="current-password"]')).toHaveValue('')
    }
  }
  expect(authentication).toBe(0)
})

test('R1 ST1 superseded and old-session captcha failures remain silent', async ({ page }) => {
  await context(page)
  let first, latest, calls = 0, authentication = 0
  page.on('request', request => { if (/\/auth\/logout|\/base\/login/.test(request.url())) authentication++ })
  await page.route('**/api/base/captcha', route => {
    if (++calls === 1) return route.fulfill({ json: { code: 0, data: { openCaptcha: true, captchaId: 'r1-synthetic', captchaLength: 6, picPath: 'data:image/svg+xml,<svg xmlns="http://www.w3.org/2000/svg" width="90" height="44"></svg>' } } })
    if (calls === 2) first = route
    else latest = route
  })
  await page.goto('/#/login')
  const image = page.getByRole('img', { name: '请输入验证码', exact: true })
  await expect(image).toBeVisible()
  await page.getByRole('button', { name: '更换验证码' }).press('Enter')
  await expect.poll(() => Boolean(first)).toBe(true)
  await image.click()
  await expect.poll(() => Boolean(latest)).toBe(true)
  await latest.fulfill({ json: { code: 0, data: { openCaptcha: false } } })
  await first.fulfill({ status: 500, json: { code: 7, msg: 'SYNTHETIC-SUPERSEDED-CAPTCHA' } })
  await expect(page.getByRole('alert')).toHaveCount(0)
  await page.reload()
  await expect.poll(() => calls).toBe(4)
  const pending = latest
  await page.evaluate(async () => { const { session } = await import('/src/starter/session/index.js'); await session.authenticate(async () => ({ token: 'r1-synthetic-replacement' })) })
  await pending.fulfill({ status: 500, headers: { 'new-token': 'r1-synthetic-obsolete' }, json: { code: 7, msg: 'SYNTHETIC-OLD-SESSION-CAPTCHA' } })
  await expect(page.getByRole('alert')).toHaveCount(0)
  expect(await page.evaluate(() => localStorage.getItem('token'))).toBe('r1-synthetic-replacement')
  expect(authentication).toBe(0)
})
test('one declaration supplies navigation, home, title and deep links without admin menus', async ({ page }) => {
  const admin = []; page.on('request', (req) => { if (new URL(req.url()).pathname.startsWith('/api/') && /getMenu|getUserInfo|asyncMenu|sysError/.test(req.url())) admin.push(req.url()) })
  await context(page); await page.goto('/#/starter?tenant=alpha')
  await expect(page.getByRole('main')).toHaveCount(1)
  await expect(page.getByRole('navigation').getByRole('link', { name: '客户管理' })).toBeVisible()
  await page.getByRole('main').getByRole('link', { name: '客户管理', exact: true }).click()
  await expect(page.getByRole('heading', { name: '客户管理' })).toBeVisible()
  await expect(page).toHaveTitle(/客户管理/)
  await page.reload(); await expect(page.getByRole('heading', { name: '客户管理' })).toBeVisible()
  await page.goto('/#/starter/unknown?tenant=alpha'); await expect(page.getByText('404：页面不存在')).toBeVisible()
  expect(admin).toEqual([])
})
test('tenant and same-route query navigation cancel atomically with dirty input', async ({ page }) => {
  await customerDraft(page)
  const original = page.url()
  const storage = await page.evaluate(() => ({ ...sessionStorage }))
  await page.evaluate(() => { window.location.hash = '/starter/customers?tenant=beta' })
  const confirmation = page.getByRole('dialog', { name: '离开页面', exact: true })
  await confirmation.getByRole('button', { name: '继续编辑', exact: true }).click()
  await expect(confirmation).toBeHidden()
  expect(page.url()).toBe(original)
  await expect(page.getByRole('textbox', { name: '客户名称' })).toHaveValue('未保存客户')
  expect(await page.evaluate(() => ({ ...sessionStorage }))).toEqual(storage)
  // A confirmed query change keeps the shared module mounted but discards its editor.
  await page.evaluate(() => { window.location.hash = '/starter/customers?tenant=alpha&q=confirmed' })
  await page.getByRole('dialog', { name: '离开页面', exact: true }).getByRole('button', { name: '离开', exact: true }).click()
  await expect(page.getByRole('dialog', { name: '新建客户', exact: true })).toBeHidden()
  await expect(page).toHaveURL(/q=confirmed$/)
  await page.goBack()
  await expect(page).toHaveURL(original)
  await expect(page.getByRole('dialog')).toHaveCount(0)
})
test('focus refresh retains dirty form and 503 preserves draft while locking submit', async ({ page }) => {
  await customerDraft(page)
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await expect(page.getByRole('textbox', { name: '客户名称' })).toHaveValue('未保存客户')
  await page.route('**/api/starter/capabilities', (route) => route.fulfill({ status: 503, json: { code: 503, msg: '身份服务暂不可用' } }))
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await expect(page.getByRole('textbox', { name: '客户名称' })).toHaveValue('未保存客户')
  await expect(page.getByRole('dialog').getByRole('alert').filter({ hasText: '上下文暂不可用' })).toBeVisible()
  expect(await page.getByRole('dialog').locator('form').evaluate((form) => form.inert)).toBe(true)
  let sent = false
  await page.route('**/api/should-not-send', route => { sent = true; return route.fulfill({ json: { code: 0 } }) })
  expect(await page.evaluate(async () => {
    const { default: request } = await import('/src/api/starter/client.js')
    try { await request({ url: '/should-not-send', method: 'post' }); return false } catch { return true }
  })).toBe(true)
  expect(sent).toBe(false)
  await page.route('**/api/starter/capabilities', route => route.fulfill({ json: { code: 0, data: caps } }))
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await expect.poll(() => page.getByRole('dialog').locator('form').evaluate(form => form.inert)).toBe(false)
  await expect(page.getByRole('textbox', { name: '客户名称' })).toHaveValue('未保存客户')
})
test('write-only projects create without issuing a list GET', async ({ page }) => {
  await context(page)
  await page.route('**/api/starter/capabilities', (route) => route.fulfill({ json: { code: 0, data: { ...caps, fingerprint: 'create-only', spaces: [effective('alpha', { projects: { create: 'own' } })] } } }))
  let lists = 0
  await page.route('**/api/starter/tenants/**', (route) => { if (route.request().method() === 'GET') lists++; return route.fulfill({ json: { code: 0, data: { id: 'created' } } }) })
  await page.goto('/#/starter/projects?tenant=alpha'); await page.getByRole('button', { name: '新建项目' }).click()
  await page.getByRole('dialog').getByRole('textbox').fill('只写创建')
  await page.getByRole('dialog').getByRole('button', { name: /OK|确定|确认|保存/ }).click()
  await expect(page.getByRole('dialog')).toBeHidden(); expect(lists).toBe(0)
  await expect(page.getByRole('status').filter({ hasText: '已新建项目“只写创建”。' })).toBeVisible()
})
for (const width of [1440, 1280, 390, 320]) test(`navigation reachable at ${width}px`, async ({ page }) => {
  await page.setViewportSize({ width, height: 900 }); await context(page); await page.goto('/#/starter?tenant=alpha')
  await expect(page.getByRole('heading', { name: '工作台', exact: true })).toBeVisible()
  await expect((await openAccount(page)).getByText('Alice', { exact: true })).toBeVisible()
  await page.keyboard.press('Escape')
  if (width < 800) {
    const button = page.getByRole('button', { name: '打开业务导航' })
    await button.click(); await expect(page.getByRole('dialog', { name: '业务导航' })).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(page.getByRole('dialog', { name: '业务导航', includeHidden: true })).toBeHidden()
    await expect(button).toBeFocused()
  } else {
    await expect(page.getByRole('navigation').getByRole('link', { name: '项目管理' })).toBeVisible()
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  await page.evaluate(() => document.fonts.ready)
  const directory = process.env.STARTER_UI_EVIDENCE_DIR
  if (directory) { await mkdir(directory, { recursive: true }); await page.screenshot({ path: `${directory}/application-${width}.png`, fullPage: true, animations: 'disabled' }) }
})

test('late old-view 401 invalidates the same session after tenant navigation', async ({ page }) => {
  await context(page)
  let delayed
  await page.route('**/api/starter/tenants/alpha/projects*', (route) => { delayed = route })
  await page.goto('/#/starter/projects?tenant=alpha')
  await expect.poll(() => Boolean(delayed)).toBe(true)
  await page.getByRole('combobox', { name: '当前空间' }).selectOption('beta')
  await expect(page).toHaveURL(/tenant=beta/)
  await delayed.fulfill({ status: 401, json: { code: 401, msg: 'expired' } })
  await expect(page).toHaveURL(/#\/login/)
})
test('old-session token and 401 cannot mutate replacement login', async ({ page }) => {
  await context(page); await page.goto('/#/starter?tenant=alpha')
  await expect((await openAccount(page)).getByText('Alice', { exact: true })).toBeVisible()
  await page.keyboard.press('Escape')
  let late
  await page.route('**/api/late-response', (route) => { late = route })
  await page.evaluate(async () => {
    const { default: request } = await import('/src/api/starter/client.js')
    window.pendingResponse = request({ url: '/late-response', method: 'get' }).then(() => 'accepted', (err) => err.stale ? 'stale' : 'error')
  })
  await expect.poll(() => Boolean(late)).toBe(true)
  await page.evaluate(async () => { const { session } = await import('/src/starter/session/index.js'); await session.authenticate(async () => ({ token: 'replacement-session' })) })
  await late.fulfill({ status: 401, headers: { 'new-token': 'obsolete-token' }, json: { code: 401 } })
  expect(await page.evaluate(() => window.pendingResponse)).toBe('stale')
  expect(await page.evaluate(() => localStorage.getItem('token'))).toBe('replacement-session')
  await expect(page).toHaveURL(/#\/starter/)
})
test('A B A rejects first A payload even with identical tenant string', async ({ page }) => {
  await context(page); let first; let count = 0
  await page.route('**/api/starter/tenants/alpha/projects*', (route) => {
    if (++count === 1) { first = route; return }
    return route.fulfill({ json: { code: 0, data: [{ id: '00000000-0000-0000-0000-000000000001', title: '最新A', ownerId: `gva:${me.account.id}`, tenantId: 'alpha', version: 1 }], meta: { limit: 20, offset: 0, hasMore: false } } })
  })
  await page.goto('/#/starter/projects?tenant=alpha'); await expect.poll(() => Boolean(first)).toBe(true)
  for (const tenant of ['beta', 'alpha']) {
    await page.getByRole('combobox', { name: '当前空间' }).selectOption(tenant)
    await expect(page).toHaveURL(new RegExp(`tenant=${tenant}`))
    await page.getByRole('navigation', { name: '业务导航', exact: true }).getByRole('link', { name: '项目管理', exact: true }).click()
  }
  await expect(page.getByRole('cell', { name: '最新A', exact: true })).toBeVisible()
  await first.fulfill({ json: { code: 0, data: [{ title: '过时A', ownerId: `gva:${me.account.id}`, tenantId: 'alpha', version: 1 }] } })
  await expect(page.getByRole('cell', { name: '最新A', exact: true })).toBeVisible()
  await expect(page.getByText('过时A')).toHaveCount(0)
})

test('320px with 200 percent text and dark theme retains task access', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 900 }); await context(page); await page.goto('/#/starter?tenant=alpha')
  // Historical CSS stress case; native Firefox textZoom is verified separately.
  await page.evaluate(() => { document.documentElement.style.fontSize = '200%' })
  await page.getByRole('button', { name: '切换主题：使用深色' }).click()
  await expect(page.locator('html')).toHaveClass(/dark/)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  await page.getByRole('button', { name: '打开业务导航' }).click()
  await expect(page.getByRole('dialog', { name: '业务导航' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog', { name: '业务导航', includeHidden: true })).toBeHidden()
  await expect(page.getByRole('button', { name: '打开业务导航' })).toBeFocused()
})

async function closeCustomerTab(page) {
  // The tabs bar is optional. Exercise its exported action with the same data.
  if (openPageTabs) return page.getByRole('button', { name: '关闭客户管理', exact: true }).click()
  await page.evaluate(async () => {
    const { default: router } = await import('/src/router/index.js')
    const { application } = await import('/src/starter/context.js')
    const { closeApplicationTab } = await import('/src/starter/navigation.js')
    await closeApplicationTab(router, application.tabs.find((t) => t.fullPath === router.currentRoute.value.fullPath))
  })
}

async function pendingLink(page) {
  await context(page)
  await page.route('**/api/starter/me', route => route.fulfill({ json: { code: 0, data: { ...me, identities: [], username: 'alice' } } }))
  const configured = { ...caps, enabledModules: [...caps.enabledModules, 'identity'] }
  await page.route('**/api/starter/capabilities', route => route.fulfill({ json: { code: 0, data: configured } }))
  await page.route('**/api/starter/auth/providers', route => route.fulfill({ json: { code: 0, data: { providers: [{ id: 'company', name: '企业' }] } } }))
  const calls = []
  await page.route('**/api/starter/account/external-login/complete', route => { calls.push(route) })
  await page.goto('/#/starter/account?tenant=alpha&link=ready')
  await expect.poll(() => calls.length).toBe(1)
  return { calls, configured }
}

test('E+ remounting an unfinished link locks account changes without repeating completion', async ({ page }) => {
  const { calls, configured } = await pendingLink(page)
  configured.fingerprint = 'roles-changed'
  await page.getByRole('button', { name: '刷新权限', exact: true }).click()
  const locked = async () => {
    await expect(page.getByText(/关联结果未知/)).toBeVisible()
    for (const name of ['修改密码', '添加外部登录']) await expect(page.getByRole('button', { name, exact: true })).toBeDisabled()
    await expect(page.getByRole('main').getByRole('button', { name: '退出登录', exact: true })).toBeEnabled()
    expect(calls).toHaveLength(1)
  }
  await locked()
  await calls[0].fulfill({ status: 503, json: { code: 503 } })
  await expect(page).not.toHaveURL(/link=ready/)
  await locked()
  await page.reload()
  await locked()
})

test('E+ closing another tab cannot reopen a link callback in progress', async ({ page }) => {
  const { calls } = await pendingLink(page)
  await page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '客户管理' }).click()
  await expect(page.getByRole('button', { name: '新建客户' })).toBeVisible()
  await closeCustomerTab(page)
  await expect(page).toHaveURL(/starter\/account\?tenant=alpha$/)
  await expect(page.getByRole('heading', { name: '我的账号' })).toBeVisible()
  await calls[0].fulfill({ status: 503, json: { code: 503 } })
  await page.reload()
  await expect(page.getByRole('button', { name: '修改密码', exact: true })).toBeEnabled()
  expect(calls).toHaveLength(1)
})

test('E+ an in-flight link can close its active account tab without returning', async ({ page }) => {
  const { calls } = await pendingLink(page)
  const tabs = page.getByRole('navigation', { name: '已打开页面' })
  if (openPageTabs) {
    const account = tabs.getByRole('link', { name: '我的账号', exact: true })
    await expect(account).toHaveAttribute('aria-current', 'page')
    await expect(account).toHaveAttribute('href', /starter\/account\?tenant=alpha$/)
    await tabs.getByRole('button', { name: '关闭我的账号', exact: true }).click()
  } else {
    await page.evaluate(async () => {
      const { default: router } = await import('/src/router/index.js')
      const { application } = await import('/src/starter/context.js')
      const { closeApplicationTab } = await import('/src/starter/navigation.js')
      await closeApplicationTab(router, application.tabs.find(tab => tab.fullPath.startsWith('/starter/account')))
    })
  }
  await expect(page).toHaveURL(/starter\?tenant=alpha$/)
  const done = page.waitForResponse('**/account/external-login/complete')
  await calls[0].fulfill({ json: { code: 0 } })
  await done
  await expect(page.getByRole('heading', { name: '工作台', exact: true })).toBeVisible()
  await expect(tabs).toHaveCount(0)
  expect(calls).toHaveLength(1)
})

test('browser Back and closing current tab keep dirty navigation atomic', async ({ page }) => {
  await context(page); await page.goto('/#/starter/projects?tenant=alpha')
  await page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '客户管理' }).click()
  await page.getByRole('button', { name: '新建客户' }).click()
  await page.getByRole('textbox', { name: '客户名称' }).fill('历史导航草稿')
  const committed = page.url()
  await page.evaluate(() => history.back())
  await page.getByRole('button', { name: '继续编辑' }).click()
  await expect(page).toHaveURL(committed)
  await expect(page.getByRole('button', { name: '继续编辑' })).toBeHidden()
  await expect(page.getByRole('textbox', { name: '客户名称' })).toHaveValue('历史导航草稿')
  // Dialog modality intentionally prevents pointer access to background tabs.
  // Exercise the same exported tab action without bypassing its guard.
  await page.evaluate(async () => {
    const { default: router } = await import('/src/router/index.js')
    const { application } = await import('/src/starter/context.js')
    const { closeApplicationTab } = await import('/src/starter/navigation.js')
    window.closeAttempt = closeApplicationTab(router, application.tabs.find((t) => t.fullPath === router.currentRoute.value.fullPath))
  })
  await page.getByRole('button', { name: '继续编辑' }).click()
  await page.evaluate(() => window.closeAttempt)
  await expect(page).toHaveURL(committed)
  if (openPageTabs) await expect(page.getByRole('navigation', { name: '已打开页面' }).getByRole('link', { name: '客户管理' })).toHaveCount(1)
  await page.getByRole('dialog', { name: '新建客户' }).getByRole('button', { name: '取消', exact: true }).click()
  // Cancelling a dirty editor asks before discarding the draft.
  await page.getByRole('dialog').filter({ has: page.getByRole('button', { name: '继续编辑', exact: true }) }).getByRole('button', { name: '离开', exact: true }).click()
  await closeCustomerTab(page)
  await expect(page).toHaveURL(/starter\/projects/)
  if (openPageTabs) await expect(page.getByRole('navigation', { name: '已打开页面' }).getByRole('link', { name: '客户管理' })).toHaveCount(0)
  else await expect(page.getByRole('navigation', { name: '已打开页面' })).toHaveCount(0)
})

test('confirmed role reduction removes draft with unchanged membership; management grants no projects', async ({ page }) => {
  await customerDraft(page)
  await page.route('**/api/starter/capabilities', (route) => route.fulfill({ json: { code: 0, data: { ...caps, fingerprint: 'roles-revoked-membership-unchanged', spaces: [effective('alpha', { members: { read: 'tenant', manage: 'tenant' } })] } } }))
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await expect(page.getByRole('dialog', { name: '新建客户' })).toBeHidden()
  await expect(page.getByText('403：没有此租户的页面访问权限')).toBeVisible()
  await expect(page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '项目管理' })).toHaveCount(0)
  await page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '成员管理' }).click()
  await expect(page.getByRole('heading', { name: '成员', exact: true })).toBeVisible()
})

test('ambiguous mutation response preserves input without automatic replay', async ({ page }) => {
  await customerDraft(page); let mutations = 0
  await page.route('**/api/starter/tenants/alpha/customers', (route) => {
    if (route.request().method() === 'POST') { mutations++; return route.abort('failed') }
    return route.fulfill({ json: { code: 0, data: [], meta: { limit: 20, offset: 0, hasMore: false } } })
  })
  await page.getByRole('dialog').getByRole('button', { name: '保存', exact: true }).click()
  await expect(page.getByRole('textbox', { name: '客户名称' })).toHaveValue('未保存客户')
  await expect(page.getByRole('dialog').getByRole('button', { name: '保存', exact: true })).toBeDisabled()
  await expect(page.getByText('请求结果未知，请刷新确认；系统不会自动重试写入。')).toBeVisible()
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await expect(page.getByRole('dialog').getByRole('button', { name: '保存', exact: true })).toBeDisabled()
  await page.getByRole('dialog').locator('form').evaluate(form => form.requestSubmit())
  expect(mutations).toBe(1)
})

test('delayed logout completes before replacement password or SSO authentication', async ({ page }) => {
  await context(page)
  await page.route('**/api/starter/auth/providers', (route) => route.fulfill({ json: { code: 0, data: { mode: 'mixed', allowLocalPasswordLogin: true, providers: [{ id: 'company', name: '企业', loginUrl: '/unexpected-sso' }] } } }))
  let logout; const calls = []
  await page.route('**/api/starter/auth/logout', (route) => { calls.push('logout-start'); logout = route })
  await page.route('**/api/base/login', (route) => { calls.push('password-login'); return route.fulfill({ json: { code: 0, data: { token: 'replacement' } } }) })
  await page.goto('/#/login')
  await page.getByPlaceholder('请输入用户名').fill('alice')
  await page.getByPlaceholder('请输入密码', { exact: true }).fill('password')
  await page.getByRole('button', { name: /^登\s*录$/ }).click()
  await expect.poll(() => Boolean(logout)).toBe(true)
  await page.getByRole('button', { name: '使用 企业 登录' }).click()
  expect(calls).toEqual(['logout-start'])
  await expect(page).toHaveURL(/#\/login/)
  await logout.fulfill({ json: { code: 0, data: {} } })
  await expect(page).toHaveURL(/#\/starter/)
  expect(calls).toEqual(['logout-start', 'password-login'])
})

test('failed logout locks business requests until explicit successful retry', async ({ page }) => {
  await context(page); await page.goto('/#/starter/projects?tenant=alpha')
  let attempts = 0
  await page.route('**/api/starter/auth/logout', (route) => {
    expect(route.request().headers()['if-account-match']).toBe('local:gva:' + me.account.id)
    return ++attempts === 1 ? route.abort('failed') : route.fulfill({ json: { code: 0 } })
  })
  await signOut(page)
  await expect(page.getByText('退出结果未知，已锁定操作，请重试退出。')).toBeVisible()
  let business = 0
  await page.route('**/api/should-not-run', (route) => { business++; return route.fulfill({ json: { code: 0 } }) })
  const result = await page.evaluate(async () => {
    const { default: request } = await import('/src/api/starter/client.js')
    try { await request({ url: '/should-not-run', method: 'post' }); return 'accepted' } catch { return 'locked' }
  })
  expect(result).toBe('locked'); expect(business).toBe(0)
  await signOut(page)
  await expect(page).toHaveURL(/#\/login/)
})

test('old bootstrap promise cannot overwrite a replacement login context', async ({ page }) => {
  await context(page); let oldMe
  await page.route('**/api/starter/me', (route) => { oldMe = route })
  await page.goto('/#/starter?tenant=alpha')
  await expect.poll(() => Boolean(oldMe)).toBe(true)
  await page.route('**/api/starter/me', (route) => route.fulfill({ json: { code: 0, data: me } }))
  await page.evaluate(async () => {
    const { session } = await import('/src/starter/session/index.js')
    const { clearContext } = await import('/src/starter/context.js')
    const { default: router } = await import('/src/router/index.js')
    await session.authenticate(async () => ({ token: 'new-login' }))
    clearContext(); await router.push('/starter/projects?tenant=alpha')
  })
  await expect(page.getByRole('heading', { name: '项目管理' })).toBeVisible()
  await oldMe.fulfill({ json: { code: 0, data: { ...me, account: { id: '22222222-2222-4222-8222-222222222222', displayName: 'obsolete-account' } } } })
  await expect((await openAccount(page)).getByText('Alice', { exact: true })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByText(/obsolete-account/)).toHaveCount(0)
  expect(await page.evaluate(() => localStorage.getItem('token'))).toBe('new-login')
})

test('record editor keeps footer focus while opening at 320px', async ({ page }) => {
  await context(page)
  await page.setViewportSize({ width: 320, height: 1000 })
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  await page.goto('/#/starter/projects?tenant=alpha')
  // Move focus during entry, independently of how quickly the driver issues its next command.
  await page.evaluate(() => {
    document.addEventListener('transitionrun', function enter({ target }) {
      if (!target.matches('.starter-record-editor')) return
      document.removeEventListener('transitionrun', enter)
      Array.from(target.querySelectorAll('button')).find(button => button.textContent.trim() === '保存').focus()
    })
  })
  await page.getByRole('button', { name: '新建项目' }).press('Enter')
  const dialog = page.getByRole('dialog')
  const save = dialog.getByRole('button', { name: '保存' })
  await expect(save).toBeFocused()
  await dialog.evaluate(async drawer => {
    await Promise.allSettled([drawer, drawer.parentElement].flatMap(el => el.getAnimations().map(animation => animation.finished)))
    await new Promise(resolve => requestAnimationFrame(resolve))
  })
  await expect(save).toBeFocused()
  await page.keyboard.press('Shift+Tab')
  await expect(dialog.getByRole('button', { name: '取消' })).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(save).toBeFocused()
})

test('320px business form remains usable with 200 percent text', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 1000 }); await context(page); await page.goto('/#/starter/projects?tenant=alpha')
  await page.evaluate(() => { document.documentElement.style.fontSize = '200%' })
  await page.getByRole('button', { name: '新建项目' }).click()
  await page.getByRole('dialog').getByRole('textbox', { name: '项目名称' }).fill('移动端项目')
  await page.getByRole('dialog').getByRole('button', { name: '保存' }).click()
  await expect(page.getByRole('dialog')).toBeHidden()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
})

test('foreign tenant notice names the opened space, closes to the main region and clears on navigation', async ({ page }) => {
  await context(page)
  await page.goto('/#/starter/projects?tenant=alpha')
  await expect(page.getByRole('combobox', { name: '当前空间', exact: true })).toHaveValue('alpha')
  await page.evaluate(() => { window.location.hash = '/starter/projects?tenant=foreign' })
  await expect(page).toHaveURL(/[?&]tenant=alpha(&|$)/)
  const notice = page.getByRole('status').filter({ hasText: '链接中的租户“foreign”不在你可进入的空间中' })
  await expect(notice).toContainText('已改为打开：alpha。')
  await notice.getByRole('button').click()
  await expect(notice).toHaveCount(0)
  await expect(page.locator('#starter-main')).toBeFocused()
  await page.evaluate(() => { window.location.hash = '/starter/projects?tenant=foreign' })
  await expect(notice).toBeVisible()
  await page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '客户管理', exact: true }).click()
  await expect(page).toHaveURL(/#\/starter\/customers/)
  await expect(notice).toHaveCount(0)
})
test('a cancelled foreign-tenant navigation leaves no notice for the next navigation', async ({ page }) => {
  await customerDraft(page)
  await page.evaluate(() => { window.location.hash = '/starter/projects?tenant=foreign' })
  const confirmation = page.getByRole('dialog', { name: '离开页面', exact: true })
  await confirmation.getByRole('button', { name: '继续编辑', exact: true }).click()
  await expect(confirmation).toBeHidden()
  await expect(page.getByRole('textbox', { name: '客户名称' })).toHaveValue('未保存客户')
  await page.evaluate(() => { window.location.hash = '/starter/projects?tenant=alpha' })
  await page.getByRole('dialog', { name: '离开页面', exact: true }).getByRole('button', { name: '离开', exact: true }).click()
  await expect(page).toHaveURL(/#\/starter\/projects\?tenant=alpha$/)
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.getByText('不在你可进入的空间中')).toHaveCount(0)
})
test('foreign URL tenant hint is canonicalized without a foreign data request', async ({ page }) => {
  await context(page); const requests = []
  page.on('request', (request) => { if (request.url().includes('/api/starter/tenants/')) requests.push(request.url()) })
  await page.goto('/#/starter/projects?tenant=foreign')
  await expect(page).not.toHaveURL(/tenant=foreign/)
  await expect(page.getByRole('combobox', { name: '当前空间', exact: true })).toHaveValue('')
  await expect(page.getByText('403：没有此租户的页面访问权限')).toBeVisible()
  // The notice matches what actually opened: no fallback tenant, so none is named.
  const notice = page.getByRole('status').filter({ hasText: '链接中的租户“foreign”不在你可进入的空间中' })
  await expect(notice).toContainText('没有打开任何租户。请在顶栏“当前空间”选择要进入的租户。')
  expect(requests).toEqual([])
  await page.getByRole('combobox', { name: '当前空间', exact: true }).selectOption('alpha')
  await expect(page).toHaveURL(/[?&]tenant=alpha(&|$)/)
  await expect(notice).toHaveCount(0)
  await page.getByRole('navigation', { name: '业务导航' }).getByRole('link', { name: '项目管理', exact: true }).click()
  await expect(page).toHaveURL(/[?&]tenant=alpha(&|$)/)
  await expect.poll(() => requests.some(url => url.includes('/tenants/alpha/projects'))).toBe(true)
  expect(requests.some((url) => url.includes('/tenants/foreign/'))).toBe(false)
})

test('incompatible capabilities never commit a partial application context', async ({ page }) => {
  await context(page); let dataRequests = 0
  page.on('request', (request) => { if (request.url().includes('/api/starter/tenants/')) dataRequests++ })
  await page.route('**/api/starter/capabilities', (route) => route.fulfill({ json: { code: 0, data: { ...caps, enabledModules: [{ id: 'projects' }] } } }))
  await page.goto('/#/starter/projects?tenant=alpha')
  await expect(page.getByText('应用上下文版本不兼容', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: '新建项目' })).toHaveCount(0)
  expect(dataRequests).toBe(0)
})

test('forced session invalidation dismisses an outstanding dirty confirmation', async ({ page }) => {
  await customerDraft(page)
  await page.evaluate(() => { window.location.hash = '/starter/projects?tenant=beta' })
  await expect(page.getByRole('dialog', { name: '离开页面', exact: true })).toBeVisible()
  await page.route('**/api/force-expire', (route) => route.fulfill({ status: 401, json: { code: 401 } }))
  await page.evaluate(async () => {
    const { default: request } = await import('/src/api/starter/client.js')
    try { await request({ url: '/force-expire', method: 'get' }) } catch { /* Expected confirmed401. */ }
  })
  await expect(page).toHaveURL(/#\/login/)
  await expect(page.getByRole('dialog', { name: '离开页面', exact: true })).toBeHidden()
})

test('known logout stays committed when a replacement password is rejected', async ({ page }) => {
  await context(page); await page.addInitScript(() => localStorage.setItem('token', 'old-local'))
  const logoutHeaders = []; let logins = 0
  await page.route('**/api/starter/auth/logout', async (route) => { logoutHeaders.push(await route.request().headerValue('x-token') || ''); await route.fulfill({ json: { code: 0 } }) })
  await page.route('**/api/base/login', (route) => route.fulfill({ json: ++logins === 1 ? { code: 7, msg: 'bad password' } : { code: 0, data: { token: 'replacement-local' } } }))
  await page.goto('/#/login')
  await page.getByPlaceholder('请输入用户名').fill('alice')
  await page.getByPlaceholder('请输入密码', { exact: true }).fill('password')
  await page.getByRole('button', { name: /^登\s*录$/ }).click()
  // One inline alert next to the form; the verification code is only named when the form shows one.
  const loginAlert = page.locator('#login-error')
  await expect(loginAlert).toHaveText(/^用户名(、密码或验证码|或密码)不正确，请检查后重试。$/)
  await expect(page.locator('.el-message')).toHaveCount(0)
  expect(await page.evaluate(() => localStorage.getItem('token') || '')).toBe('')
  await page.getByRole('button', { name: /^登\s*录$/ }).click()
  await expect(page).toHaveURL(/#\/starter/)
  expect(logoutHeaders).toEqual(['old-local', ''])
  expect(await page.evaluate(() => localStorage.getItem('token'))).toBe('replacement-local')
})

test('leaving a confirmed-action view cannot start its old mutation', async ({ page }) => {
  await context(page); let deletes = 0
  await page.route('**/api/starter/tenants/**', (route) => {
    if (route.request().method() === 'DELETE') deletes++
    return route.fulfill({ json: { code: 0, data: [{ id: '00000000-0000-0000-0000-000000000002', title: '旧视图项目', ownerId: `gva:${me.account.id}`, tenantId: 'alpha', version: 1 }], meta: { limit: 20, offset: 0, hasMore: false } } })
  })
  await page.goto('/#/starter/projects?tenant=alpha')
  await page.getByRole('button', { name: '“旧视图项目”的更多操作', exact: true }).click()
  await page.getByRole('menuitem', { name: '删除', exact: true }).filter({ visible: true }).click()
  await expect(page.getByRole('dialog', { name: '删除项目', exact: true })).toBeVisible()
  await page.evaluate(() => { window.location.hash = '/starter?tenant=beta' })
  await expect(page).toHaveURL(/starter\?tenant=beta/)
  await expect(page.getByRole('dialog', { name: '删除项目', exact: true })).toBeHidden()
  expect(deletes).toBe(0)
})

test('late captcha success and token header do not affect the replacement session', async ({ page }) => {
  await context(page); let captcha; const errors = []; const admin = []
  page.on('pageerror', (error) => errors.push(error.message))
  page.on('request', (request) => { if (new URL(request.url()).pathname.startsWith('/api/sysError/')) admin.push(request.url()) })
  await page.route('**/api/base/captcha', (route) => { captcha = route })
  await page.route('**/api/starter/auth/logout', (route) => route.fulfill({ json: { code: 0 } }))
  await page.route('**/api/base/login', (route) => route.fulfill({ json: { code: 0, data: { token: 'latest-login' } } }))
  await page.goto('/#/login')
  await expect.poll(() => Boolean(captcha)).toBe(true)
  await page.getByPlaceholder('请输入用户名').fill('alice')
  await page.getByPlaceholder('请输入密码', { exact: true }).fill('password')
  await page.getByRole('button', { name: /^登\s*录$/ }).click()
  await expect(page).toHaveURL(/#\/starter/)
  await captcha.fulfill({ headers: { 'new-token': 'obsolete-captcha-token' }, json: { code: 0, data: { openCaptcha: true, captchaId: 'obsolete' } } })
  await expect((await openAccount(page)).getByText('Alice', { exact: true })).toBeVisible()
  await page.keyboard.press('Escape')
  expect(await page.evaluate(() => localStorage.getItem('token'))).toBe('latest-login')
  expect(errors).toEqual([]); expect(admin).toEqual([])
})

for (const failure of ['logout', 'password']) test(`login UI recovers unknown ${failure} without replay or concurrent authentication`, async ({ page }) => {
  await context(page)
  await page.route('**/api/base/captcha', (route) => route.fulfill({ json: { code: 0, data: { openCaptcha: false } } }))
  await page.route('**/api/starter/auth/providers', (route) => route.fulfill({ json: { code: 0, data: { mode: 'mixed', allowLocalPasswordLogin: true, providers: [{ id: 'company', name: '企业', loginUrl: '/recovery-sso' }] } } }))
  const calls = []; let logouts = 0; let passwords = 0; let recovery
  await page.route('**/api/starter/auth/logout', (route) => {
    calls.push(`logout-${++logouts}`)
    if (logouts === 1 && failure === 'logout') return route.abort('failed')
    if (logouts === 2) return failure === 'logout' ? route.abort('failed') : route.fulfill({ status: 503, json: { code: 503, msg: '退出服务暂不可用' } })
    if (logouts === 3) { recovery = route; return }
    return route.fulfill({ json: { code: 0 } })
  })
  await page.route('**/api/base/login', (route) => {
    calls.push(`password-${++passwords}`)
    return failure === 'password' && passwords === 1 ? route.abort('failed') : route.fulfill({ json: { code: 0, data: { token: 'explicit-replacement' } } })
  })
  await page.route('**/recovery-sso', (route) => { calls.push('sso-redirect'); return route.fulfill({ contentType: 'text/html', body: '<h1>SSO handoff</h1>' }) })
  await page.goto('/#/login')
  await page.getByPlaceholder('请输入用户名').fill('alice')
  const password = page.getByPlaceholder('请输入密码', { exact: true })
  await password.fill('password')
  const login = page.getByRole('button', { name: /^登\s*录$/ })
  const sso = page.getByRole('button', { name: '使用 企业 登录' })
  const retry = page.getByRole('button', { name: '重试结束会话', exact: true })
  await login.click()
  await expect(retry).toBeVisible()
  await expect(page.getByRole('alert').filter({ hasText: '认证变更结果未知' })).toBeVisible()
  await expect(login).toBeDisabled(); await expect(sso).toBeDisabled()
  const initial = failure === 'logout' ? ['logout-1'] : ['logout-1', 'password-1']
  expect(calls).toEqual(initial)

  // Recovery failure stays locked for both a lost response and a known HTTP refusal.
  await retry.click()
  await expect(page.getByText(failure === 'logout' ? '请求结果未知，请刷新确认；系统不会自动重试写入。' : '服务暂不可用，请稍后重试读取。输入已保留。', { exact: true }).last()).toBeVisible()
  await expect(retry).toBeEnabled()
  await expect(login).toBeDisabled(); await expect(sso).toBeDisabled()
  expect(calls).toEqual([...initial, 'logout-2'])

  await retry.click()
  await expect.poll(() => Boolean(recovery)).toBe(true)
  await expect(retry).toBeDisabled()
  await expect(login).toBeDisabled(); await expect(sso).toBeDisabled()
  await password.press('Enter')
  expect(calls).toEqual([...initial, 'logout-2', 'logout-3'])
  await recovery.fulfill({ json: { code: 0 } })
  await expect(page.getByRole('status').filter({ hasText: '已结束先前会话，请重新选择登录方式。' })).toBeVisible()
  await expect(retry).toHaveCount(0)
  await expect(page.locator('#login-error')).toHaveCount(0)
  await expect(login).toBeEnabled(); await expect(sso).toBeEnabled()
  expect(calls).toEqual([...initial, 'logout-2', 'logout-3'])

  if (failure === 'logout') {
    await login.click()
    await expect(page).toHaveURL(/#\/starter/)
    expect(calls).toEqual([...initial, 'logout-2', 'logout-3', 'logout-4', 'password-1'])
  } else {
    await sso.click()
    await expect(page).toHaveURL(/\/recovery-sso$/)
    expect(calls).toEqual([...initial, 'logout-2', 'logout-3', 'logout-4', 'sso-redirect'])
  }
})

test('late detail responses respect drawer navigation focus', async ({ page }) => {
  await context(page)
  const id = '11111111-1111-4111-8111-111111111111'
  const pending = Promise.withResolvers()
  await page.route('**/api/starter/tenants/alpha/customers/' + id, route => pending.resolve(route))
  await page.goto('/#/starter/customers?tenant=alpha')
  await page.getByRole('button', { name: '表格', exact: true }).click()
  await page.goto('/#/starter/customers/' + id + '?tenant=alpha')
  const held = await pending.promise
  const drawer = page.getByRole('dialog')
  await expect(drawer.getByRole('heading')).toBeFocused()
  const close = drawer.getByRole('button', { name: '关闭详情' })
  await close.focus()
  await expect(close).toBeFocused()
  const data = { id, tenantId: 'alpha', ownerId: me.account.id, name: 'Delayed customer', phone: '', version: 1 }
  await held.fulfill({ json: { code: 0, data } })
  await expect(drawer.getByRole('heading', { name: data.name })).toBeVisible()
  await expect(close).toBeFocused()
})

test('returning from a pending detail keeps the shared list usable', async ({ page }) => {
  await context(page)
  const id = '11111111-1111-4111-8111-111111111111'
  let held
  await page.route('**/api/starter/tenants/alpha/customers/' + id, route => { held = route })
  await page.goto('/#/starter/customers/' + id + '?tenant=alpha')
  await expect.poll(() => Boolean(held)).toBe(true)
  await page.getByRole('button', { name: '关闭详情', exact: true }).click()
  await held.fulfill({ status: 404, json: { code: 7, error: { key: 'not_found' } } })
  await expect(page.getByRole('button', { name: '新建客户', exact: true })).toBeEnabled()
  await expect(page.getByRole('button', { name: '刷新数据', exact: true })).toBeEnabled()
})

test('E+ late account refusals cannot expire another view or a replacement login', async ({ page }) => {
  await context(page)
  await page.goto('/#/starter/projects?tenant=alpha')
  await expect(page.getByRole('heading', { name: '项目管理' })).toBeVisible()
  const refusal = { status: 412, json: { code: 412, error: { key: 'account_changed' } } }
  for (const replaceLogin of [false, true]) {
    const waiting = Promise.withResolvers()
    await page.route('**/api/starter/tenants/alpha/customers/*', route => waiting.resolve(route), { times: 1 })
    const result = page.evaluate(async () => {
      const { default: request } = await import('/src/api/starter/client.js')
      try { await request({ url: '/starter/tenants/alpha/customers/11111111-1111-4111-8111-111111111111' }) }
      catch (err) { return err.stale }
      return false
    })
    const request = await waiting.promise
    expect(request.request().headers()['if-account-match']).toBe('local:gva:' + me.account.id)
    await page.evaluate(async replace => {
      const { session } = await import('/src/starter/session/index.js')
      if (!replace) return session.changeView()
      const { clearContext, refreshContext } = await import('/src/starter/context.js')
      await session.authenticate(async () => ({ token: 'replacement' }))
      clearContext()
      await refreshContext()
    }, replaceLogin)
    await request.fulfill(refusal)
    expect(await result).toBe(true)
    await expect(page.getByRole('heading', { name: '项目管理' })).toBeVisible()
  }
  // A change in actual authentication method also invalidates an old
  // workspace, even if the two credentials happen to share one account ID.
  await page.route('**/api/starter/me', route => route.fulfill({ json: { code: 0, data: { ...me, authentication: 'oidc' } } }))
  await page.getByRole('button', { name: '刷新权限', exact: true }).click()
  await expect(page).toHaveURL(/#\/login/)
  await expect(page.getByRole('alert').filter({ hasText: '账号或登录方式已变化' })).toBeVisible()
  expect(await page.evaluate(() => localStorage.getItem('token'))).toBe('replacement')
})

test('confirmed identity pins bootstrap, governance, projects and binary requests', async ({ page }) => {
  await context(page)
  const held = Promise.withResolvers()
  const requests = []
  page.on('request', req => {
    if (new URL(req.url()).pathname.startsWith('/api/starter/')) requests.push(req)
  })
  await page.route('**/api/starter/me', route => held.resolve(route), { times: 1 })
  await page.goto('/#/starter/projects?tenant=alpha')
  const initial = await held.promise
  expect(initial.request().headers()['if-account-match']).toBeUndefined()
  expect(requests.some(req => req.url().endsWith('/capabilities'))).toBe(false)
  await initial.fulfill({ json: { code: 0, data: me } })
  await expect(page.getByRole('heading', { name: '项目管理' })).toBeVisible()
  await page.route('**/api/starter/platform/accounts', route => route.fulfill({ json: { code: 0, data: [] } }))
  await page.route('**/api/starter/tenants/alpha/attachments/*/content', route => route.fulfill({ status: 412, json: { code: 412, error: { key: 'account_changed' } } }))
  const result = await page.evaluate(async () => {
    const { default: request } = await import('/src/api/starter/client.js')
    await request({ url: '/starter/platform/accounts' })
    try { await request({ url: '/starter/tenants/alpha/attachments/11111111-1111-4111-8111-111111111111/content', responseType: 'blob' }) }
    catch (err) { return err.code }
    return 'accepted'
  })
  expect(result).toBe('account_changed')
  await expect(page).toHaveURL(/#\/login/)
  for (const path of ['/capabilities', '/tenants/alpha/projects', '/platform/accounts', '/content']) {
    const matching = requests.filter(req => new URL(req.url()).pathname.endsWith(path))
    expect(matching.length).toBeGreaterThan(0)
    for (const req of matching) expect(req.headers()['if-account-match']).toBe('local:gva:' + me.account.id)
  }
})
