import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createSessionController } from '../../src/starter/session/controller.js'
const fixture = () => { let token = 'a'; let changes = 0; const s = createSessionController({ readToken: () => token, writeToken: (v) => { token = v }, changed: () => changes++ }); return { s, token: () => token, changes: () => changes } }
test('late tenant 401 invalidates once; old session cannot clear or rotate replacement', async () => {
  const { s, token, changes } = fixture(); const a = s.capture(); s.changeView()
  assert.equal(s.invalidate(a), true); const count = changes(); assert.equal(s.invalidate(a), false); assert.equal(changes(), count)
  await s.authenticate(async () => ({ token: 'new' }))
  assert.equal(s.invalidate(a), false); assert.equal(s.rotate(a, 'stale'), false); assert.equal(token(), 'new')
})
test('A B A views reject first A; view navigation preserves session', () => {
  const { s } = fixture(); const a = s.capture(); s.changeView(); s.changeView()
  assert.equal(s.current(a), false); assert.equal(s.sameSession(a), true)
})
test('delayed logout blocks replacement login before it can reach network', async () => {
  const { s } = fixture(); let finish; let called = false
  const logout = s.authenticate(() => new Promise((resolve) => { finish = resolve }))
  await Promise.resolve()
  await assert.rejects(s.authenticate(async () => { called = true }), /仍在进行/)
  assert.equal(called, false); finish(); await logout
  await s.authenticate(async () => ({ token: 'b' }))
})
test('ambiguous logout failure locks authentication until explicit retry', async () => {
  const { s } = fixture(); await assert.rejects(s.authenticate(async () => { throw Error('timeout') }))
  assert.equal(s.allowsRequests(), false)
  await assert.rejects(s.authenticate(async () => ({ token: 'b' })), /结果未知/)
  await s.recoverLogout(async () => ({}))
})
test('a confirmed password change leaves only explicit logout recovery after a gateway failure', async () => {
  const { s, token } = fixture()
  const gateway = Object.assign(Error('gateway'), { response: { status: 503 } })
  await assert.rejects(s.endRevokedSession(async () => { throw gateway }), gateway)
  assert.equal(s.state.status, 'auth-unknown')
  assert.equal(s.allowsRequests(), false)
  let replacements = 0
  await assert.rejects(s.authenticate(async () => { replacements++ }))
  await assert.rejects(s.endRevokedSession(async () => { replacements++ }))
  assert.equal(replacements, 0)
  await s.recoverLogout(async () => ({}))
  assert.equal(token(), '')
  assert.equal(s.state.status, 'unconfirmed')
})

test('accepted local credential rotation advances session without changing view', () => {
  const { s, token } = fixture(); const stamp=s.capture()
  assert.equal(s.rotate(stamp,'rotated'),true)
  assert.equal(token(),'rotated');assert.equal(s.sameSession(stamp),false)
  assert.equal(s.state.viewEpoch,stamp.viewEpoch)
  assert.equal(s.invalidate(stamp),false)
})

test('confirmed external transition clears local credential and blocks competing authentication', async () => {
 const { s, token }=fixture()
 await s.authenticate(async()=>({external:true}))
 assert.equal(token(),'');assert.equal(s.state.mode,'cookie');assert.equal(s.state.status,'redirecting')
 await assert.rejects(s.authenticate(async()=>({token:'unexpected'})))
})

test('confirmed logout persists when replacement login is rejected; old confirmation cannot clear new login', async () => {
 const { s, token }=fixture();let retained
 await assert.rejects(s.authenticate(async(signal)=>{retained=signal.logoutConfirmed;signal.logoutConfirmed();throw Object.assign(Error('bad password'),{response:{status:400}})}))
 assert.equal(token(),'');assert.equal(s.state.status,'unconfirmed')
 await s.authenticate(async()=>({token:'replacement'}))
 assert.throws(()=>retained());assert.equal(token(),'replacement')
})

test('unknown-session recovery only unlocks after serialized successful logout', async () => {
 const { s, token }=fixture()
 await assert.rejects(s.authenticate(async()=>{throw Error('network failure')}))
 await assert.rejects(s.recoverLogout(async()=>{throw Object.assign(Error('server refused logout'),{response:{status:503}})}))
 assert.equal(s.state.status,'auth-unknown');assert.equal(s.allowsRequests(),false);assert.equal(token(),'a')
 let finish;let logouts=0;let replacements=0
 const recovery=s.recoverLogout(()=>{logouts++;return new Promise(resolve=>{finish=resolve})})
 await Promise.resolve()
 await assert.rejects(s.authenticate(async()=>{replacements++;return{token:'too-early'}}))
 await assert.rejects(s.recoverLogout(async()=>{logouts++}))
 assert.equal(replacements,0);assert.equal(logouts,1);assert.equal(s.allowsRequests(),false)
 finish();await recovery
 assert.equal(s.state.status,'unconfirmed');assert.equal(token(),'');assert.equal(replacements,0)
 await s.authenticate(async()=>{replacements++;return{token:'explicit'}})
 assert.equal(replacements,1);assert.equal(token(),'explicit')
})

test('storage changes and focus refresh cannot silently recover an uncertain logout', async () => {
  let token = 'first'
  const s = createSessionController({ readToken: () => token, writeToken: v => { token = v } })
  await assert.rejects(s.authenticate(async () => { throw Error('timeout') }))
  token = 'replacement'
  assert.equal(s.reconcile(), false)
  assert.equal(s.state.status, 'auth-unknown')
  assert.equal(s.allowsRequests(), false)
  let sent = false
  await assert.rejects(s.recoverLogout(async () => { sent = true }), { code: 'account_changed' })
  assert.equal(sent, false)
  assert.equal(token, 'replacement')
})

test('a changed credential during authentication leaves an explicit recovery state and preserves the replacement', async () => {
  let token = 'first'
  const s = createSessionController({ readToken: () => token, writeToken: v => { token = v } })
  const reply = Promise.withResolvers()
  const login = s.authenticate(() => reply.promise)
  token = 'replacement'
  assert.equal(s.reconcile(), false)
  assert.equal(s.state.status, 'auth-changing')
  reply.resolve({ token: 'late' })
  await assert.rejects(login, { code: 'account_changed' })
  assert.equal(s.state.status, 'auth-unknown')
  assert.equal(s.allowsRequests(), false)
  assert.equal(token, 'replacement')
})

test('the account condition follows confirmed authentication, even when a local token coexists with an external cookie', async () => {
  const { s, token } = fixture()
  assert.throws(() => s.accountCondition(), { code: 'account_changed' })
  s.confirm({ authentication: 'oidc', principal: { subject: 'gva:first' } })
  const original = s.capture()
  assert.equal(s.accountCondition(), 'oidc:gva:first')
  s.changeView()
  assert.equal(s.current(original), false)
  assert.equal(s.accountCondition(), 'oidc:gva:first')
  const active = s.capture()
  assert.equal(s.rejectAccount(active), true)
  assert.equal(s.state.status, 'expired')
  assert.equal(s.state.accountChanged, true)
  assert.equal(s.allowsRequests(), false)
  assert.throws(() => s.accountCondition(), { code: 'account_changed' })
  assert.equal(token(), 'a')
  await s.authenticate(async () => ({ token: 'next' }))
  assert.equal(s.state.accountChanged, false)
  assert.throws(() => s.accountCondition(), { code: 'account_changed' })
  s.confirm({ authentication: 'local', principal: { subject: 'gva:next' } })
  assert.equal(s.rejectAccount(active), false)
  assert.equal(token(), 'next')
  assert.equal(s.accountCondition(), 'local:gva:next')
})

test('a failed context read suspends business requests without detaching the confirmed account', () => {
  const { s, token } = fixture()
  const account = { authentication: 'oidc', principal: { subject: 'gva:current' } }
  s.confirm(account)
  const stamp = s.capture()
  s.suspend()
  assert.equal(s.state.status, 'unavailable')
  assert.equal(s.sameSession(stamp), true)
  assert.equal(s.accountCondition(), 'oidc:gva:current')
  assert.equal(token(), 'a')
  s.confirm(account)
  assert.equal(s.state.status, 'ready')
  s.invalidate(stamp)
  s.suspend()
  assert.equal(s.state.status, 'expired')
})

test('logout and its explicit recovery keep the last confirmed account while authentication is locked', async () => {
  for (const revoked of [false, true]) {
    const { s } = fixture()
    s.confirm({ authentication: 'oidc', principal: { subject: 'gva:alice' } })
    const sent = []
    const attempt = async ({ accountMatch } = {}) => { sent.push(accountMatch); if (sent.length === 1) throw Error('unavailable') }
    await assert.rejects(revoked ? s.endRevokedSession(attempt) : s.authenticate(attempt))
    await s.recoverLogout(attempt)
    assert.deepEqual(sent, ['oidc:gva:alice', 'oidc:gva:alice'])
    await s.authenticate(attempt)
    assert.ok(!sent[2])
  }
})

test('a successful password login pins the first profile lookup and restricted password change', async () => {
  for (const nextAction of ['ready', 'changePassword']) {
    const { s } = fixture()
    const accountId = '11111111-1111-4111-8111-111111111111'
    await s.authenticate(async () => ({ token: 'temporary', accountId, nextAction }))
    assert.equal(s.loginCondition(), 'local:gva:' + accountId)
    assert.equal(s.firstPasswordCondition(), nextAction === 'changePassword' ? 'local:gva:' + accountId : '')
    let match
    await s.endRevokedSession(async signal => { match = signal.accountMatch })
    assert.equal(match, 'local:gva:' + accountId)
    assert.ok(!s.loginCondition())
  }
})
