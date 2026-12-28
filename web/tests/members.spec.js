import { test, expect } from '@playwright/test'
import { signIn, json, createRole, freshAccount, addThroughUI, memberRow, memberState, tenantBase } from './helpers/identity.js'

test('manager creates and re-enables membership; only explicit current-generation roles allow business access', async ({ page }) => {
  // Historical title retained; the new model restores paused assignments and has no generation.
  const headers = await signIn(page, 'alice', '/starter/members?tenant=alpha')
  await expect(page.getByRole('combobox', { name: '当前空间' })).toBeVisible()
  await json(page.request, '/api/starter/tenants/beta/members', headers, 'get', undefined, 403)
  const account = await freshAccount(page, headers, 'member')
  const dialog = await addThroughUI(page, account)
  await dialog.getByRole('button', { name: '添加成员', exact: true }).click(); await expect(dialog).toBeHidden()
  const local = await json(page.request, '/api/base/login', {}, 'post', { username: account.username, password: account.temporaryPassword })
  await json(page.request, '/api/starter/auth/change-password', { 'x-token': local.token }, 'post', { currentPassword: account.temporaryPassword, newPassword: 'browser-member-formal-password' })
  const logged = await json(page.request, '/api/base/login', {}, 'post', { username: account.username, password: 'browser-member-formal-password' })
  const targetHeaders = { 'x-token': logged.token }
  await json(page.request, tenantBase + '/projects', targetHeaders, 'get', undefined, 403)
  const role = await createRole(page.request, headers, 'Member own project reader')
  const members = await json(page.request, tenantBase + '/members', headers)
  const member = members.find(row => row.accountId === account.id)
  await json(page.request, `${tenantBase}/members/${member.id}/assignments`, headers, 'put', { roleIds: [role.id], memberVersion: member.version, assignmentVersion: member.assignmentVersion, reason: 'explicit grant' })
  await json(page.request, tenantBase + '/projects', targetHeaders)
  await json(page.request, tenantBase + '/projects', targetHeaders, 'post', { title: 'reader must not write' }, 403)
  await page.getByRole('button', { name: '刷新', exact: true }).click()
  const viewport = page.viewportSize()
  await page.setViewportSize({ width: 320, height: 720 })
  const memberCard = memberRow(page, account.displayName)
  await expect(memberCard.getByText(account.username + '@example.test', { exact: false })).toBeVisible()
  await expect(memberCard.getByText(role.name, { exact: true })).toBeVisible()
  await expect(memberCard.getByText('启用', { exact: true })).toBeVisible()
  await expect(memberCard.getByRole('cell')).toHaveCount(5)
  expect(await memberCard.evaluate(row => row.scrollWidth <= row.clientWidth && row.getBoundingClientRect().right <= innerWidth)).toBe(true)
  await memberCard.getByRole('button', { name: '成员详情' }).press('Enter')
  const drawer = page.getByRole('dialog', { name: '成员详情', exact: true })
  await expect(drawer).toBeVisible()
  await page.setViewportSize(viewport)
  await memberState(page, drawer, '停用成员')
  await expect(drawer.getByRole('button', { name: '启用成员', exact: true })).toBeVisible()
  await json(page.request, tenantBase + '/projects', targetHeaders, 'get', undefined, 403)
  await memberState(page, drawer, '启用成员')
  await expect(drawer.getByRole('button', { name: '停用成员', exact: true })).toBeVisible()
  await expect(drawer.getByRole('checkbox', { name: role.name, exact: true })).toBeChecked()
  await json(page.request, tenantBase + '/projects', targetHeaders)
  await memberState(page, drawer, '移除成员'); await expect(drawer).toBeHidden()
  await json(page.request, tenantBase + '/projects', targetHeaders, 'get', undefined, 403)
  const restored = await json(page.request, tenantBase + '/members', headers, 'post', { accountId: account.id, roleIds: [], reason: 're-add without old roles' })
  expect(restored.id).not.toBe(member.id)
  await json(page.request, tenantBase + '/projects', targetHeaders, 'get', undefined, 403)
})
for (const username of ['reader', 'operator']) {
  test(`${username} has no implicit member-manager capability`, async ({ page }) => {
    const headers = await signIn(page, username, '/starter/members?tenant=alpha')
    await expect(page.getByRole('link', { name: '成员管理', exact: true })).toHaveCount(0)
    await expect(page.getByText('403：没有此租户的页面访问权限')).toBeVisible()
    await json(page.request, tenantBase + '/members', headers, 'get', undefined, 403)
    await expect(page.getByRole('button', { name: '添加成员', exact: true })).toHaveCount(0)
  })
}

test('stale member editor refreshes and never overwrites a newer grant', async ({ page }) => {
  const headers = await signIn(page, 'alice', '/starter/members?tenant=alpha')
  const account = await freshAccount(page, headers, 'stale')
  const role = await createRole(page.request, headers, 'Stale member reader')
  const member = await json(page.request, tenantBase + '/members', headers, 'post', { accountId: account.id, roleIds: [], reason: 'prepare stale editor' })
  await page.getByRole('button', { name: '刷新', exact: true }).click()
  await memberRow(page, account.displayName).getByRole('button', { name: '成员详情' }).click()
  const drawer = page.getByRole('dialog', { name: '成员详情', exact: true })
  await drawer.getByRole('checkbox', { name: role.name, exact: true }).check()
  await drawer.getByLabel('变更原因', { exact: true }).fill('retained stale assignment draft')
  const changed = await json(page.request, `${tenantBase}/members/${member.id}/assignments`, headers, 'put', { roleIds: [role.id], memberVersion: member.version, assignmentVersion: member.assignmentVersion, reason: 'newer grant from another editor' })
  await drawer.getByRole('button', { name: '预览分配影响', exact: true }).click()
  const preview = page.getByRole('dialog', { name: '分配变更影响预览', exact: true })
  await preview.getByRole('button', { name: '确认保存分配', exact: true }).click()
  await expect(preview.getByRole('alert')).toContainText(/状态已变化|版本已变化/)
  await preview.getByRole('button', { name: '返回修改', exact: true }).click()
  await expect(drawer.getByRole('checkbox', { name: role.name, exact: true })).toBeChecked()
  const latest = await json(page.request, `${tenantBase}/members/${member.id}/assignments`, headers)
  expect(latest.roleIds).toEqual([role.id]); expect(latest.member.assignmentVersion).toBe(changed.member.assignmentVersion)
})

test('fault-injected-live committed membership create with gateway 502 keeps the form locked after reading', async ({ page }) => {
  const headers = await signIn(page, 'alice', '/starter/members?tenant=alpha')
  const account = await freshAccount(page, headers, 'unknown')
  let writes = 0
  await page.route('**/api/starter/tenants/alpha/members', async route => {
    if (route.request().method() !== 'POST') return route.continue()
    writes++
    const response = await route.fetch(); expect(response.status()).toBe(200)
    await route.fulfill({ status: 502, contentType: 'text/plain', body: 'Bad Gateway' })
  })
  const dialog = await addThroughUI(page, account)
  const save = dialog.getByRole('button', { name: '添加成员', exact: true })
  await save.click(); await expect(save).toBeDisabled()
  await expect(dialog.getByRole('alert')).toContainText('写入结果未知')
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await expect(save).toBeDisabled()
  await dialog.locator('form').evaluate(form => form.requestSubmit())
  expect(writes).toBe(1)
  expect((await json(page.request, tenantBase + '/members', headers)).filter(row => row.accountId === account.id)).toHaveLength(1)
})

test('fault-injected-live member state waits for row reload before the next audited action', async ({ page }) => {
  const headers = await signIn(page, 'alice', '/starter/members?tenant=alpha')
  const account = await freshAccount(page, headers, 'pending')
  const member = await json(page.request, tenantBase + '/members', headers, 'post', { accountId: account.id, roleIds: [], reason: 'prepare pending state regression' })
  await page.getByRole('button', { name: '刷新', exact: true }).click()
  await memberRow(page, account.displayName).getByRole('button', { name: '成员详情' }).click()
  const drawer = page.getByRole('dialog', { name: '成员详情', exact: true })
  let release, arrived, held = false, completed = false
  const pending = new Promise(resolve => { release = resolve }), reached = new Promise(resolve => { arrived = resolve })
  const pattern = '**/api/starter/tenants/alpha/members?*'
  await page.route(pattern, async route => {
    if (held || route.request().method() !== 'GET') return route.continue()
    held = true
    const response = await route.fetch(); expect(response.status()).toBe(200)
    arrived(); await pending; await route.fulfill({ response })
  })
  const changing = memberState(page, drawer, '停用成员').then(() => { completed = true })
  try {
    await reached
    await expect(drawer.getByRole('button', { name: '启用成员', exact: true })).toBeDisabled()
    await expect(drawer.getByLabel('变更原因', { exact: true })).toBeDisabled()
    expect((await json(page.request, tenantBase + '/members', headers)).find(row => row.id === member.id).enabled).toBe(false)
    // A browser round trip flushes the helper's confirmation-click promise.
    await page.evaluate(() => document.documentElement.tagName)
    expect(completed, 'state action must not return while its row reload is pending').toBe(false)
  } finally {
    release(); await changing; await page.unrouteAll({ behavior: 'wait' })
  }
  await expect(drawer.getByRole('button', { name: '启用成员', exact: true })).toBeEnabled()
  await memberState(page, drawer, '启用成员')
  expect((await json(page.request, tenantBase + '/members', headers)).find(row => row.id === member.id).enabled).toBe(true)
})
