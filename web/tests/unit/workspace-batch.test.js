import assert from 'node:assert/strict'
import test from 'node:test'
import { applyStatus, planStatus, readSelection, transferText } from '../../src/starter/workspace-batch.js'
import { createSessionController } from '../../src/starter/session/controller.js'

const tenant = 'alpha'
const rows = [1, 2, 3].map(n => ({
  id: '00000000-0000-0000-0000-00000000000' + n, tenantId: tenant, ownerId: 'private',
  title: 'Order ' + n, urgent: n === 2, priority: n, version: 4, status: 'open'
}))
const options = {
  filterOptions: { status: ['open', 'in_progress', 'closed'] },
  toForm: ({ title, status, priority, urgent }) => ({ title, status, priority, urgent }),
  validate: values => ({ values: { ...values, title: values.title.trim() }, errors: [] })
}
const base = {
  entries: rows.map(row => [row.id, { version: row.version }]), tenant,
  current: () => true, verifyAccount: async () => true, allowed: () => true, progress() {}, recordValue: row => row,
  get: async (target, id) => ({ data: rows.find(row => row.id === id && row.tenantId === target) }),
  update: async (target, row, values) => ({ data: { ...row, ...values, version: row.version + 1 } })
}

test('a credential replacement stops the very next request before any storage event or focus refresh', async () => {
  let token = 'first'
  const session = createSessionController({ readToken: () => token, writeToken: value => { token = value } })
  session.confirm({ authentication: 'local', principal: { subject: 'gva:first' } })
  const stamp = session.capture()
  const current = () => session.current(stamp)
  const calls = []
  const changes = planStatus(rows, 'closed', options)
  const result = await applyStatus({ ...base, changes, current, update: async (...args) => {
    calls.push(session.token())
    token = 'replacement'
    return base.update(...args)
  } })
  assert.deepEqual(calls, ['first'])
  assert.deepEqual(result, { done: 1, reason: 'stopped' })
  assert.equal(session.invalidate(stamp), false)
  assert.equal(session.rotate(stamp, 'late'), false)
  assert.equal(token, 'replacement')
  assert.equal(session.reconcile(), true)
  assert.equal(current(), false)
  session.confirm({ authentication: 'local', principal: { subject: 'gva:replacement' } })
  const next = session.capture()
  await assert.rejects(readSelection({ ...base, current: () => session.current(next), get: async (...args) => {
    calls.push(session.token())
    token = ''
    return base.get(...args)
  } }), { reason: 'stopped' })
  assert.deepEqual(calls, ['first', 'replacement'])
})

test('CSV quotes literal fields, shields formulas and never exports hidden identifiers', () => {
  const columns = ['id', 'name', 'phone', 'version', 'ownerId', 'updatedAt'].map(key => ({ key, label: key }))
  const data = [
    { ...rows[0], name: '=X,"雪"', phone: '+86 010', owner: '  @user' },
    { ...rows[1], name: '分部\t=SUM()', phone: '\u200e－42', owner: '-owner' }
  ]
  const text = csv => transferText(data, columns, value => value, 'Owner', csv)
  assert.equal(text(true), `"name","phone","Owner"\r\n"'=X,""雪""","'+86 010","'  @user"\r\n"分部\t=SUM()","'\u200e－42","'-owner"`)
  assert.equal(text(false), `name\tphone\tOwner\n'=X,"雪"\t'+86 010\t'  @user\n分部 =SUM()\t'\u200e－42\t'-owner`)
  assert.equal(data[0].phone, '+86 010')
})

test('each selected row must still be readable at the selected version and in the same tenant', async () => {
  assert.deepEqual(await readSelection(base), rows)
  for (const changed of [{ id: rows[2].id }, { tenantId: 'beta' }, { version: 5 }]) {
    let calls = 0
    await assert.rejects(readSelection({ ...base, get: async () => ({ data: ++calls === 1 ? rows[0] : { ...rows[1], ...changed } }) }),
      error => error.invalidResponse || error.reason === 'changed')
    assert.equal(calls, 2)
  }
  await assert.rejects(readSelection({ ...base, allowed: row => row.id !== rows[1].id }), { reason: 'denied' })
  await assert.rejects(readSelection({ ...base, entries: [['bad/id', { version: 4 }]] }), { invalidResponse: true })
})

test('a scope change while a read is in flight drops its result and cancels the rest', async () => {
  let active = true, reads = 0
  await assert.rejects(readSelection({
    ...base, current: () => active, get: async () => { reads++; active = false; return { data: rows[0] } }
  }), { reason: 'stopped' })
  assert.equal(reads, 1)
})

test('a status plan skips no-ops and rejects invalid enums or implicit edits to unrelated fields', () => {
  assert.equal(planStatus(rows, 'open', options).length, 0)
  assert.throws(() => planStatus(rows, 'unknown', options), { invalidResponse: true })
  for (const invalid of [{ title: ' title ' }, { status: 'future' }]) {
    assert.throws(() => planStatus([...rows, { ...rows[0], ...invalid }], 'closed', options), { reason: 'changed' })
  }
  assert.deepEqual(planStatus(rows, 'closed', options)[1].values, { title: 'Order 2', status: 'closed', priority: 2, urgent: true })
})

const changes = planStatus(rows, 'closed', options)
test('a failed live account probe stops before the next read or write, without a false unknown mutation', async () => {
  let checks = 0, calls = 0
  const verifyAccount = async () => ++checks === 1
  await assert.rejects(readSelection({
    ...base, verifyAccount, get: (...args) => { calls++; return base.get(...args) }
  }), { reason: 'stopped' })
  assert.equal(calls, 1)
  checks = 0
  const result = await applyStatus({
    ...base, changes, verifyAccount, update: (...args) => { calls++; return base.update(...args) }
  })
  assert.equal(calls, 2)
  assert.deepEqual(result, { done: 1, reason: 'stopped' })
})

test('a changed session, tenant, or row permission stops the sequence before the next write', async () => {
  for (const invalid of ['context', 'tenant', 'permission']) {
    let writes = 0
    const result = await applyStatus({
      ...base, changes, tenant: invalid === 'tenant' ? 'beta' : tenant,
      current: () => invalid !== 'context' || writes === 0,
      allowed: row => invalid !== 'permission' || row === rows[0],
      update: async (...args) => { writes++; return base.update(...args) }
    })
    assert.equal(result.reason, 'stopped')
    assert.equal(writes, invalid === 'tenant' ? 0 : 1)
    assert.equal(result.done, writes)
  }
})

test('one failure stops all subsequent writes and identifies the exact unconfirmed row', async () => {
  for (const [kind, reason] of [[409, 'conflict'], [403, 'rejected'], [500, 'uncertain'], ['lost', 'uncertain'], ['malformed', 'uncertain'], ['owner', 'uncertain']]) {
    const sent = []
    const result = await applyStatus({
      ...base, changes,
      update: async (target, row, values) => {
        sent.push(row.id)
        if (sent.length === 1) return base.update(target, row, values)
        if (kind === 'malformed') return { data: row }
        if (kind === 'owner') return { data: { ...row, ...values, version: row.version + 1, ownerId: 'different' } }
        if (kind === 'lost') throw new Error('lost response')
        throw Object.assign(new Error(), { response: { status: kind } })
      }
    })
    assert.equal(result.reason, reason)
    assert.equal(result.row.id, rows[1].id)
    assert.deepEqual(sent, [rows[0].id, rows[1].id])
    assert.equal(result.done, 1)
  }
})
