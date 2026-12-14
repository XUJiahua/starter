import test from 'node:test'
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import vm from 'node:vm'
import { readPage } from '../../src/starter/records.js'

// Execute the actual renderer load function, without the outer router's epoch
// remount masking its local stale-record behavior. This is not a live E2E claim.
const consumers = ['src/starter/crud.js']
test('returning to the list clears a pending detail loader even after its stale response ends', async () => {
  const source = await readFile(new URL('../../src/starter/crud.js', import.meta.url), 'utf8')
  const loadSource = source.match(/async function loadDetail\(\) \{[\s\S]*?\n {2}\}/)[0]
  const ref = value => ({ value })
  const response = Promise.withResolvers()
  const scope = { detailRequest: 0, isDetail: ref(true), detail: ref(null), detailLoading: ref(false), focusedDetailId: '',
    available: ref(true), tenant: ref('alpha'), canRead: ref(true), rows: ref([]), routeId: ref('pending'),
    options: { api: { get: () => response.promise } }, recordValue: row => row }
  const load = vm.runInNewContext('(' + loadSource + ')', scope)
  const pending = load()
  assert.equal(scope.detailLoading.value, true)
  scope.isDetail.value = false
  await load()
  assert.equal(scope.detailLoading.value, false)
  response.resolve({ data: { id: 'pending' } })
  await pending
  assert.equal(scope.detail.value, null)
  assert.equal(scope.detailLoading.value, false)
})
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
    readListQuery: () => ({ offset: 20, query: { q: '', sort: 'id', direction: 'asc' } }), api: { list }, recordValue: row => row, options: { api: { list }, recordValue: row => row, sortFields: ['id'] }, listLoading: ref(false), listLoaded: ref(false), showList: ref(true), defaultSort: { sort: 'id', direction: 'asc' }, PAGE_SIZE: 20, listRequest: 0, returnFocusId: '', listCustomers: list, readPage, customerRecord: row => row }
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
    isDetail: ref(false), returnFocusId: '', listRequest: 0, PAGE_SIZE: 20, readPage, recordValue: row => row, options: { api: { list }, recordValue: row => row },
    readQuery: () => ({ offset: 0, query: { q, sort: 'id', direction: 'asc' } }) }
  const load = vm.runInNewContext('(' + loadSource + ')', scope)
  const first = load(); q = 'new'; const second = load()
  resolvers[1](); await second
  resolvers[0](); await first
  assert.deepEqual(scope.rows.value.map(row => row.id), ['new'])
  assert.equal(scope.listLoading.value, false)
})

test('drawer animation completion never steals focus from a field already being used', async () => {
  const source = await readFile(new URL('../../src/components/starter/StarterRecordEditor.vue', import.meta.url), 'utf8')
  const focusSource = source.match(/function focusFirst\(\) \{[^\n]*\}/)?.[0] || source.match(/function focusFirst\(\) \{[\s\S]*?\n\}/)?.[0]
  assert.ok(focusSource)
  let focused = 0, inside = true
  const form = { contains: () => inside, querySelector: () => ({ focus: () => { focused++ } }) }
  const focusFirst = vm.runInNewContext('(' + focusSource + ')', { formEl: { value: { $el: form } }, document: { activeElement: {} } })
  focusFirst()
  assert.equal(focused, 0, 'an already active select must stay open when the drawer finishes its animation')
  inside = false
  focusFirst()
  assert.equal(focused, 1, 'a newly opened editor still receives initial field focus')
})

// Actual setup script + real Vue reactivity; API stubs are state feedback only,
// not browser/network/authorization evidence. Live coverage stays in core UI.
async function onboardingController(t) {
  const vue = await import('vue')
  const source = await readFile(new URL('../../src/view/starter/tunnel/OnboardingSteps.vue', import.meta.url), 'utf8')
  const setup = source.split('<script setup>')[1].split('</script>')[0].replace(/^import .*$/gm, '')
  const fixture = { status: { online: true, state: 'admitted', agentVersion: 4, approvalVersion: 7 }, allowed: new Set(['agents.verify', 'applications.diagnostics']), calls: [], emitted: [] }
  const props = vue.reactive({ setup: { setup: { id: 'setup' }, agent: { id: 'agent' }, site: { id: 'site' }, application: { id: 'app', siteId: 'site', routingRevision: 2 } }, blocked: false })
  const scope = vue.effectScope(), stamp = {}, controller = {}
  const context = { ...vue, defineProps: () => props, defineEmits: () => (key, value) => fixture.emitted.push({ key, value }), defineExpose: () => {}, useId: () => 'unit-onboarding', useModalPause: () => {}, onMounted: () => {}, onBeforeUnmount: () => {}, usePageLoader: () => {}, usePageContext: () => ({ tenant: vue.ref('alpha'), principal: vue.ref('user'), available: vue.ref(true) }),
    session: { capture: () => stamp, current: value => value === stamp }, canAct: (_module, key) => fixture.allowed.has(key), AbortController, clearTimeout, setTimeout, URL, Blob, document: { createElement: () => ({ click() {} }) },
    agentStatus: async () => { fixture.calls.push('status'); if (fixture.readError) throw fixture.readError; if (fixture.readBarrier) { fixture.readEntered?.resolve(); await fixture.readBarrier } return { data: { ...fixture.status } } }, registrationStatus: async () => ({ data: { state: 'issued', agentVersion: 5, generation: 2 } }), agentPreparation: async () => { throw Error('unexpected artifact requirement') },
    verifyAgent: async () => ({ data: fixture.verification || { state: 'admitted', approvalVersion: fixture.status.approvalVersion } }), diagnoseApplication: async (_tenant, id) => { fixture.calls.push('diagnose:' + id); return { data: { reachable: true } } }, getApplication: async () => { throw Error('not currently visible') }, errorText: () => 'finite failure', controller }
  scope.run(() => vm.runInNewContext(setup + '\nObject.assign(controller,{ refresh, recover, verify, diagnose, action, changeStep, showOverview, status, statusReady, panel, step, admitted, summary, targetFact, targetObservation, cidr, localPrepared, unknown, busy, message, diagnosticTarget, verification });', context))
  t.after(() => scope.stop())
  return { fixture, props, c: controller, vue }
}
test('onboarding authoritative admission does not invent reachability or require registration credentials', async t => {
  const { c, fixture } = await onboardingController(t)
  await c.refresh()
  assert.equal(c.admitted.value, true)
  assert.equal(c.summary.value.label, '应用已接入')
  assert.equal(c.targetFact.value.label, '尚未核对')
  assert.deepEqual(fixture.calls, ['status'])
  assert.equal(c.panel.value, 'overview')
})
test('onboarding verification is immediate; overview navigation preserves drafts without finish mutation', async t => {
  const { c } = await onboardingController(t)
  await c.refresh(); c.cidr.value = '10.80.10.20/32'; c.localPrepared.value = true
  await c.verify()
  assert.equal(c.summary.value.label, '应用已接入')
  assert.equal(c.targetFact.value.label, '本次验证时可达')
  await c.changeStep(2); await c.showOverview()
  assert.equal(c.cidr.value, '10.80.10.20/32'); assert.equal(c.localPrepared.value, true)
  assert.equal(c.status.value.approvalVersion, 7)
})
test('onboarding status, approval and routing changes invalidate observations; display rename preserves them', async t => {
  const { c, fixture, props, vue } = await onboardingController(t)
  await c.refresh(); await c.verify()
  props.setup.application.title = 'renamed'; await vue.nextTick()
  assert.equal(c.targetFact.value.label, '本次验证时可达')
  fixture.status.approvalVersion++; await c.refresh()
  assert.equal(c.targetFact.value.label, '尚未核对')
  await c.verify(); fixture.status.state = 'recovering'; await c.refresh()
  assert.equal(c.admitted.value, false); assert.equal(c.targetFact.value.label, '尚未核对')
  fixture.status.state = 'admitted'; await c.refresh(); await c.verify()
  props.setup.application.routingRevision++; await vue.nextTick(); await vue.nextTick()
  assert.equal(c.targetFact.value.label, '尚未核对'); assert.equal(c.panel.value, 'steps'); assert.equal(c.step.value, 3)
})
test('onboarding failed status read and unknown mutation never show old success as current', async t => {
  const { c, fixture } = await onboardingController(t)
  await c.refresh(); await c.verify(); fixture.readError = Error('private read failure'); await c.refresh()
  assert.equal(c.admitted.value, false); assert.equal(c.summary.value.label, '状态待核对'); assert.equal(c.targetFact.value.label, '尚未核对')
  fixture.readError = null; await c.refresh(); await c.verify(); c.unknown.value = 'material'
  assert.equal(c.admitted.value, false); assert.equal(c.targetFact.value.label, '尚未核对')
  c.unknown.value = ''; assert.equal(c.targetFact.value.label, '尚未核对')
})
test('onboarding operation owns busy across background reads and late responses', async t => {
  const { c } = await onboardingController(t)
  const response = Promise.withResolvers(); let writes = 0
  const pending = c.action(() => { writes++; return response.promise }, () => { c.message.value = 'committed' }, 'verify')
  await c.refresh(); assert.equal(c.busy.value, true)
  response.resolve({ data: {} }); await pending
  assert.equal(c.busy.value, false); assert.equal(c.message.value, 'committed'); assert.equal(writes, 1)
})
test('onboarding inaccessible failure B stays B without falling back to diagnostic A', async t => {
  const { c, fixture } = await onboardingController(t)
  await c.refresh(); fixture.verification = { state: 'pending', failureApplicationId: 'hidden-B' }; await c.verify()
  assert.equal(c.verification.value.failureApplicationId, 'hidden-B'); assert.equal(c.diagnosticTarget.value, null)
  await c.diagnose(); assert.equal(fixture.calls.some(x => x.startsWith('diagnose:')), false)
})

test('onboarding unknown setup PATCH suppresses current approval presentation without replay', async t => {
  const { c, props } = await onboardingController(t)
  await c.refresh(); await c.verify(); props.setupUnknown = true
  assert.equal(c.admitted.value, false); assert.equal(c.summary.value.label, '结果待核对'); assert.equal(c.targetFact.value.label, '尚未核对')
  props.setupUnknown = false; assert.equal(c.targetFact.value.label, '尚未核对')
})

test('setup modal exposes existing context recovery without changing draft or replaying mutation', async () => {
  const source = await readFile(new URL('../../src/view/starter/tunnel/onboarding.vue', import.meta.url), 'utf8')
  const code = source.match(/async function recoverContext\(\) \{[\s\S]*?\n\}/)[0]
  const stamp = {}, error = { value: '' }, fields = { title: 'unsaved', targetURL: 'http://draft.example' }
  let reads = 0, failed = false
  const recover = vm.runInNewContext('(' + code + ')', { mounted: true, error, fields, session: { capture: () => stamp, current: s => s === stamp }, refreshContext: async () => { reads++; if (failed) throw Error('private') }, errorText: () => 'finite failure' })
  await recover(); assert.equal(reads, 1); assert.equal(fields.title, 'unsaved'); assert.equal(error.value, '')
  failed = true; await recover(); assert.equal(reads, 2); assert.equal(fields.targetURL, 'http://draft.example'); assert.equal(error.value, 'finite failure')
})

test('onboarding material reconciliation waits for current connection status before showing approval', async t => {
  const { c, fixture } = await onboardingController(t)
  await c.refresh(); c.unknown.value = 'material'
  const response = Promise.withResolvers(); fixture.readBarrier = response.promise; fixture.readEntered = Promise.withResolvers()
  fixture.status = { online: false, state: 'unregistered', agentVersion: 5, approvalVersion: 8 }
  const pending = c.recover(); await fixture.readEntered.promise
  assert.equal(c.unknown.value, '')
  const interim = c.admitted.value; response.resolve(); await pending
  assert.equal(interim, false); assert.equal(c.admitted.value, false)
})
test('onboarding new failed verification does not retain an earlier successful reachability observation', async t => {
  const { c, fixture } = await onboardingController(t)
  await c.refresh(); await c.verify(); assert.equal(c.targetFact.value.label, '本次验证时可达')
  fixture.verification = { state: 'pending', failureApplicationId: 'app' }; await c.verify()
  assert.equal(c.targetFact.value.label, '尚未核对')
})

test('onboarding driver opens the editor even when its previous closing DOM is still visible', async () => {
  const source = await readFile(new URL('../../../scripts/runtime-env/tunnel-onboarding.mjs', import.meta.url), 'utf8')
  const code = source.match(/async function editConfiguration\(page\)\{[\s\S]*?\n\}/)[0]
  let clicks = 0, waits = 0
  const drawer = { isVisible: async () => true, getByRole: () => ({ waitFor: async () => { waits++ } }) }
  const page = { getByRole: kind => kind === 'dialog' ? drawer : { click: async () => { clicks++ } } }
  const open = vm.runInNewContext('(' + code + ')')
  await open(page); assert.equal(clicks, 1); assert.equal(waits, 1)
})

test('onboarding catalogue refresh preserves an explicitly selected authorized site outside the first page as draft', async () => {
  const source = await readFile(new URL('../../src/view/starter/tunnel/onboarding.vue', import.meta.url), 'utf8')
  const code = source.match(/async function load\(\) \{[\s\S]*?\n\}/)[0]
  const chosen = { id: 'selected-site', title: 'chosen', version: 3 }, sites = { value: [chosen] }, fields = { title: 'draft', targetURL: 'http://draft.example', siteId: chosen.id, entryId: 'entry' }, history = Array.from({ length: 20 }, (_, i) => ({ id: 'other-' + i }))
  const scope = { sequence: 0, revision: 0, operation: null, session: { capture: () => ({}) }, fields, initialized: { value: true }, available: { value: true }, readable: { value: true }, loading: { value: false }, error: { value: '' }, saved: { value: null }, dirty: { value: true }, unknown: { value: false }, current: () => true, tenant: { value: 'alpha' }, entries: { value: [] }, recent: { value: [] }, sites, route: { query: {} }, listEntries: async () => ({ data: [] }), listSites: async () => ({ data: history }), listSetups: async () => ({ data: [] }), errorText: () => 'failed' }
  await vm.runInNewContext('(' + code + ')', scope)()
  assert.equal(sites.value.some(s => s.id === chosen.id && s.version === 3), true)
  assert.equal(fields.siteId, chosen.id); assert.equal(fields.title, 'draft'); assert.equal(sites.value.length, 21)
})
