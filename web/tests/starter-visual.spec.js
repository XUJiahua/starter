import { openAccount, chooseLanguage } from './helpers/account.js'
import { openPageTabs } from './helpers/shell.js'
// Product presentation acceptance on the real embedded artifact, separate from 28+14.
import { test, expect } from '@playwright/test'
import { readFileSync } from 'node:fs'
const personas = JSON.parse(readFileSync(process.env.STARTER_E2E_PERSONAS, 'utf8'))
const target = JSON.parse(readFileSync(process.env.STARTER_E2E_TARGET, 'utf8'))
const application = JSON.parse(readFileSync(new URL('../application.json', import.meta.url), 'utf8'))
async function openTools(page) {
  const disclosure = page.locator('details.starter-tools-disclosure')
  const trigger = disclosure.locator('summary')
  if (await trigger.isVisible() && !await disclosure.evaluate(node => node.open)) {
    await trigger.focus(); await page.keyboard.press('Enter')
    await expect(disclosure).toHaveJSProperty('open', true)
  }
}
async function closeTools(page) {
  const disclosure = page.locator('details.starter-tools-disclosure')
  const trigger = disclosure.locator('summary')
  if (await trigger.isVisible() && await disclosure.evaluate(node => node.open)) {
    await trigger.focus(); await page.keyboard.press('Escape')
    await expect(disclosure).toHaveJSProperty('open', false)
    await expect(trigger).toBeFocused()
  }
}
async function login(page) {
  await page.goto('/#/starter/projects?tenant=alpha')
  await page.getByPlaceholder('请输入用户名').fill(personas.usernames.alice)
  await page.getByPlaceholder('请输入密码', { exact: true }).fill(personas.password)
  await page.getByRole('button', { name: /登\s*录/ }).click()
  await expect(page.getByRole('heading', { name: '项目管理' })).toBeVisible()
}
async function about(page, close = 'escape') {
  await openTools(page)
  const button = page.getByRole('button', { name: '关于应用', exact: true })
  await button.focus(); await page.keyboard.press('Enter')
  const dialog = page.getByRole('dialog', { name: '关于应用', exact: true })
  await expect(dialog).toBeVisible()
  await expect(dialog.getByRole('button', { name: '关闭关于应用' })).toBeFocused()
  await expect(dialog.getByRole('heading', { name: application.name['zh-CN'], exact: true })).toBeVisible()
  if (application.about['zh-CN']) await expect(dialog.getByText(application.about['zh-CN'], { exact: true })).toBeVisible()
  await expect(dialog.locator('a')).toHaveCount(application.links.length)
  for (const link of application.links) await expect(dialog.getByRole('link', { name: link.label['zh-CN'], exact: true })).toHaveAttribute('href', link.href)
  if (close === 'escape') await page.keyboard.press('Escape')
  else await dialog.getByRole('button', { name: close === 'top' ? '关闭关于应用' : '关闭', exact: true }).click()
  await expect(dialog).not.toBeVisible(); await expect(button).toBeFocused()
  await expect(page.getByRole('tooltip', { name: '关闭关于应用' })).toHaveCount(0)
}

for (const language of ['zh-CN', 'en-US']) test(`011 production shell keeps account and paged detail navigation in ${language}`, async ({ page, context }, info) => {
  await login(page)
  const english = language === 'en-US'
  await chooseLanguage(page, language)
  const token = await page.evaluate(() => localStorage.getItem('token'))
  for (let i = 0; i < 25; i++) expect((await page.request.post('/api/starter/tenants/alpha/projects', { headers: { 'x-token': token }, data: { title: `011 Shell ${String(i).padStart(2, '0')}` } })).status()).toBe(200)
  await page.goto('/#/starter/projects?tenant=alpha&q=011&sort=title&direction=asc&offset=0')
  await page.getByRole('button', { name: english ? 'Next' : '下一页', exact: true }).click()
  await expect(page.getByRole('status').filter({ hasText: '21–25' })).toBeVisible()
  const listURL = page.url()
  const detail = page.getByRole('link', { name: '011 Shell 20', exact: true }).filter({ visible: true })
  const href = await detail.getAttribute('href')
  await detail.click()
  await expect(page.getByRole('heading', { name: '011 Shell 20', exact: true })).toBeVisible()
  const other = await context.newPage()
  await other.goto(href)
  await expect(other.getByRole('heading', { name: '011 Shell 20', exact: true })).toBeVisible()
  await other.close()
  // The detail is a non-modal panel beside the list on wide viewports.
  await page.getByRole('button', { name: english ? 'Close details' : '关闭详情', exact: true }).click()
  await expect(page).toHaveURL(listURL)
  await expect(page.getByRole('link', { name: '011 Shell 20', exact: true }).filter({ visible: true })).toBeVisible()
  const tabs = page.getByRole('navigation', { name: english ? 'Open pages' : '已打开页面', exact: true })
  if (openPageTabs) {
    await expect(tabs.getByRole('link', { name: english ? 'Projects' : '项目管理', exact: true })).toHaveCount(1)
    await expect(tabs.locator('a[aria-current=page]')).toHaveAttribute('href', /offset=20/)
  } else await expect(tabs).toHaveCount(0)
  for (const width of [1440, 1280, 390, 320]) {
    await page.setViewportSize({ width, height: 900 })
    await expect(page.locator('.application-context')).toHaveCount(0)
    await expect(page.getByRole('combobox', { name: english ? 'Current space' : '当前空间', exact: true })).toBeVisible()
    await expect(page.getByRole('combobox', { name: english ? 'Current space' : '当前空间', exact: true })).toHaveValue('alpha')
    const trigger = page.getByRole('button', { name: /^(账号 |Account )/ })
    await trigger.focus(); await page.keyboard.press('Enter')
    await page.keyboard.press('Tab')
    await expect(page.locator('.account-panel').getByRole('link', { name: english ? 'My account' : '我的账号', exact: true })).toBeFocused()
    await page.keyboard.press('Tab')
    await expect(page.getByRole('combobox', { name: english ? 'Language' : '语言', exact: true })).toBeFocused()
    await page.keyboard.press('Tab')
    await expect(page.getByRole('button', { name: english ? 'Sign out' : '退出登录', exact: true })).toBeFocused()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    await page.screenshot({ path: info.outputPath(`shell-account-${language}-${width}.png`), fullPage: true, animations: 'disabled' })
    await page.keyboard.press('Escape'); await expect(trigger).toBeFocused()
    await openTools(page)
    const aboutButton = page.getByRole('button', { name: english ? 'About this app' : '关于应用', exact: true })
    await aboutButton.click()
    const dialog = page.getByRole('dialog', { name: english ? 'About this app' : '关于应用', exact: true })
    await expect(dialog.getByText(target.build.buildId, { exact: true })).toBeVisible()
    await page.keyboard.press('Escape'); await expect(aboutButton).toBeFocused()
    await closeTools(page)
    await page.screenshot({ path: info.outputPath(`shell-list-${language}-${width}.png`), fullPage: true, animations: 'disabled' })
  }
})
for (const width of [1440, 390, 320]) test(`real chrome, icons and about preserve context at ${width}`, async ({ page }, info) => {
  await page.setViewportSize({ width, height: 900 }); await login(page)
  await expect(page.getByRole('button', { name: '打开业务导航' })).toHaveCount(width < 800 ? 1 : 0)
  if (width < 800) {
    const trigger = page.locator('#application-navigation-trigger')
    await trigger.click()
    await expect(trigger).toHaveAttribute('aria-expanded', 'true')
    await expect(trigger).toHaveAttribute('aria-label', '关闭业务导航')
    await expect(page.getByRole('dialog', { name: '业务导航' })).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(trigger).toBeFocused()
    await expect(trigger).toHaveAttribute('aria-expanded', 'false')
    await expect(trigger).toHaveAttribute('aria-label', '打开业务导航')
  }
  const url = page.url(), tenant = await page.getByRole('combobox', { name: '当前空间', exact: true }).inputValue()
  for (const label of ['关于应用', '刷新权限']) {
    await openTools(page)
    const button = page.getByRole('button', { name: label, exact: true })
    const box = await button.boundingBox(); expect(box.width).toBeGreaterThanOrEqual(44); expect(box.height).toBeGreaterThanOrEqual(44)
    const hint = page.getByRole('tooltip', { name: label, exact: true })
    await button.focus(); await expect(hint).toBeVisible()
    await button.hover(); await hint.hover(); await expect(hint).toBeVisible()
    await page.keyboard.press('Escape'); await expect(hint).toBeHidden()
  }
  // 011: logout is a labeled action in the account disclosure, rather than
  // an icon tooltip. Preserve its target/keyboard reachability explicitly.
  const accountPanel = await openAccount(page)
  const signOut = accountPanel.getByRole('button', { name: '退出登录', exact: true })
  const signOutBox = await signOut.boundingBox()
  expect(signOutBox.width).toBeGreaterThanOrEqual(44); expect(signOutBox.height).toBeGreaterThanOrEqual(44)
  await signOut.focus(); await expect(signOut).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('button', { name: /^账号 / })).toBeFocused()
  await openTools(page)
  if (width === 1440) {
    await expect(page.getByRole('status', { name: /^预览版本/ })).toBeVisible()
    await page.clock.install()
    let polls = 0; page.on('request', (request) => { if (new URL(request.url()).pathname === '/__starter/preview') polls++ })
    await page.getByRole('button', { name: '关于应用', exact: true }).click()
    const before = polls; await page.clock.runFor(31000); expect(polls).toBe(before)
    await page.keyboard.press('Escape')
    await expect.poll(() => polls).toBeGreaterThan(before)
    expect(page.url()).toBe(url)
  }
  for (const [mode, close] of [['light', 'escape'], ['dark', 'top'], ['forced', 'bottom']]) {
    await openTools(page)
    if (mode === 'dark') await page.getByRole('button', { name: '切换主题：使用深色' }).click()
    if (mode === 'forced') await page.emulateMedia({ forcedColors: 'active' })
    await about(page, close)
    expect(page.url()).toBe(url); await expect(page.getByRole('combobox', { name: '当前空间', exact: true })).toHaveValue(tenant)
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    await closeTools(page)
    await page.getByRole('main').focus(); await page.mouse.move(0, 0)
    await page.screenshot({ path: info.outputPath(`${width}-${mode}-list.png`), fullPage: true, animations: 'disabled' })
    await openTools(page)
    const invoker = page.getByRole('button', { name: '关于应用', exact: true }); await invoker.click()
    await page.screenshot({ path: info.outputPath(`${width}-${mode}-about.png`), fullPage: true, animations: 'disabled' })
    await page.keyboard.press('Escape')
  }
})
test('login about is static and available when authentication endpoints fail', async ({ page }) => {
  const unavailable = url => url.pathname.startsWith('/api/')
  let challenges = 0
  page.on('request', request => { if (new URL(request.url()).pathname === '/api/base/captcha') challenges++ })
  await page.route(unavailable, route => route.abort('failed'))
  await page.goto('/#/login')
  // Establish the login bootstrap boundary before measuring About's own work.
  await page.waitForLoadState('networkidle')
  const url = page.url(); let requests = 0; page.on('request', () => requests++)
  await about(page); expect(page.url()).toBe(url); expect(requests).toBe(0)
  await expect(page.getByRole('heading', { name: '登录', exact: true })).toBeVisible()
  // Unknown provider configuration must not silently enable a local login.
  await expect(page.getByPlaceholder('请输入用户名')).toHaveCount(0)
  await expect(page.getByRole('alert').filter({ hasText: '暂时无法获取登录方式' })).toBeVisible()
  expect(challenges).toBe(0)
  await page.unroute(unavailable)
  const challenge = page.waitForResponse(response => new URL(response.url()).pathname === '/api/base/captcha')
  await page.getByRole('button', { name: '重试', exact: true }).press('Enter')
  expect((await challenge).status()).toBe(200)
  expect(challenges).toBe(1)
  await expect(page.getByPlaceholder('请输入用户名')).toHaveValue('')
  await expect(page.getByPlaceholder('请输入密码', { exact: true })).toHaveValue('')
  await expect(page.getByText('暂时无法获取登录方式', { exact: false })).toHaveCount(0)
  await expect(page.getByRole('alert')).toHaveCount(0)
  expect(page.url()).toBe(url)
  await page.setViewportSize({ width: 320, height: 680 })
  await page.locator('.starter-login-brand .application-name').evaluate(el => { el.textContent = '远泽电子产业园协同办公及业务管理平台' })
  await openTools(page)
  await expect(page.locator('.starter-login-tools select')).toBeInViewport({ ratio: 1 })
})
test('all actual consumers retain fields and keyboard-scrollable tables', async ({ page }, info) => {
  await login(page)
  for (const [path, title] of [['', '工作台'], ['projects', '项目管理'], ['workorders', '工单管理'], ['customers', '客户管理'], ['attachments', '业务附件'], ['members', '成员'], ['access', '角色与授权']]) {
    await page.goto('/#/starter' + (path ? '/' + path : ''))
    await expect(page.getByRole('heading', { name: title, exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: '关于应用', exact: true })).toBeVisible()
    if (['projects', 'workorders', 'customers', 'attachments'].includes(path)) {
      const mode = page.getByRole('group', { name: '列表布局', exact: true })
      await expect(mode.getByRole('button', { name: '双栏' })).toHaveAttribute('aria-pressed', 'true')
      await mode.getByRole('button', { name: '表格' }).click()
      await expect(mode.getByRole('button', { name: '表格' })).toHaveAttribute('aria-pressed', 'true')
      if (['projects', 'attachments'].includes(path)) await expect(page.getByRole('checkbox')).toHaveCount(0)
      await mode.getByRole('button', { name: '双栏' }).click()
    }
    for (const region of await page.locator('.starter-table-region, .table-region, .starter-data-region').all()) await expect(region).toHaveAttribute('tabindex', '0')
    await page.screenshot({ path: info.outputPath(`consumer-${path || 'home'}.png`), fullPage: true, animations: 'disabled' })
  }
  await page.goto('/#/starter/projects?tenant=alpha')
  await page.getByRole('button', { name: '新建项目' }).click()
  await page.getByRole('textbox', { name: '项目名称' }).fill('视觉回归保留草稿')
  // The shared drawer guards dirty dismissal. Retain the draft on cancel,
  // then explicitly discard before exercising the independent About dialog.
  await page.keyboard.press('Escape')
  const confirmation = page.getByRole('dialog').filter({ has: page.getByRole('button', { name: '继续编辑', exact: true }) })
  await confirmation.getByRole('button', { name: '继续编辑', exact: true }).click()
  await expect(page.getByRole('textbox', { name: '项目名称' })).toHaveValue('视觉回归保留草稿')
  await page.getByRole('dialog').getByRole('button', { name: '取消', exact: true }).click()
  await confirmation.getByRole('button', { name: '离开', exact: true }).click()
  await expect(page.getByRole('textbox', { name: '项目名称' })).toHaveCount(0)
  await about(page)
})

test('access actions use the full viewport without a fixed build notice during focus and scrolling', async ({ page }, info) => {
  await page.setViewportSize({ width: 1280, height: 720 }); await login(page)
  await page.goto('/#/starter/access?tenant=alpha')
  await expect(page.getByRole('region', { name: '角色列表', exact: true })).toBeVisible()
  const viewport = page.locator('.starter-viewport')
  const notice = page.locator('body > div').filter({ hasText: /^本框架版权归属 北京翻转极光科技有限责任公司$/ })
  await expect(notice).toHaveCount(0)
  const bounds = await viewport.boundingBox()
  expect(bounds.y + bounds.height).toBeCloseTo(720, 0)
  expect(await viewport.evaluate(node => getComputedStyle(node).paddingBottom)).toBe('0px')
  await page.screenshot({ path: info.outputPath('access-initial-safe-scrollport.png'), fullPage: true, animations: 'disabled' })
  const measurements = []
  for (const button of await page.getByRole('main').getByRole('button').all()) {
    if (await button.isDisabled()) continue
    await button.focus(); await page.keyboard.press('Shift+Tab'); await page.keyboard.press('Tab')
    await expect(button).toBeFocused()
    const result = await button.evaluate((node) => {
      const r = node.getBoundingClientRect(), port = node.closest('.starter-viewport').getBoundingClientRect()
      const hit = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)
      return { name: node.getAttribute('aria-label') || node.textContent.trim(), top: r.top, bottom: r.bottom, portTop: port.top, portBottom: port.bottom, centreHitsButton: !!hit && node.contains(hit) }
    })
    measurements.push(result)
    expect(result.top).toBeGreaterThanOrEqual(result.portTop)
    expect(result.bottom).toBeLessThanOrEqual(result.portBottom)
    expect(result.centreHitsButton).toBe(true)
  }
  await info.attach('access-focus-geometry', { body: JSON.stringify(measurements), contentType: 'application/json' })
  await page.screenshot({ path: info.outputPath('access-last-action-safe.png'), fullPage: true, animations: 'disabled' })
})

test('fault-injected-live clipboard denial and malformed display values retain exact identifiers', async ({ page, context }, info) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.setViewportSize({ width: 320, height: 900 }); await login(page)
  await page.goto('/#/starter/workorders?tenant=alpha')
  await page.getByRole('button', { name: '新建工单' }).click()
  const dialog = page.getByRole('dialog'), longName = '长名称'.repeat(50)
  await dialog.getByRole('textbox', { name: '标题' }).fill(longName)
  const created = page.waitForResponse((response) => response.request().method() === 'POST' && response.url().endsWith('/workorders'))
  await dialog.getByRole('button', { name: '保存', exact: true }).click()
  const response = await created; expect(response.status()).toBe(200); const record = (await response.json()).data
  await expect(dialog).toBeHidden()
  await page.getByRole('link', { name: longName, exact: true }).filter({ visible: true }).click()
  await expect(page.getByRole('heading', { name: longName, exact: true })).toBeVisible()
  await page.getByRole('main').locator('summary', { hasText: '记录信息' }).click()
  const cdp = await context.newCDPSession(page)
  const { targetInfo } = await cdp.send('Target.getTargetInfo')
  expect(targetInfo.browserContextId).toBeTruthy()
  await cdp.send('Browser.setPermission', { browserContextId: targetInfo.browserContextId, permission: { name: 'clipboard-write' }, setting: 'denied', origin: new URL(page.url()).origin })
  expect(await page.evaluate(async () => (await navigator.permissions.query({ name: 'clipboard-write' })).state)).toBe('denied')
  await page.getByRole('button', { name: `复制标识 ${record.id}`, exact: true }).focus(); await page.keyboard.press('Enter')
  const fallback = page.getByRole('textbox', { name: '完整标识，可选中复制' })
  await expect(fallback).toBeFocused(); await expect(fallback).toHaveValue(record.id)
  expect(await fallback.evaluate((input) => input.value.slice(input.selectionStart, input.selectionEnd))).toBe(record.id)
  await expect(page.getByRole('status').filter({ hasText: '复制失败' })).toBeVisible()
  await page.keyboard.press('Control+c')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(record.id)
  await page.getByRole('button', { name: '新建工单' }).click()
  const paste = page.getByRole('dialog').getByRole('textbox', { name: '标题' })
  await paste.focus(); await page.keyboard.press('Control+v'); await expect(paste).toHaveValue(record.id)
  await page.getByRole('dialog').getByRole('button', { name: '取消', exact: true }).click()
  await page.getByRole('dialog').filter({ has: page.getByRole('button', { name: '继续编辑', exact: true }) }).getByRole('button', { name: '离开', exact: true }).click()
  await page.getByRole('link', { name: '返回工单列表', exact: true }).click()
  const longID = 'long-id-'.repeat(40)
  await page.route('**/api/starter/tenants/*/workorders*', async (route) => {
    const live = await route.fetch(), body = await live.json()
    body.data = [{ ...record, title: '', id: longID }, { ...record, title: '缺失标识回退', id: '' }]
    await route.fulfill({ response: live, json: body })
  })
  await page.getByRole('button', { name: '刷新数据', exact: true }).click()
  // Malformed identifiers are never linked or copied; names still render and wrap.
  const cards = page.locator('.starter-data-cards')
  await expect(cards.getByText('未命名记录', { exact: true })).toBeVisible()
  await expect(cards.getByText('缺失标识回退', { exact: true })).toBeVisible()
  await expect(cards.getByRole('link')).toHaveCount(0)
  await page.getByRole('button', { name: '“未命名记录”的更多操作', exact: true }).click()
  await expect(page.getByRole('menuitem', { name: '复制 ID', exact: true }).filter({ visible: true })).toBeDisabled()
  await page.keyboard.press('Escape')
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: info.outputPath('fallbacks-320.png'), fullPage: true })
})
