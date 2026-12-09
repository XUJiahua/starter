import { test, expect } from '@playwright/test'

async function signIn(page, username = 'alice') {
  await page.goto('/#/starter/projects')
  await expect(page).toHaveURL(/#\/login/)
  await page.getByPlaceholder('请输入用户名').fill(username)
  await page.getByPlaceholder('请输入密码', { exact: true }).fill((process.env.STARTER_E2E_PASSWORD || 'starter-e2e-password'))
  await page.getByRole('button', { name: /登\s*录/ }).click()
  await expect(page.getByRole('heading', { name: '项目管理' })).toBeVisible()
  await page.goto('/#/starter/attachments')
  await expect(page.getByRole('heading', { name: '业务附件' })).toBeVisible()
}
const row = (page, name) => page.getByRole('row').filter({ has: page.getByRole('link', { name, exact: true }) })
// Row actions live in a per-record menu whose trigger names the record.
async function openMenu(page, name) { await page.getByRole('button', { name: `“${name}”的更多操作`, exact: true }).filter({ visible: true }).click() }
const menuItem = (page, name) => page.getByRole('menuitem', { name, exact: true }).filter({ visible: true })
const headers = async (page) => ({ 'x-token': await page.evaluate(() => localStorage.getItem('token')) })
async function downloadedBytes(page, target, filename) {
  const pending = page.waitForEvent('download')
  await expect(target).toBeVisible()
  await openMenu(page, filename); await menuItem(page, '下载').click()
  const download = await pending
  expect(download.suggestedFilename()).toBe(filename)
  const stream = await download.createReadStream()
  const chunks = []
  for await (const chunk of stream) chunks.push(chunk)
  return Buffer.concat(chunks).toString('utf8')
}

test('mapped legacy bytes stay private; owner uploads, downloads, renames, revokes and switches tenant', async ({ page }) => {
  await signIn(page)
  await expect(row(page, 'Imported private.txt')).toBeVisible()
  await expect(row(page, 'Bob attachment.txt')).toHaveCount(0)
  await expect(row(page, 'Beta attachment.txt')).toHaveCount(0)
  expect(await downloadedBytes(page, row(page, 'Imported private.txt'), 'Imported private.txt')).toBe('Reviewed legacy attachment bytes\n')
  // Choosing a file uploads it; the labelled native input is the control.
  await page.getByLabel('上传附件', { exact: true }).setInputFiles({ name: '浏览器.txt', mimeType: 'text/plain', buffer: Buffer.from('Browser upload bytes') })
  await expect(row(page, '浏览器.txt')).toBeVisible()
  expect(await downloadedBytes(page, row(page, '浏览器.txt'), '浏览器.txt')).toBe('Browser upload bytes')
  await openMenu(page, '浏览器.txt'); await menuItem(page, '重命名').click()
  await page.getByRole('dialog').getByRole('textbox', { name: '文件名称' }).fill('Renamed browser.txt')
  await page.getByRole('dialog').getByRole('button', { name: '保存', exact: true }).click()
  await expect(page.getByRole('dialog')).not.toBeVisible()
  await expect(row(page, 'Renamed browser.txt')).toBeVisible()
  const list = await (await page.request.get('/api/starter/tenants/alpha/attachments', { headers: await headers(page) })).json()
  const created = list.data.find((file) => file.name === 'Renamed browser.txt')
  await openMenu(page, 'Renamed browser.txt'); await menuItem(page, '撤销').click()
  await expect(page.getByRole('dialog')).toContainText('Renamed browser.txt')
  await page.getByRole('dialog').getByRole('button', { name: '撤销', exact: true }).click()
  await expect(page.getByRole('status').filter({ hasText: '已撤销附件“Renamed browser.txt”。' })).toBeVisible()
  await expect(row(page, 'Renamed browser.txt')).toHaveCount(0)
  expect((await page.request.get(`/api/starter/tenants/alpha/attachments/${created.id}/content`, { headers: await headers(page) })).status()).toBe(404)
  const select = page.getByRole('combobox', { name: '当前租户' })
  await select.press('Enter')
  await page.getByRole('option', { name: 'beta', exact: true }).click()
  await expect(row(page, 'Beta attachment.txt')).toBeVisible()
  await expect(row(page, 'Imported private.txt')).toHaveCount(0)
})

test('tenant reader downloads but cannot upload, rename or revoke', async ({ page }) => {
  await signIn(page, 'reader')
  await expect(row(page, 'Imported private.txt')).toBeVisible()
  await expect(row(page, 'Bob attachment.txt')).toBeVisible()
  await expect(page.getByLabel('上传附件', { exact: true })).toBeDisabled()
  await openMenu(page, 'Imported private.txt')
  for (const name of ['重命名', '撤销']) await expect(menuItem(page, name)).toBeDisabled()
  await expect(menuItem(page, '下载')).toBeEnabled()
  await page.keyboard.press('Escape')
  expect(await downloadedBytes(page, row(page, 'Imported private.txt'), 'Imported private.txt')).toBe('Reviewed legacy attachment bytes\n')
  const denied = await page.request.post('/api/starter/tenants/alpha/attachments', { headers: await headers(page), multipart: { file: { name: 'denied.txt', mimeType: 'text/plain', buffer: Buffer.from('deny') } } })
  expect(denied.status()).toBe(403)
})

test('platform operator receives no implicit business attachment access', async ({ page }) => {
  await signIn(page, 'operator')
  await expect(page.getByText('403：没有此租户的页面访问权限')).toBeVisible()
  await expect(page.getByLabel('上传附件', { exact: true })).toHaveCount(0)
  expect((await page.request.get('/api/starter/tenants/alpha/attachments', { headers: await headers(page) })).status()).toBe(403)
})

test('stale attachment editor refreshes without overwriting the newer version', async ({ page }) => {
  await signIn(page)
  const auth = await headers(page)
  const prepared = await page.request.post('/api/starter/tenants/alpha/attachments', { headers: auth, multipart: { file: { name: 'Stale original.txt', mimeType: 'text/plain', buffer: Buffer.from('stale version bytes') } } })
  expect(prepared.status()).toBe(200)
  const original = (await prepared.json()).data
  await page.getByRole('button', { name: '刷新数据', exact: true }).click()
  await openMenu(page, original.name); await menuItem(page, '重命名').click()
  const newer = await page.request.patch(`/api/starter/tenants/alpha/attachments/${original.id}`, { headers: auth, data: { name: 'Newer name.txt', version: original.version } })
  expect(newer.status()).toBe(200)
  await page.getByRole('dialog').getByRole('textbox', { name: '文件名称' }).fill('Must not overwrite.txt')
  await page.getByRole('dialog').getByRole('button', { name: '保存', exact: true }).click()
  await expect(page.getByRole('dialog').getByRole('textbox', { name: '文件名称' })).toHaveValue('Must not overwrite.txt')
  await expect(page.getByRole('dialog').getByText('版本已变化。输入已保留，请刷新并重新确认后操作。')).toBeVisible()
  await page.getByRole('dialog').getByRole('button', { name: '取消', exact: true }).click()
  // Cancelling a dirty editor asks before discarding the input.
  await page.getByRole('dialog').filter({ has: page.getByRole('button', { name: '继续编辑', exact: true }) }).getByRole('button', { name: '离开', exact: true }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await page.getByRole('button', { name: '刷新数据', exact: true }).click()
  await expect(row(page, 'Newer name.txt')).toBeVisible()
  const latest = (await (await page.request.get(`/api/starter/tenants/alpha/attachments/${original.id}`, { headers: auth })).json()).data
  expect(latest).toMatchObject({ name: 'Newer name.txt', version: original.version + 1 })
})
