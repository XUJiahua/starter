import test from 'node:test'
import assert from 'node:assert/strict'
import { readdir, readFile } from 'node:fs/promises'
import { join } from 'node:path'
import { messages } from '../../src/starter/locales/messages.js'
import { auditActionCodes, auditGroupIds, auditGroupOf, auditActionGroupCodes } from '../../src/starter/audit-groups.js'
import { passwordHint, passwordBytes } from '../../src/starter/password-hint.js'
const root = new URL('../../src/', import.meta.url).pathname
test('every audit code has a label in both languages and lands in exactly one group', () => {
  for (const code of auditActionCodes) for (const language of Object.keys(messages)) assert.ok(Object.hasOwn(messages[language], `identity.auditAction.${code}`), `${language}/${code}`)
  const groups = auditActionGroupCodes(), placed = groups.flatMap(group => group.codes)
  assert.deepEqual([...placed].sort(), [...auditActionCodes].sort())
  assert.equal(new Set(placed).size, placed.length)
  for (const group of groups) for (const language of Object.keys(messages)) assert.ok(Object.hasOwn(messages[language], `identity.auditGroup.${group.id}`))
  assert.equal(auditGroupOf('something.new'), 'other')
  for (const code of ['workorders.create', 'workorders.update', 'workorders.delete']) {
    assert.ok(auditActionCodes.includes(code))
    assert.equal(auditGroupOf(code), 'business')
  }
  assert.ok(auditGroupIds.includes('other'))
})
test('password hint follows the server byte rule and says characters only for ASCII', () => {
  assert.deepEqual(passwordHint(''), { ok: false, key: 'identity.password.rule', params: {} })
  assert.deepEqual(passwordHint('abcde'), { ok: false, key: 'identity.password.moreChars', params: { n: 7 } })
  assert.equal(passwordHint('a'.repeat(12)).ok, true)
  assert.equal(passwordHint('a'.repeat(72)).ok, true)
  assert.deepEqual(passwordHint('a'.repeat(73)), { ok: false, key: 'identity.password.overChars', params: { n: 1 } })
  assert.equal(passwordBytes('密码'), 6)
  assert.deepEqual(passwordHint('密码'), { ok: false, key: 'identity.password.moreBytes', params: { n: 6 } })
  assert.equal(passwordHint('密'.repeat(25)).key, 'identity.password.overBytes')
  assert.equal(passwordHint('abcdefghijkl\u0007').key, 'identity.password.control')
})
test('platform pages have titles and descriptions in both languages', async () => {
  // The module index imports Vue components lazily, so read the declarations as text.
  const source = await readFile(join(root, 'starter/modules/index.js'), 'utf8')
  const page = name => source.match(new RegExp(`\\{ name: '${name}',[^\\n]*?component:`))?.[0] || ''
  for (const name of ['StarterAccount', 'StarterPlatformAccounts', 'StarterPlatformTenants', 'StarterPlatformProviders', 'StarterPlatformAudit', 'StarterTenantSettings', 'StarterTenantAudit']) {
    assert.match(page(name), /titles: \{ 'zh-CN': '[^']+', 'en-US': '[A-Za-z][^']*' \}/, name)
  }
  for (const name of ['StarterPlatformAccounts', 'StarterPlatformTenants', 'StarterPlatformProviders', 'StarterPlatformAudit']) {
    assert.match(page(name), /descriptions: \{ 'zh-CN': '[^']+', 'en-US': '[A-Za-z][^']*' \}/, name)
  }
})
test('in-scope identity files hold no hard-coded Chinese outside comments', async () => {
  const targets = ['view/starter/home.vue', 'view/starter/members.vue', 'view/starter/identity', 'components/starter/identity', 'starter/identity.js', 'starter/context.js']
  const files = []
  async function visit(path) {
    const full = join(root, path)
    let entries
    try { entries = await readdir(full, { withFileTypes: true }) } catch { files.push(full); return }
    for (const entry of entries) await visit(join(path, entry.name))
  }
  for (const target of targets) await visit(target)
  assert.ok(files.length >= 14)
  for (const file of files) {
    const text = (await readFile(file, 'utf8')).replace(/<!--[\s\S]*?-->/g, '').replace(/\/\*[\s\S]*?\*\//g, '').replace(/^\s*\/\/.*$/gm, '')
    assert.ok(!/[\u4e00-\u9fff]/.test(text), `${file}: ${text.match(/.{0,20}[\u4e00-\u9fff].{0,20}/)?.[0]}`)
  }
})
test('built-in platform role label follows the seeded name and the interface language', async () => {
  const server = await readFile(new URL('../../../server/internal/starter/identityadmin/governance.go', import.meta.url), 'utf8')
  assert.ok(server.includes(`Name: "${messages['zh-CN']['identity.role.platformAdmin']}"`), 'zh-CN label must equal the seeded platform role name')
  assert.equal(messages['en-US']['identity.role.platformAdmin'], 'Platform administrator')
})
