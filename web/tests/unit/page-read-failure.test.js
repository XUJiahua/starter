import test from 'node:test'
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import vm from 'node:vm'
import { readPage } from '../../src/starter/records.js'

// Execute the actual renderer load function, without the outer router's epoch
// remount masking its local stale-record behavior. This is not a live E2E claim.
const consumers = ['src/starter/crud.js']
for (const file of consumers) test(`R1 SP2 actual renderer load clears failed-page records: ${file}`, async () => {
  const source = await readFile(new URL('../../' + file, import.meta.url), 'utf8')
  // Shared useCrudPage keeps loadList indented inside the composable.
  const loadSource = (source.match(/async function load\(\) \{[\s\S]*?\n\}/) || source.match(/async function loadList\(\) \{[\s\S]*?\n {2}\}/))?.[0]
  assert.ok(loadSource)
  const ref = value => ({ value })
  const failure = new Error('synthetic read failure')
  let mode = 'failure', calls = 0
  const next = Array.from({ length: 20 }, (_, i) => ({ id: 'next-' + i }))
  const list = async () => { calls++; if (mode === 'failure') throw failure; return { data: next, meta: { limit: 20, offset: 20, hasMore: true } } }
  const scope = { available: ref(true), tenant: ref('alpha'), canRead: ref(true), loading: ref(false), failure: ref(null), detail: ref(null), isDetail: ref(false), requestId: 0,
    route: { query: { offset: '20' }, params: {} }, sortFields: ['id'], filterOptions: {}, filterValues: ref({}),
    offset: ref(0), searchText: ref(''), sortField: ref('id'), direction: ref('asc'), rows: ref(Array.from({ length: 20 }, (_, i) => ({ id: 'old-' + i }))), count: ref(null), hasMore: ref(true),
    readListQuery: () => ({ offset: 20, query: { q: '', sort: 'id', direction: 'asc' } }), api: { list }, options: { api: { list }, recordValue: row => row, sortFields: ['id'] }, listLoading: ref(false), listLoaded: ref(false), showList: ref(true), defaultSort: { sort: 'id', direction: 'asc' }, PAGE_SIZE: 20, listRequest: 0, returnFocusId: '', listCustomers: list, readPage, customerRecord: row => row, recordValue: row => row }
  scope.readQuery = () => { scope.offset.value = 20; return scope.readListQuery() }
  const load = vm.runInNewContext('(' + loadSource + ')', scope)
  await load()
  assert.equal(calls, 1); assert.equal(scope.failure.value.err, failure)
  assert.equal(scope.rows.value.length, 0, 'previous-page rows must not be displayed as the failed requested page')
  assert.equal(scope.hasMore.value, false, 'failed page must not expose stale Next availability')
  mode = 'success'; await load()
  assert.equal(calls, 2); assert.equal(scope.rows.value.length, 20); assert.equal(scope.rows.value[0].id, 'next-0'); assert.equal(scope.offset.value, 20); assert.equal(scope.hasMore.value, true)
})

test('shared list loader drops a stale response when a newer query starts first', async () => {
  const source = await readFile(new URL('../../src/starter/crud.js', import.meta.url), 'utf8')
  const loadSource = source.match(/async function loadList\(\) \{[\s\S]*?\n {2}\}/)[0]
  const ref = value => ({ value })
  const resolvers = []
  const list = (tenant, offset, query) => new Promise(resolve => resolvers.push(() => resolve({ data: [{ id: query.q }], meta: { limit: 20, offset: 0, hasMore: false } })))
  let q = 'old'
  const scope = { available: ref(true), tenant: ref('alpha'), canRead: ref(true), showList: ref(true), listLoading: ref(false), listLoaded: ref(false), failure: ref(null), rows: ref([]), count: ref(null), hasMore: ref(false),
    isDetail: ref(false), returnFocusId: '', listRequest: 0, PAGE_SIZE: 20, readPage, options: { api: { list }, recordValue: row => row },
    readQuery: () => ({ offset: 0, query: { q, sort: 'id', direction: 'asc' } }) }
  const load = vm.runInNewContext('(' + loadSource + ')', scope)
  const first = load(); q = 'new'; const second = load()
  resolvers[1](); await second
  resolvers[0](); await first
  assert.deepEqual(scope.rows.value.map(row => row.id), ['new'])
  assert.equal(scope.listLoading.value, false)
})
