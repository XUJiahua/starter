import test from 'node:test'
import assert from 'node:assert/strict'
import { readListQuery } from '../../src/starter/list-query.js'
test('list URL restores bounded query without forwarding tenant as identity', () => {
  assert.deepEqual(readListQuery({ tenant: 'alpha', q: 'literal %_', sort: 'name', offset: '20' }, ['id', 'name']), { query: { q: 'literal %_', sort: 'name', direction: 'asc' }, offset: 20 })
})
test('invalid URL state never silently resets query or accepts hidden identity hints', () => {
  for (const query of [{ q: ['x', 'y'] }, { offset: '-1' }, { offset: '100001' }, { offset: '2.5' }, { offset: ' ' }, { sort: 'ownerId' }, { direction: 'DESC' }, { owner: 'gva:forged' }, { q: ' padded' }, { q: 'x\n' }]) assert.throws(() => readListQuery(query, ['id', 'name']), { queryInvalid: true })
})
test('declared enum and boolean filters round trip raw values without prototype or identity hints', () => {
  const filters = { status: ['open', 'constructor'], enabled: ['true', 'false'] }
  const state = readListQuery({ tenant: 'alpha', 'filter.status': 'constructor', 'filter.enabled': 'false' }, ['id'], filters)
  assert.equal(state.query['filter.enabled'], 'false')
  assert.equal(state.query['filter.status'], 'constructor')
  for (const query of [{ 'filter.owner': 'gva:forged' }, { 'filter.enabled': '0' }, { 'filter.status': '__proto__' }, { sort: '' }, { direction: '' }]) assert.throws(() => readListQuery(query, ['id'], filters), { queryInvalid: true })
})
test('missing pagination metadata never masquerades as the end of an authorized dataset', async () => {
  const { readPage } = await import('../../src/starter/records.js')
  assert.deepEqual(readPage({ data: [], meta: { limit: 20, offset: 0, hasMore: false } }), { rows: [], hasMore: false, count: null })
  for (const response of [{ data: [] }, { data: [], meta: { limit: 20, offset: 20, hasMore: false } }, { data: [], meta: { limit: 20, offset: 0, hasMore: 'false' } }]) assert.throws(() => readPage(response), { invalidResponse: true })
})


test('invalid display identifiers remain distinguishable without producing broken deep links', async () => {
  const { validRecordId } = await import('../../src/starter/records.js')
  assert.equal(validRecordId('98e6e454-c512-4287-b0af-9e2093e71ea3'), true)
  for (const id of ['', 'long-id-'.repeat(40), '00000000-0000-0000-0000-000000000000', null]) assert.equal(validRecordId(id), false)
})

test('list query applies the declared default sort only when the URL has none', () => {
  const defaults = { sort: 'updatedAt', direction: 'desc' }
  assert.deepEqual(readListQuery({}, ['id', 'updatedAt'], {}, defaults).query, { q: '', sort: 'updatedAt', direction: 'desc' })
  assert.deepEqual(readListQuery({ sort: 'id', direction: 'asc' }, ['id', 'updatedAt'], {}, defaults).query, { q: '', sort: 'id', direction: 'asc' })
  assert.deepEqual(readListQuery({}, ['id']).query, { q: '', sort: 'id', direction: 'asc' })
})

test('list metadata count is optional, validated when present and never trusted for paging', async () => {
  const { readPage } = await import('../../src/starter/records.js')
  const base = { limit: 20, offset: 0, hasMore: false }
  assert.deepEqual(readPage({ data: [], meta: { ...base, count: 0, countCapped: false } }).count, { value: 0, capped: false })
  assert.deepEqual(readPage({ data: [], meta: { ...base, count: 1000, countCapped: true } }).count, { value: 1000, capped: true })
  assert.equal(readPage({ data: [], meta: base }).count, null)
  for (const bad of [{ count: -1, countCapped: false }, { count: 1.5, countCapped: false }, { count: '3', countCapped: false }, { count: 3 }, { countCapped: true }]) {
    assert.throws(() => readPage({ data: [], meta: { ...base, ...bad } }))
  }
})
