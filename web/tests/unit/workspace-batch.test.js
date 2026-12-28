import assert from 'node:assert/strict'
import test from 'node:test'
import { previewStatus, applyStatus, planStatus } from '../../src/starter/modules/workorders/status.js'
import { readSelection, transferText } from '../../src/starter/workspace-batch.js'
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
  status: 'closed', options,
  entries: rows.map(row => [row.id, { version: row.version }]), tenant,
  current: () => true, verifyAccount: async () => true, allowed: () => true, progress() {}, recordValue: row => row,
  get: async (target, id) => ({ data: rows.find(row => row.id === id && row.tenantId === target) }),
  submit: async (target, items) => ({ data: { updated: items.length, skipped: 0, remaining: 0 } })
}

test('a credential replacement stops the very next request before any storage event or focus refresh', async () => {
  let token = 'first'
  const session = createSessionController({ readToken: () => token, writeToken: value => { token = value } })
  session.confirm({ authentication: 'local', principal: { subject: 'gva:first' } })
  const stamp = session.capture()
  const current = () => session.current(stamp)
  const calls = []
  const changes = planStatus(rows, 'closed', options)
  const result = await applyStatus({ ...base, changes, current, submit: async (...args) => {
    calls.push(session.token())
    token = 'replacement'
    return base.submit(...args)
  } })
  assert.deepEqual(calls, ['first'])
  assert.equal(result.done, 3) // the submitted command may finish under the original identity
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
  const text = csv => transferText(data, columns, value => value, 'Owner', csv, ['name', 'phone'])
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

test('the command checks the complete selection with one request and validates the ordered result', async () => {
  const calls = []
  const preview = async (space, items) => { calls.push([space, items]); return { data: rows } }
  assert.deepEqual(await previewStatus({ ...base, preview }), rows)
  assert.deepEqual(calls, [[tenant, rows.map(({ id, version }) => ({ id, version }))]])
  for (const invalid of [[], rows.slice(1), rows.toReversed(), [...rows, rows[0]],
    ...[{ tenantId: 'beta' }, { version: 5 }, { status: 'foreign' }, { title: 5 }, { ownerId: null }].map(diff => [{ ...rows[0], ...diff }, ...rows.slice(1)])]) {
    await assert.rejects(previewStatus({ ...base, preview: async () => ({ data: invalid }) }))
  }
  await assert.rejects(previewStatus({ ...base, preview, allowed: row => row !== rows[1] }), { reason: 'denied' })
  const stale = async () => { throw Object.assign(new Error(), { response: { status: 409 } }) }
  await assert.rejects(previewStatus({ ...base, preview: stale }), { reason: 'changed' })
  for (const entries of [[], Array(101).fill(base.entries[0]), [...base.entries, base.entries[0]], [['bad', { version: 2 }]], [[rows[0].id, { version: 0 }]]]) {
    await assert.rejects(previewStatus({ ...base, entries, preview }))
  }
  assert.equal(calls.length, 2)
})

test('a status plan skips identical states and never submits unrelated fields or changes', async () => {
  assert.equal(planStatus(rows, 'open', options).length, 0)
  assert.throws(() => planStatus(rows, 'unknown', options), { invalidResponse: true })
  assert.throws(() => planStatus([{ ...rows[0], status: 'future' }], 'closed', options))
  const changes = planStatus([{ ...rows[0], title: ' keep whitespace ' }, { ...rows[1], status: 'closed' }, rows[2]], 'closed', options)
  const calls = []
  const submit = async (...args) => { calls.push(args); return { data: { updated: 2, skipped: 0, remaining: 0 } } }
  assert.deepEqual(await applyStatus({ ...base, changes, submit }), { done: 2, skipped: 0, remaining: 0 })
  assert.deepEqual(calls, [[tenant, [rows[0], rows[2]].map(({ id, version }) => ({ id, version })), 'closed']])
})

const changes = planStatus(rows, 'closed', options)
test('a failed live account probe stops before the next read or write, without a false unknown mutation', async () => {
  let checks = 0, calls = 0
  const verifyAccount = async () => ++checks === 1
  await assert.rejects(readSelection({
    ...base, verifyAccount, get: (...args) => { calls++; return base.get(...args) }
  }), { reason: 'stopped' })
  assert.equal(calls, 1)
  const noRequest = () => { calls++ }
  await assert.rejects(previewStatus({ ...base, verifyAccount, preview: noRequest }), { reason: 'stopped' })
  const result = await applyStatus({ ...base, changes, verifyAccount, submit: noRequest })
  assert.equal(calls, 1)
  assert.equal(result.reason, 'stopped')
})

test('a changed session, tenant, or row permission stops the command before it is sent', async () => {
  for (const invalid of ['context', 'tenant', 'permission', 'duringProbe']) {
    let writes = 0, active = invalid !== 'context'
    const result = await applyStatus({
      ...base, changes, tenant: invalid === 'tenant' ? 'beta' : tenant, current: () => active,
      allowed: row => invalid !== 'permission' || row === rows[0],
      verifyAccount: async () => { if (invalid === 'duringProbe') active = false; return true },
      submit: async () => { writes++ }
    })
    assert.equal(result.reason, 'stopped')
    assert.equal(writes, 0)
  }
})

test('the first refusal reports only a verified prefix, without a second command', async () => {
  for (const status of [409, 403, 404, 500, 503]) {
    let calls = 0
    const submit = async () => {
      calls++
      const data = { code: status, progress: { updated: 1, skipped: 0, remaining: 1 } }
      throw Object.assign(new Error(), { response: { status, data } })
    }
    const result = await applyStatus({ ...base, changes, submit })
    assert.equal(calls, 1)
    assert.equal(result.reason, status >= 500 ? 'uncertain' : status === 409 ? 'conflict' : 'rejected')
    assert.equal(result.row?.id, status === 409 ? rows[1].id : undefined)
    assert.deepEqual([result.done, result.skipped, result.remaining], [1, 0, 1])
  }
})

test('only documented pre-command refusals establish a rejection without progress', async () => {
  for (const [status, key] of [[400, 'invalid_request'], [412, 'account_changed']]) {
    const response = { status, data: { code: status, error: { key } } }
    const submit = async () => { throw Object.assign(new Error(), { response }) }
    const result = await applyStatus({ ...base, changes, submit })
    assert.equal(result.reason, 'rejected')
    assert.equal(result.done, undefined)
    response.data.progress = null
    assert.equal((await applyStatus({ ...base, changes, submit })).reason, 'uncertain')
  }
})

test('lost and malformed replies never invent counts, name a failed row, or replay the command', async () => {
  for (const value of [null, { data: { updated: 3, skipped: -1, remaining: 1 } },
    { data: { updated: 1, skipped: 0, remaining: 2 } }, { data: rows[0] },
    { status: 403 }, { status: 403, data: { code: 403, error: { key: 'forbidden' } } },
    { status: 403, data: { code: 403, progress: { updated: 1, skipped: 0, remaining: 0 } } },
    { status: 403, data: { code: 409, progress: { updated: 1, skipped: 0, remaining: 1 } } },
    { status: 500 }, { status: 409, data: { code: 409, progress: { updated: 2, skipped: 0, remaining: 1 } } }]) {
    let calls = 0
    const result = await applyStatus({ ...base, changes, submit: async () => {
      calls++
      if (!value) throw new Error('lost reply')
      if (value.status) throw Object.assign(new Error(), { response: value })
      return value
    } })
    assert.equal(result.reason, 'uncertain')
    assert.equal(result.done, undefined)
    assert.equal(result.row, undefined)
    assert.equal(calls, 1)
  }
})
