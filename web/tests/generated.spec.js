import { test, expect } from '@playwright/test'
import { writeFile } from 'node:fs/promises'
// Row actions live in a per-record menu whose trigger names the record. `force` dispatches
// real DOM clicks for controls under another instance's modal backdrop.
async function rowAction(page, scope, name, action, force = false) {
  const trigger = scope.getByRole('button', { name: `“${name}”的更多操作`, exact: true }).filter({ visible: true })
  if (force) await trigger.evaluate((button) => button.click()); else await trigger.click()
  const item = page.getByRole('menuitem', { name: action, exact: true }).filter({ visible: true })
  if (force) await item.evaluate((element) => element.click()); else await item.click()
}
async function signIn(page, username = 'alice') {
  await page.goto('/#/starter/workorders')
  await expect(page).toHaveURL(/#\/login/)
  await page.getByPlaceholder('请输入用户名').fill(username)
  await page.getByPlaceholder('请输入密码', { exact: true }).fill((process.env.STARTER_E2E_PASSWORD || 'starter-e2e-password'))
  await page.getByRole('button', { name: /登\s*录/ }).click()
  await expect(page.getByRole('heading', { name: '工单管理' })).toBeVisible()
}
test('generated typed form CRUD, ownership and tenant switch', async ({ page }) => {
  await signIn(page)
  let writes = 0
  page.on('request', request => { if (request.url().includes('/workorders') && ['POST', 'PATCH'].includes(request.method())) writes++ })
  await expect(page.getByText('暂无记录')).toBeVisible()
  await expect(page.getByText('Bob private order')).toHaveCount(0)
  await page.getByRole('button', { name: '新建工单' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: '标题' }).fill('Browser workorder')
  await dialog.getByRole('spinbutton', { name: '优先级' }).fill('3')
  await dialog.getByRole('switch', { name: '紧急' }).press('Enter')
  await expect(dialog.getByRole('switch', { name: '紧急' })).toBeChecked()
  expect(writes).toBe(0)
  await expect(dialog).toBeVisible()
  await expect(dialog.getByRole('button', { name: '保存' })).toBeEnabled()
  const createdResponse = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/starter/tenants/alpha/workorders'))
  await dialog.getByRole('button', { name: '保存' }).click()
  expect((await (await createdResponse).json()).data).toMatchObject({ title: 'Browser workorder', status: 'open', priority: 3, urgent: true })
  expect(writes).toBe(1)
  await expect(dialog).not.toBeVisible()
  await expect(page.getByRole('cell', { name: 'Browser workorder', exact: true })).toBeVisible()
  await expect(page.getByRole('cell', { name: '待处理', exact: true })).toBeVisible()
  await rowAction(page, page, 'Browser workorder', '编辑')
  await dialog.getByRole('textbox', { name: '标题' }).fill('Browser revised order')
  await dialog.getByRole('combobox', { name: '状态' }).press('Enter')
  for (const label of ['待处理', '处理中', '已关闭']) await expect(page.getByRole('listbox').getByRole('option', { name: label, exact: true })).toBeVisible()
  await page.getByRole('listbox').getByRole('option', { name: '已关闭', exact: true }).click()
  const updatedResponse = page.waitForResponse((r) => r.request().method() === 'PATCH' && r.url().includes('/starter/tenants/alpha/workorders/'))
  await dialog.getByRole('button', { name: '保存' }).click()
  const updated = await updatedResponse
  expect(updated.request().postDataJSON().status).toBe('closed')
  expect((await updated.json()).data.status).toBe('closed')
  await expect(dialog).not.toBeVisible()
  await expect(page.getByRole('cell', { name: 'Browser revised order', exact: true })).toBeVisible()
  await expect(page.getByRole('cell', { name: '已关闭', exact: true })).toBeVisible()
  await rowAction(page, page, 'Browser revised order', '删除')
  await page.getByRole('dialog').getByRole('button', { name: '删除', exact: true }).click()
  await expect(page.getByText('暂无记录')).toBeVisible()
  await expect(page.getByRole('dialog')).not.toBeVisible()
  await page.getByRole('combobox', { name: '当前租户' }).press('Enter')
  await page.getByRole('listbox').getByRole('option', { name: 'beta', exact: true }).click()
  await expect(page.getByRole('cell', { name: 'Beta private order', exact: true })).toBeVisible()
  await expect(page.getByText('Bob private order')).toHaveCount(0)
})
test('generated read-only page and denied API writes', async ({ page, request }) => {
  await signIn(page, 'reader')
  await expect(page.getByRole('cell', { name: 'Bob private order', exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: '新建工单' })).toBeDisabled()
  await page.getByRole('button', { name: '“Bob private order”的更多操作', exact: true }).click()
  for (const name of ['编辑', '删除']) await expect(page.getByRole('menuitem', { name, exact: true }).filter({ visible: true })).toBeDisabled()
  await page.keyboard.press('Escape')
  const token = await page.evaluate(() => localStorage.getItem('token'))
  const denied = await request.post(`http://127.0.0.1:${process.env.STARTER_E2E_BACKEND_PORT || 18888}/starter/tenants/alpha/workorders`, {
    headers: { 'x-token': token }, data: { title: 'forbidden', status: 'open', priority: 1, urgent: false }
  })
  expect(denied.status()).toBe(403)
})
test('anonymous generated route requires login', async ({ page }) => {
  await page.goto('/#/starter/workorders')
  await expect(page).toHaveURL(/#\/login/)
})

test('workorder captions and unknown fallback preserve actual API enum values', async ({ page, request }) => {
  await signIn(page)
  const token = await page.evaluate(() => localStorage.getItem('token'))
  const created = await request.post(`http://127.0.0.1:${process.env.STARTER_E2E_BACKEND_PORT || 18888}/starter/tenants/alpha/workorders`, {
    headers: { 'x-token': token }, data: { title: '中文状态验证工单', status: 'in_progress', priority: 2, urgent: false }
  })
  expect(created.ok()).toBe(true)
  const record = (await created.json()).data
  expect(record.status).toBe('in_progress')
  await page.getByRole('button', { name: '刷新数据', exact: true }).click()
  const row = page.getByRole('row').filter({ hasText: '中文状态验证工单' })
  await expect(row.getByRole('cell', { name: '处理中', exact: true })).toBeVisible()
  // No identifier column: the record name links to its addressable detail route.
  await expect(row.getByRole('link', { name: '中文状态验证工单', exact: true })).toHaveAttribute('href', new RegExp(`/workorders/${record.id}\\?`))

  let inject = false; let unknown
  await page.route('**/api/starter/tenants/alpha/workorders*', async (route) => {
    if (!inject || route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((item) => item.id === record.id ? { ...item, status: unknown } : item)
    await route.fulfill({ response, json: body })
  })
  const mutations = []
  let previousHintId
  page.on('request', (req) => { if (req.method() === 'PATCH' && req.url().endsWith(`/workorders/${record.id}`)) mutations.push(req.postDataJSON().status) })
  for (const [value, caption, choice, expected] of [
    ['future_paused', '未知状态（future_paused）', '已关闭', 'closed'],
    [null, '未知状态（空值）', '处理中', 'in_progress']
  ]) {
    inject = true; unknown = value
    await page.getByRole('button', { name: '刷新数据', exact: true }).click()
    await expect(row.getByRole('cell', { name: caption, exact: true })).toBeVisible()
    await rowAction(page, row, '中文状态验证工单', '编辑')
    const dialog = page.getByRole('dialog')
    await expect(dialog.locator('.el-form-item').filter({ hasText: '状态' })).toContainText(caption)
    const hint = dialog.locator('.enum-hint')
    await expect(hint).toHaveText(caption)
    await expect(hint).toBeVisible()
    const hintId = await hint.getAttribute('id')
    expect(hintId).toBeTruthy()
    if (previousHintId) expect(hintId).toBe(previousHintId)
    previousHintId = hintId
    await expect(dialog.getByRole('combobox', { name: '状态' })).toHaveAttribute('aria-describedby', new RegExp('(^| )' + hintId + '( |$)'))
    await page.evaluate(() => document.fonts.ready)
    const screenshot = test.info().outputPath(value === null ? 'empty-status-form.png' : 'unknown-status-form.png')
    await page.screenshot({ path: screenshot, animations: 'disabled' })
    await test.info().attach('status-form', { path: screenshot, contentType: 'image/png' })
    const before = mutations.length
    await dialog.getByRole('combobox', { name: '状态' }).press('Enter')
    if (value !== null) await expect(page.getByRole('listbox').getByRole('option', { name: caption, exact: true })).toBeDisabled()
    for (const label of ['待处理', '处理中', '已关闭']) await expect(page.getByRole('listbox').getByRole('option', { name: label, exact: true })).toBeVisible()
    await page.getByRole('listbox').getByRole('option', { name: choice, exact: true }).click()
    await expect(dialog.getByRole('combobox', { name: '状态' })).toHaveAttribute('aria-describedby', /-status-help$/)
    expect(mutations.length).toBe(before) // Choosing a caption never auto-submits.
    inject = false
    const updatedResponse = page.waitForResponse((res) => res.request().method() === 'PATCH' && res.url().endsWith(`/workorders/${record.id}`))
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    const updated = await updatedResponse
    expect(updated.ok()).toBe(true)
    expect(updated.request().postDataJSON().status).toBe(expected)
    expect((await updated.json()).data.status).toBe(expected)
    await expect(dialog).toBeHidden()
    await expect(row.getByRole('cell', { name: choice, exact: true })).toBeVisible()
  }
  expect(mutations).toEqual(['closed', 'in_progress'])
})

test('two generated instances in one Vue app isolate description IDs through lifecycle changes', async ({ page, request }) => {
  const errors = []; page.on('pageerror', (error) => errors.push(error.message))
  await signIn(page)
  const token = await page.evaluate(() => localStorage.getItem('token'))
  const created = await request.post(`http://127.0.0.1:${process.env.STARTER_E2E_BACKEND_PORT || 18888}/starter/tenants/alpha/workorders`, {
    headers: { 'x-token': token }, data: { title: '双实例上下文工单', status: 'open', priority: 1, urgent: false }
  })
  expect(created.ok()).toBe(true)
  const record = (await created.json()).data
  let reads = 0; let mutations = 0
  await page.route('**/api/starter/tenants/alpha/workorders*', async (route) => {
    if (route.request().method() !== 'GET') { mutations++; return route.continue() }
    const unknown = `instance_unknown_${++reads}`
    const response = await route.fetch(); const body = await response.json()
    body.data = body.data.filter((item) => item.id === record.id).map((item) => ({ ...item, status: unknown }))
    await route.fulfill({ response, json: body })
  })
  await page.goto('/tests/fixtures/generated-instances.html')
  const first = page.getByTestId('first-instance'), second = page.getByTestId('second-instance')
  const unknownCell = (section) => section.getByRole('cell', { name: /未知状态（/ })
  await expect(unknownCell(first)).toBeVisible(); await expect(unknownCell(second)).toBeVisible()
  const firstCaption = await unknownCell(first).textContent(), secondCaption = await unknownCell(second).textContent()
  expect(new Set([firstCaption, secondCaption]).size).toBe(2); expect(reads).toBe(2)

  await rowAction(page, second, '双实例上下文工单', '编辑')
  await expect(page.getByRole('dialog', { name: /^(编辑|新建)工单$/, exact: true })).toHaveCount(1)
  // Invoke the other real Edit button's Vue handler under the modal backdrop.
  // No DOM nodes/inputs are copied or inserted and no component state is exposed.
  await rowAction(page, first, '双实例上下文工单', '编辑', true)
  const dialogs = page.getByRole('dialog', { name: /^(编辑|新建)工单$/, exact: true, includeHidden: true })
  await expect(dialogs).toHaveCount(2)
  const firstDialog = dialogs.filter({ has: page.locator('.enum-hint').filter({ hasText: firstCaption }) })
  const secondDialog = dialogs.filter({ has: page.locator('.enum-hint').filter({ hasText: secondCaption }) })
  await expect(firstDialog).toBeVisible(); await expect(secondDialog).toBeVisible()
  // Keep the actual dialog elements across field updates, when their hint disappears.
  const a = await firstDialog.elementHandle(), b = await secondDialog.elementHandle()
  const relation = (dialog) => dialog.evaluate((root) => {
    const input = root.querySelector('[role="combobox"][aria-label="状态"]')
    const hint = root.querySelector('.enum-hint')
    const described = (input?.getAttribute('aria-describedby') || '').split(' ')
    const id = described.find(id => id === hint?.id) || null
    const target = id ? document.getElementById(id) : null
    return { id, ownId: hint?.id || null, ownText: hint?.textContent || null, resolvedText: target?.textContent || null,
      resolvesOwn: Boolean(target && target === hint && root.contains(target)),
      occurrences: id ? [...document.querySelectorAll('[id]')].filter((node) => node.id === id).length : 0 }
  })
  const initial = { first: await relation(a), second: await relation(b), firstCaption, secondCaption, reads }
  await writeFile(test.info().outputPath('two-instance-initial.json'), JSON.stringify(initial, null, 2))
  expect(initial.first.id).toBeTruthy(); expect(initial.second.id).toBeTruthy()
  expect(initial.first.id).not.toBe(initial.second.id)
  for (const [value, caption] of [[initial.first, firstCaption], [initial.second, secondCaption]]) {
    expect(value).toMatchObject({ ownId: value.id, ownText: caption, resolvedText: caption, resolvesOwn: true, occurrences: 1 })
  }
  await firstDialog.getByRole('combobox', { name: '状态', includeHidden: true }).press('Enter')
  await page.getByRole('listbox').getByRole('option', { name: '已关闭', exact: true }).click()
  await expect.poll(() => relation(a)).toMatchObject({ id: null, ownId: null })
  await expect.poll(() => relation(b)).toEqual(initial.second)
  expect(await page.evaluate((id) => document.getElementById(id) === null, initial.first.id)).toBe(true)

  // Original context refresh updates both real components without remounting drafts.
  await page.getByRole('button', { name: '刷新原上下文', exact: true }).evaluate((button) => button.click())
  await expect(page.getByTestId('fixture-status')).toHaveText('上下文已刷新')
  await expect.poll(() => reads).toBe(4)
  await expect.poll(() => relation(a)).toMatchObject({ id: null, ownId: null })
  await expect.poll(() => relation(b)).toEqual(initial.second)
  await page.getByRole('button', { name: '卸载第一实例', exact: true }).evaluate((button) => button.click())
  await expect(first).toHaveCount(0); await expect(dialogs).toHaveCount(1)
  expect(await a.evaluate((node) => node.isConnected)).toBe(false)
  await expect.poll(() => relation(b)).toEqual(initial.second)

  await page.getByRole('button', { name: '挂载第一实例', exact: true }).evaluate((button) => button.click())
  await expect(unknownCell(first)).toBeVisible(); await expect.poll(() => reads).toBe(5)
  const remountCaption = await unknownCell(first).textContent()
  await rowAction(page, first, '双实例上下文工单', '编辑', true)
  await expect(dialogs).toHaveCount(2)
  const remountedDialog = dialogs.filter({ has: page.locator('.enum-hint').filter({ hasText: remountCaption }) })
  const remounted = await remountedDialog.elementHandle(), remountedRelation = await relation(remounted)
  expect(remountedRelation.id).not.toBe(initial.second.id)
  expect(remountedRelation).toMatchObject({ ownId: remountedRelation.id, ownText: remountCaption, resolvedText: remountCaption, resolvesOwn: true, occurrences: 1 })
  await expect.poll(() => relation(b)).toEqual(initial.second)
  await writeFile(test.info().outputPath('two-instance-lifecycle.json'), JSON.stringify({ initial, remounted: remountedRelation, second: await relation(b), reads, mutations }, null, 2))
  await page.getByRole('button', { name: '卸载全部实例', exact: true }).evaluate((button) => button.click())
  await expect(first).toHaveCount(0); await expect(second).toHaveCount(0); await expect(dialogs).toHaveCount(0)
  await expect(page.locator('.enum-hint')).toHaveCount(0)
  await expect(page.locator('[role="combobox"][aria-describedby]')).toHaveCount(0)
  expect(mutations).toBe(0); expect(errors).toEqual([])
})
