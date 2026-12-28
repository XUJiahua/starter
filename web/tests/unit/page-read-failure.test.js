import { translate } from '../../src/starter/locales/messages.js'
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import vm from 'node:vm'
import { registrationBlock, validAgentId } from '../../src/starter/tunnel-install.js'
import { slugError } from '../../src/starter/tunnel-domain.js'
import { invalidResponse, readPage } from '../../src/starter/records.js'
import { needsDrawerFocus } from '../../src/starter/presentation.js'

// Execute the actual renderer load function, without the outer router's epoch
// remount masking its local stale-record behavior. This is not a live E2E claim.
const consumers = ['src/starter/crud.js']
function listLoader(source, loadSource, scope) {
  const fetchSource = source.match(/async function fetchPage\(state\) \{[\s\S]*?\n {2}\}/)[0]
  const keepSource = source.match(/function canKeepPosition\(saved, query\) \{[\s\S]*?\n {2}\}/)[0]
  return vm.runInNewContext(fetchSource + '\n' + keepSource + '\n(' + loadSource + ')', Object.assign(scope, {
    returning: null, routeId: { value: '' }, detail: { value: null }, heldPosition: { value: false }, arrival: null, route: scope.route || {}
  }))
}
test('returning to the list clears a pending detail loader even after its stale response ends', async () => {
  const source = await readFile(new URL('../../src/starter/crud.js', import.meta.url), 'utf8')
  const loadSource = source.match(/async function loadDetail\(\) \{[\s\S]*?\n {2}\}/)[0]
  const ref = value => ({ value })
  const response = Promise.withResolvers()
  const scope = { document: { activeElement: null }, failure: ref(null), stepTarget: null, detailRequest: 0, isDetail: ref(true), detail: ref(null), detailLoading: ref(false), focusedDetailId: '',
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
  const invalidResponse = () => Object.assign(new Error('unexpected tenant'), { invalidResponse: true })
  const next = Array.from({ length: 20 }, (_, i) => ({ id: 'next-' + i, tenantId: 'alpha' }))
  const list = async () => { calls++; if (mode === 'failure') throw failure; return { data: next, meta: { limit: 20, offset: 20, hasMore: true } } }
  const scope = { invalidResponse, available: ref(true), tenant: ref('alpha'), canRead: ref(true), loading: ref(false), failure: ref(null), detail: ref(null), isDetail: ref(false), requestId: 0,
    route: { query: { offset: '20' }, params: {} }, sortFields: ['id'], filterOptions: {}, filterValues: ref({}),
    offset: ref(0), searchText: ref(''), sortField: ref('id'), direction: ref('asc'), rows: ref(Array.from({ length: 20 }, (_, i) => ({ id: 'old-' + i }))), count: ref(null), hasMore: ref(true),
    readListQuery: () => ({ offset: 20, query: { q: '', sort: 'id', direction: 'asc' } }), api: { list }, recordValue: row => row, options: { api: { list }, recordValue: row => row, sortFields: ['id'] }, listLoading: ref(false), listLoaded: ref(false), showList: ref(true), defaultSort: { sort: 'id', direction: 'asc' }, PAGE_SIZE: 20, listRequest: 0, listCustomers: list, readPage, customerRecord: row => row }
  scope.readQuery = () => { scope.offset.value = 20; return scope.readListQuery() }
  const load = listLoader(source, loadSource, scope)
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
  const list = (tenant, offset, query) => new Promise(resolve => resolvers.push(() => resolve({ data: [{ id: query.q, tenantId: tenant }], meta: { limit: 20, offset: 0, hasMore: false } })))
  let q = 'old'
  const scope = { available: ref(true), tenant: ref('alpha'), canRead: ref(true), showList: ref(true), listLoading: ref(false), listLoaded: ref(false), failure: ref(null), rows: ref([]), count: ref(null), hasMore: ref(false),
    isDetail: ref(false), listRequest: 0, PAGE_SIZE: 20, readPage, recordValue: row => row, options: { api: { list }, recordValue: row => row },
    readQuery: () => ({ offset: 0, query: { q, sort: 'id', direction: 'asc' } }) }
  const load = listLoader(source, loadSource, scope)
  const first = load(); q = 'new'; const second = load()
  resolvers[1](); await second
  resolvers[0](); await first
  assert.deepEqual(scope.rows.value.map(row => row.id), ['new'])
  assert.equal(scope.listLoading.value, false)
  assert.equal(scope.failure.value, null)
})

for (const outcome of ['current', 'removed', 'still older']) test(`deep link reconciles an older generic list with one bounded read: ${outcome}`, async () => {
  const source = await readFile(new URL('../../src/starter/crud.js', import.meta.url), 'utf8')
  const loadSource = source.match(/async function loadList\(\) \{[\s\S]*?\n {2}\}/)[0]
  const ref = value => ({ value })
  const row = { id: 'target', tenantId: 'alpha', version: 2 }
  let calls = 0
  const list = async () => {
    const stale = ++calls === 1 || outcome === 'still older'
    const data = stale ? [{ ...row, version: 1 }] : outcome === 'current' ? [row] : []
    return { data, meta: { limit: 20, offset: 0, hasMore: false, count: data.length, countCapped: false } }
  }
  const scope = { available: ref(true), tenant: ref('alpha'), canRead: ref(true), listLoading: ref(false), listLoaded: ref(false),
    failure: ref(null), rows: ref([]), count: ref(null), hasMore: ref(false), listRequest: 0, PAGE_SIZE: 20, keepOrder: false,
    readPage, invalidResponse, recordValue: value => value, options: { api: { list } }, readQuery: () => ({ offset: 0, query: {} }) }
  const load = listLoader(source, loadSource, scope)
  scope.detail.value = row
  scope.routeId.value = row.id
  await load()
  assert.equal(calls, 2)
  assert.equal(scope.detail.value.version, 2)
  assert.equal(scope.rows.value.length, outcome === 'current' ? 1 : 0)
  if (outcome === 'still older') assert.equal(scope.failure.value.err.invalidResponse, true)
  else {
    assert.equal(scope.failure.value, null)
    assert.equal(scope.count.value.value, scope.rows.value.length)
  }
})

test('drawer animation completion never steals focus from a field already being used', async () => {
  const source = await readFile(new URL('../../src/components/starter/StarterRecordEditor.vue', import.meta.url), 'utf8')
  const focusSource = source.match(/function focusFirst\(\) \{[^\n]*\}/)?.[0] || source.match(/function focusFirst\(\) \{[\s\S]*?\n\}/)?.[0]
  assert.ok(focusSource)
  let focused = 0
  const document = { body: {} }
  const drawer = { ownerDocument: document }
  const form = { closest: () => drawer, querySelector: () => ({ focus: () => { focused++ } }) }
  const focusFirst = vm.runInNewContext('(' + focusSource + ')', { props: { crud: { editing: { value: null } } }, formEl: { value: { $el: form } }, document, needsDrawerFocus })
  const anchor = owner => ({ matches: selector => selector === '.el-drawer__sr-focus', closest: () => owner })
  document.activeElement = { matches: () => false, closest: () => drawer }
  focusFirst()
  assert.equal(focused, 0, 'an already active select must stay open when the drawer finishes its animation')
  document.activeElement = anchor({})
  focusFirst()
  assert.equal(focused, 0, 'another dialog owns its initial focus')
  document.activeElement = anchor(drawer)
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
  const scope = vue.effectScope(), controller = {}, epochs = vue.reactive({ sessionEpoch: 0, viewEpoch: 0 })
  const context = { ...vue, epochs, registrationBlock, validAgentId, t: (key, params) => translate('zh-CN', key, params), defineProps: () => props, defineEmits: () => (key, value) => fixture.emitted.push({ key, value }), defineExpose: () => {}, useId: () => 'unit-onboarding', useModalPause: () => {}, onMounted: () => {}, onBeforeUnmount: fn => { fixture.unmount = fn }, usePageLoader: () => {}, usePageContext: () => ({ tenant: vue.ref('alpha'), principal: vue.ref('user'), available: vue.ref(true) }),
    session: { capture: () => ({ sessionEpoch: epochs.sessionEpoch, viewEpoch: epochs.viewEpoch }), current: value => value.sessionEpoch === epochs.sessionEpoch && value.viewEpoch === epochs.viewEpoch }, canAct: (_module, key) => fixture.allowed.has(key), AbortController, clearTimeout, setTimeout, URL, Blob, document: { createElement: () => ({ click() {} }) },
    confirmAction: async (...args) => { fixture.confirmations ??= []; fixture.confirmations.push(args); if (fixture.confirmBarrier) await fixture.confirmBarrier; if (fixture.confirmRejected) throw 'cancel' }, discardOptions: value => value, unapproveAgent: async (_tenant, id, version, signal) => { fixture.calls.push('unapprove:' + id + ':' + version); fixture.unapproveSignal = signal; if (fixture.unapproveError) throw fixture.unapproveError; fixture.status = { ...fixture.status, state: 'pending', approvalVersion: version + 1 }; if (fixture.afterUnapprove) fixture.afterUnapprove() },
    agentStatus: async () => { fixture.calls.push('status'); if (fixture.readError) throw fixture.readError; if (fixture.readBarrier) { fixture.readEntered?.resolve(); await fixture.readBarrier } return { data: { ...fixture.status } } }, registrationStatus: async () => ({ data: fixture.registration ?? { state: 'issued', agentVersion: 5, generation: 2 } }), agentPreparation: async () => { fixture.calls.push('preparation'); if (fixture.preparationError) throw fixture.preparationError; throw Error('unexpected artifact requirement') },
    verifyAgent: async (_tenant, _id, input) => { fixture.calls.push('verify'); if (fixture.verifyBarrier) { fixture.verifyEntered?.resolve(); await fixture.verifyBarrier } return { data: { agentVersion: input.agentVersion, approvalVersion: fixture.status.approvalVersion, state: 'admitted', ...fixture.verification } } }, diagnoseApplication: async (_tenant, id) => { fixture.calls.push('diagnose:' + id); return { data: { reachable: true } } }, getApplication: async (_tenant, id) => { fixture.calls.push('application:' + id); if (fixture.failureApplication?.id === id) return { data: fixture.failureApplication }; throw Error('not currently visible') }, errorText: () => 'finite failure', controller }
  scope.run(() => vm.runInNewContext(setup + '\nObject.assign(controller,{ refresh, recover, checkRegistration, verify, diagnose, action, cancelOperation, changeStep, showOverview, showMaintenance: typeof showMaintenance === "undefined" ? undefined : showMaintenance, unapprove: typeof unapprove === "undefined" ? undefined : unapprove, statusCheckedAt: typeof statusCheckedAt === "undefined" ? undefined : statusCheckedAt, confirmingMaintenance: typeof confirmingMaintenance === "undefined" ? undefined : confirmingMaintenance, maintenanceHeading, status, statusReady, panel, step, admitted, summary, targetFact, targetObservation, hasCredential, firstRegistration, blockedReason, startCommands, registration, cidr, localPrepared, localACL, artifactChecked, unknown, busy, message, error, diagnosticTarget, verification, stateText, currentStatus: typeof currentStatus === "undefined" ? undefined : currentStatus });', context))
  t.after(() => scope.stop())
  return { fixture, props, c: controller, vue, epochs }
}
test('checking registration alone invalidates a previously admitted connection when another session disables the site', async t => {
  const { c, fixture } = await onboardingController(t)
  fixture.allowed.add('agents.credential')
  await c.refresh()
  await c.verify()
  assert.equal(c.admitted.value, true)
  assert.equal(c.targetFact.value.tone, 'success')
  const agentVersion = c.status.value.agentVersion
  fixture.registration = { state: 'registered', siteEnabled: false, agentEnabled: true, agentVersion }
  await c.checkRegistration()
  assert.equal(c.blockedReason.value, 'tunnel.enroll.siteDisabled')
  assert.equal(c.currentStatus.value, false)
  assert.equal(c.admitted.value, false)
  assert.equal(c.targetFact.value.tone, 'neutral')
  assert.equal(c.summary.value.label, '状态待核对')
  fixture.registration.siteEnabled = true
  await c.checkRegistration()
  assert.equal(c.admitted.value, false, 're-enabling the site cannot revive an old admission')
})

test('reloading the saved setup rechecks a re-enabled site even if Agent and routing versions are unchanged', async t => {
  const { c, fixture, props } = await onboardingController(t)
  props.setup.site.enabled = false
  fixture.status = { online: false, state: 'site_disabled', agentVersion: 5 }
  await c.refresh()
  c.registration.value = { state: 'registered', siteEnabled: false, agentEnabled: true, agentVersion: 5 }
  assert.equal(c.blockedReason.value, 'tunnel.enroll.siteDisabled')
  fixture.status = { online: false, state: 'offline', agentVersion: 5 }
  props.setup = { ...props.setup, site: { ...props.setup.site, enabled: true } }
  await new Promise(resolve => setImmediate(resolve))
  assert.deepEqual(fixture.calls, ['status', 'status'])
  assert.equal(c.status.value.state, 'offline')
  assert.equal(c.registration.value, null)
  assert.ok(!c.blockedReason.value)
})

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
  c.localPrepared.value = true; c.localACL.value = true; c.artifactChecked.value = true; c.cidr.value = '10.0.0.2/32'
  props.setup.application.routingRevision++; await vue.nextTick(); await vue.nextTick()
  assert.equal(c.targetFact.value.label, '尚未核对'); assert.equal(c.panel.value, 'steps'); assert.equal(c.step.value, 3)
  assert.equal(c.localPrepared.value, false); assert.equal(c.localACL.value, false)
  assert.equal(c.artifactChecked.value, false); assert.equal(c.cidr.value, '')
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
  assert.equal(c.unknown.value, 'material')
  const interim = c.admitted.value; response.resolve(); await pending
  assert.equal(interim, false); assert.equal(c.admitted.value, false)
  assert.equal(c.unknown.value, '')
})
test('a concurrent credential update keeps the wizard locked until both reads agree', async t => {
  const { c, fixture } = await onboardingController(t)
  c.unknown.value = 'material'
  await c.recover()
  assert.equal(c.unknown.value, 'material')
  assert.equal(c.registration.value, null)
  assert.equal(c.currentStatus.value, false)
  assert.equal(c.admitted.value, false)
  fixture.status = { online: false, state: 'unregistered', agentVersion: 5, approvalVersion: 8 }
  await c.recover()
  assert.equal(c.registration.value.agentVersion, 5)
  assert.equal(c.unknown.value, '')
  assert.equal(c.hasCredential.value, false)
  assert.equal(c.firstRegistration.value, false)
})
test('disabled site or Agent suppresses startup even when the credential is still registered', async t => {
  const { c, fixture, props } = await onboardingController(t)
  props.setup.agent.id = '22222222-2222-4222-8222-222222222222'
  props.setup.agent.enabled = true
  props.setup.site.enabled = true
  await c.refresh()
  assert.match(c.startCommands.value, /starteredge run -instance/)
  for (const [state, key] of [['disabled', 'agentDisabled'], ['site_disabled', 'siteDisabled']]) {
    fixture.status = { online: false, state, agentVersion: 5 }
    await c.refresh()
    assert.equal(c.blockedReason.value, 'tunnel.enroll.' + key)
    assert.equal(c.startCommands.value, '')
    assert.equal(c.admitted.value, false)
  }
  fixture.status = { online: false, state: 'offline', agentVersion: 5 }
  await c.refresh()
  c.registration.value = { state: 'registered', siteEnabled: false, agentEnabled: true, agentVersion: 5 }
  assert.equal(c.startCommands.value, '')
  props.setup.site.enabled = false
  await c.refresh()
  assert.equal(c.startCommands.value, '')
  props.setup.site.enabled = true
  assert.match(c.startCommands.value, /starteredge run -instance/)
  props.setup.agent.enabled = false
  assert.equal(c.startCommands.value, '')
})
test('after a successful registration the wizard guides the operator to start the device', async t => {
  const { c, fixture, props } = await onboardingController(t)
  props.setup.agent.generation = 1
  fixture.status = { online: false, state: 'unregistered', agentVersion: 1 }
  await c.refresh()
  assert.equal(c.firstRegistration.value, true)
  fixture.status = { online: false, state: 'offline', agentVersion: 3 }
  await c.refresh()
  assert.equal(c.firstRegistration.value, false)
  assert.equal(c.hasCredential.value, true)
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
  const scope = { sequence: 0, revision: 0, operation: null, session: { capture: () => ({}) }, fields, initialized: { value: true }, available: { value: true }, readable: { value: true }, loading: { value: false }, error: { value: '' }, saved: { value: null }, dirty: { value: true }, unknown: { value: false }, current: () => true, tenant: { value: 'alpha' }, entries: { value: [] }, recent: { value: [] }, sites, route: { query: {} }, domain: { value: {} }, getTunnelDomain: async () => ({ data: { suffix: 'apps.example.net' } }), listEntries: async () => ({ data: [] }), listSites: async () => ({ data: history }), listSetups: async () => ({ data: [] }), errorText: () => 'failed' }
  await vm.runInNewContext('(' + code + ')', scope)()
  assert.equal(sites.value.some(s => s.id === chosen.id && s.version === 3), true)
  assert.equal(fields.siteId, chosen.id); assert.equal(fields.title, 'draft'); assert.equal(sites.value.length, 21)
})


async function setupEditorController(t, { creating = false } = {}) {
  const vue = await import('vue')
  const source = await readFile(new URL('../../src/view/starter/tunnel/onboarding.vue', import.meta.url), 'utf8')
  const code = source.split('<script setup>')[1].split('</script>')[0].replace(/^import .*$/gm, '')
  const record = version => ({ setup: { id: 'setup', version }, application: { title: 'stored', targetURL: 'http://target.example', entryId: 'entry', version: version + 10 }, site: { id: 'site' }, agent: { id: 'agent' } })
  const fixture = { edits: [], creates: [], reads: [], record, response: record(1), editError: null, readError: null, active: true, approved: [{ id: 'entry', enabled: true }], site: { id: 'site', version: 3, enabled: true }, agents: [{ id: 'agent', version: 4 }] }, controller = {}, stamp = {}, scope = vue.effectScope()
  const context = { ...vue, controller, slugError, t: (key, params) => translate('zh-CN', key, params), useId: () => 'setup-unit', useRoute: () => ({ query: {} }), useRouter: () => ({}), usePageContext: () => ({ tenant: vue.ref('alpha'), principal: vue.ref('user'), available: vue.ref(true) }), useModalPause: () => {}, useDirty: () => {}, usePageLoader: () => {}, onMounted: () => {}, onBeforeUnmount: () => {}, canAct: () => true, session: { capture: () => stamp, current: s => s === stamp && fixture.active }, errorText: () => 'finite failure',
    confirmSetup: async (_tenant, id) => { fixture.reads.push('request:' + id); if (fixture.requestError) throw fixture.requestError; if (fixture.confirmBarrier) { fixture.confirmEntered?.resolve(); await fixture.confirmBarrier } if (fixture.confirmed) return { data: fixture.confirmed }; throw { response: { status: 404 } } }, listEntries: async () => { fixture.reads.push('entries'); if (fixture.catalogError) throw fixture.catalogError; return { data: fixture.approved } }, getSite: async (_tenant, id) => { fixture.reads.push('site:' + id); if (fixture.siteBarrier) { fixture.siteEntered?.resolve(); await fixture.siteBarrier } if (fixture.siteError) throw fixture.siteError; return { data: fixture.site } }, listChildren: async (_tenant, id) => { fixture.reads.push('agents:' + id); if (fixture.agentsError) throw fixture.agentsError; return { data: fixture.agents } }, saveSetup: async (_tenant, input) => { fixture.creates.push(input); if (fixture.editError) throw fixture.editError; return { data: fixture.response } },
    getTunnelDomain: async () => ({ data: fixture.domain || {} }),
    editSetup: async (_tenant, _id, body) => { fixture.edits.push(body); if (fixture.editError) throw fixture.editError; return { data: fixture.response } }, getSetup: async () => { if (fixture.readError) throw fixture.readError; return { data: fixture.response } } }
  scope.run(() => vm.runInNewContext(code + '\nObject.assign(controller,{accept,submit,reloadSaved,recover,fields,conflict,unknown,busy,dirty,notice,saved,requestId,confirmedRequest,sites,entries,selectedAgent,error,domain});', context))
  t.after(() => scope.stop())
  if (creating) { Object.assign(controller.fields, { title: 'draft title', targetURL: 'http://draft.example', entryId: 'entry', siteId: 'site' }); controller.requestId.value = 'original-request'; controller.sites.value = [{ ...fixture.site, version: 1 }]; controller.selectedAgent.value = { ...fixture.agents[0], version: 1 } }
  else controller.accept(fixture.response)
  return { c: controller, fixture, source }
}

test('setup conflict blocks direct and native submission until explicit reload succeeds', async t => {
  const { c, fixture, source } = await setupEditorController(t)
  c.fields.title = 'unsaved'; fixture.editError = { response: { status: 409 } }
  await c.submit(); assert.equal(c.conflict.value, true); assert.equal(fixture.edits.length, 1)
  const nativeSubmit = source.match(/<button type="submit"[^>]*hidden[^>]*>/)[0]
  const disabled = nativeSubmit.match(/:disabled="([^"]+)"/)
  assert.ok(disabled, 'native form entry must expose its disabled state')
  assert.equal(vm.runInNewContext(disabled[1], { conflict: true, busy: false, available: true, unknown: false, writable: true }), true)
  fixture.editError = null
  await c.submit(); assert.equal(fixture.edits.length, 1, 'direct/native submit must not replay conflicted input')
  fixture.readError = { response: { status: 503 } }; await c.reloadSaved(); await c.submit()
  assert.equal(c.conflict.value, true); assert.equal(fixture.edits.length, 1); assert.equal(c.fields.title, 'unsaved')
  fixture.readError = null; fixture.response = fixture.record(2); fixture.domain = { managementOnly: true }; await c.reloadSaved()
  assert.equal(c.domain.value.managementOnly, true)
  assert.equal(c.conflict.value, false); assert.equal(c.dirty.value, false)
  c.fields.title = 'reviewed'; await c.submit()
  assert.equal(fixture.edits.length, 2); assert.equal(fixture.edits[1].version, 2); assert.equal(fixture.edits[1].applicationVersion, 12)
  assert.equal(c.notice.value, '配置已保存。')
})

test('setup conflict blocks direct submission independently of native disabled presentation', async t => {
  const { c, fixture } = await setupEditorController(t)
  c.conflict.value = true; c.fields.targetURL = 'http://draft.example'
  await c.submit()
  assert.equal(fixture.edits.length, 0); assert.equal(c.busy.value, false); assert.equal(c.dirty.value, true)
})

test('onboarding step status uses the same reliable facts for material and setup unknown', async t => {
  const { c, props, vue } = await onboardingController(t)
  const source = await readFile(new URL('../../src/view/starter/tunnel/OnboardingSteps.vue', import.meta.url), 'utf8')
  const condition = source.match(/class="tunnel-step-status"><span v-if="([^"]+)"/)[1]
  const visible = () => vm.runInNewContext(condition, { ...Object.fromEntries(Object.entries(c).map(([key, value]) => [key, vue.unref(value)])), setupUnknown: props.setupUnknown })
  await c.refresh(); assert.ok(visible())
  c.unknown.value = 'material'; assert.equal(!!visible(), false); assert.equal(c.status.value.online, true)
  c.unknown.value = ''; props.setupUnknown = true; assert.equal(!!visible(), false)
  props.setupUnknown = false; assert.ok(visible())
})

for (const status of [404, 503]) test(`onboarding retains finite failure B but withdraws stale admission after verification status GET ${status}`, async t => {
  const { c, fixture } = await onboardingController(t)
  await c.refresh(); await c.verify(); assert.equal(c.admitted.value, true)
  fixture.verification = { state: 'pending', failureApplicationId: 'hidden-B', code: 'target_unreachable', stage: 'target_http', requestId: 'finite-request' }
  fixture.readError = { response: { status } }; await c.verify()
  assert.equal(c.statusReady.value, false); assert.equal(c.admitted.value, false); assert.equal(c.summary.value.label, '状态待核对')
  assert.equal(c.verification.value.failureApplicationId, 'hidden-B'); assert.equal(c.verification.value.code, 'target_unreachable')
  assert.equal(c.diagnosticTarget.value, null); assert.equal(c.targetFact.value.label, '尚未核对'); assert.equal(c.busy.value, false)
  assert.equal(c.status.value.online, true, 'failed read must not invent offline')
})

test('onboarding preparation failure does not revoke successful current status or acquire permissions', async t => {
  const { c, fixture } = await onboardingController(t)
  fixture.allowed.add('agents.artifact'); fixture.preparationError = { response: { status: 503 } }
  await c.refresh()
  assert.equal(c.statusReady.value, true); assert.equal(c.admitted.value, true); assert.equal(c.summary.value.label, '应用已接入')
  assert.equal(c.error.value, 'finite failure'); assert.deepEqual(fixture.calls, ['status', 'preparation'])
  assert.equal(fixture.allowed.has('agents.credential'), false); assert.equal(fixture.allowed.has('applications.connect'), false)
  fixture.allowed.delete('agents.artifact'); fixture.calls.length = 0; await c.refresh()
  assert.deepEqual(fixture.calls, ['status']); assert.equal(c.admitted.value, true)
})


test('onboarding verification read barrier withdraws old approval and cancellation fences its late response', async t => {
  const { c, fixture } = await onboardingController(t)
  await c.refresh(); await c.verify()
  fixture.verification = { state: 'pending', failureApplicationId: 'app-B' }
  fixture.failureApplication = { id: 'app-B', siteId: 'site', title: 'B' }
  const response = Promise.withResolvers(); fixture.readBarrier = response.promise; fixture.readEntered = Promise.withResolvers()
  const pending = c.verify(); await fixture.readEntered.promise
  assert.equal(c.admitted.value, false); assert.equal(c.statusReady.value, false)
  assert.equal(c.verification.value.failureApplicationId, 'app-B'); assert.equal(c.busy.value, true)
  const writes = fixture.calls.filter(call => call === 'verify').length
  c.cancelOperation(); response.resolve(); await pending
  assert.equal(c.verification.value?.failureApplicationId, 'app-B'); assert.notEqual(c.diagnosticTarget.value?.id, 'app')
  assert.equal(c.unknown.value, 'verify-status'); assert.equal(c.admitted.value, false); assert.equal(c.statusReady.value, false); assert.equal(c.busy.value, false)
  fixture.readBarrier = null; fixture.status.state = 'pending'; await c.recover()
  assert.equal(c.verification.value?.failureApplicationId, 'app-B'); assert.equal(c.diagnosticTarget.value?.id, 'app-B')
  await c.diagnose(); assert.equal(fixture.calls.includes('diagnose:app-B'), true); assert.equal(fixture.calls.includes('diagnose:app'), false)
  fixture.allowed.delete('applications.diagnostics'); const count = fixture.calls.length; await c.diagnose(); assert.equal(fixture.calls.length, count)
  assert.equal(fixture.calls.filter(call => call === 'verify').length, writes)
  fixture.status.agentVersion++; await c.refresh(); assert.equal(c.verification.value, null)
})

test('onboarding finite failure B remains independently diagnosable when current status cannot be read', async t => {
  const { c, fixture } = await onboardingController(t)
  await c.refresh(); fixture.verification = { state: 'pending', failureApplicationId: 'app-B' }
  fixture.failureApplication = { id: 'app-B', siteId: 'site', title: 'B' }; fixture.readError = { response: { status: 404 } }
  await c.verify()
  assert.equal(c.admitted.value, false); assert.equal(c.diagnosticTarget.value.id, 'app-B')
  await c.diagnose()
  assert.equal(fixture.calls.includes('diagnose:app-B'), true); assert.equal(fixture.calls.includes('diagnose:app'), false)
  fixture.allowed.delete('applications.diagnostics'); const count = fixture.calls.length; await c.diagnose()
  assert.equal(fixture.calls.length, count, 'the finite reference must not confer diagnostic permission')
})


test('onboarding driver consumes the actual saved notice at both existing waits', async () => {
  const page = await readFile(new URL('../../src/view/starter/tunnel/onboarding.vue', import.meta.url), 'utf8')
  const driver = await readFile(new URL('../../../scripts/runtime-env/tunnel-onboarding.mjs', import.meta.url), 'utf8')
  const notice = translate('zh-CN', page.match(/editing.value = false; notice.value = t\('([^']+)'\)/)[1])
  const waits = [...driver.matchAll(/page.getByText\('([^']+)'[,]\{exact:true\}\)/g)].map(match => match[1]).filter(text => text.startsWith('已保存。') || text === notice)
  assert.deepEqual(waits, [notice, notice])
})

test('create conflict explicit reconciliation preserves draft/request and uses refreshed parent and agent versions only on user submit', async t => {
  const { c, fixture } = await setupEditorController(t, { creating: true })
  fixture.editError = { response: { status: 409 } }; await c.submit()
  assert.equal(c.conflict.value, true); assert.equal(fixture.creates.length, 1)
  const draft = JSON.stringify(c.fields); fixture.editError = null; await c.recover()
  assert.equal(c.conflict.value, false); assert.equal(c.requestId.value, 'original-request'); assert.equal(JSON.stringify(c.fields), draft); assert.equal(c.dirty.value, true)
  assert.equal(fixture.creates.length, 1); assert.deepEqual(fixture.reads, ['request:original-request', 'entries', 'site:site', 'agents:site'])
  await c.submit(); assert.equal(fixture.creates.length, 2)
  assert.equal(fixture.creates[1].parentVersion, 3); assert.equal(fixture.creates[1].agentVersion, 4); assert.equal(fixture.creates[1].requestId, 'original-request')
})

for (const failure of ['request', 'catalog', 'site', 'agents']) test(`create conflict ${failure} read failure never unlocks or discards draft`, async t => {
  const { c, fixture } = await setupEditorController(t, { creating: true })
  c.conflict.value = true; const draft = JSON.stringify(c.fields)
  fixture[failure + 'Error'] = { response: { status: 503 } }; await c.recover(); await c.submit()
  assert.equal(c.conflict.value, true); assert.equal(c.busy.value, false); assert.equal(JSON.stringify(c.fields), draft); assert.equal(fixture.creates.length, 0)
})

for (const boundary of ['selection', 'epoch']) test(`create conflict late reconciliation after ${boundary} change cannot unlock or replace draft`, async t => {
  const { c, fixture } = await setupEditorController(t, { creating: true })
  c.conflict.value = true; const response = Promise.withResolvers(); fixture.siteBarrier = response.promise; fixture.siteEntered = Promise.withResolvers()
  const pending = c.recover(); await Promise.race([fixture.siteEntered.promise, pending])
  if (!fixture.reads.includes('site:site')) { response.resolve(); await pending; assert.fail('explicit create recovery must read the selected site') }
  if (boundary === 'selection') c.fields.siteId = 'new-selection'
  else fixture.active = false
  response.resolve(); await pending
  assert.equal(c.conflict.value, true); assert.equal(c.busy.value, false); assert.equal(c.fields.title, 'draft title'); assert.equal(c.requestId.value, 'original-request')
  assert.equal(c.selectedAgent.value.version, 1); assert.equal(fixture.creates.length, 0)
  if (boundary === 'selection') assert.equal(c.fields.siteId, 'new-selection')
})

test('create conflict found original request does not overwrite current draft or allow duplicate create', async t => {
  const { c, fixture } = await setupEditorController(t, { creating: true })
  c.conflict.value = true; fixture.confirmed = fixture.record(8); const draft = JSON.stringify(c.fields)
  await c.recover(); await c.submit()
  assert.equal(c.conflict.value, true); assert.equal(c.saved.value, null); assert.equal(c.confirmedRequest.value, 'setup'); assert.equal(JSON.stringify(c.fields), draft); assert.equal(fixture.creates.length, 0)
})

for (const boundary of ['view', 'session', 'target', 'approval']) test(`confirmed verification receipt expires on ${boundary} boundary`, async t => {
  const { c, fixture, props, vue, epochs } = await onboardingController(t)
  await c.refresh(); fixture.verification = { state: 'pending', failureApplicationId: 'app-B' }; await c.verify()
  assert.equal(c.verification.value?.failureApplicationId, 'app-B')
  if (boundary === 'view') epochs.viewEpoch++
  if (boundary === 'session') epochs.sessionEpoch++
  if (boundary === 'target') props.setup.application.routingRevision++
  if (boundary === 'approval') { fixture.status.approvalVersion++; await c.refresh() }
  await vue.nextTick(); assert.equal(c.verification.value, null)
})


test('cancel before POST confirmation keeps mutation unknown and a new verification discards the previous B receipt', async t => {
  const { c, fixture } = await onboardingController(t)
  await c.refresh(); fixture.verification = { state: 'pending', failureApplicationId: 'app-B' }; await c.verify()
  const response = Promise.withResolvers(); fixture.verifyBarrier = response.promise; fixture.verifyEntered = Promise.withResolvers()
  const pending = c.verify(); await fixture.verifyEntered.promise
  assert.equal(c.verification.value, null)
  c.cancelOperation(); response.resolve(); await pending
  assert.equal(c.unknown.value, 'verify'); assert.equal(c.verification.value, null); assert.equal(c.admitted.value, false)
})

for (const dependency of ['entry', 'agent']) test(`create conflict reconciliation refuses unavailable or replaced ${dependency}`, async t => {
  const { c, fixture } = await setupEditorController(t, { creating: true })
  c.conflict.value = true
  if (dependency === 'entry') fixture.approved = []
  else fixture.agents = [{ id: 'replacement', version: 8 }]
  await c.recover(); await c.submit()
  assert.equal(c.conflict.value, true); assert.equal(c.requestId.value, 'original-request'); assert.equal(c.fields.siteId, 'site')
  assert.equal(c.selectedAgent.value.id, 'agent'); assert.equal(fixture.creates.length, 0)
})

test('confirmed receipt cannot be reattached by a late authoritative read after the view epoch changes', async t => {
  const { c, fixture, epochs } = await onboardingController(t)
  await c.refresh(); fixture.verification = { state: 'pending', failureApplicationId: 'app-B' }
  const response = Promise.withResolvers(); fixture.readBarrier = response.promise; fixture.readEntered = Promise.withResolvers()
  const pending = c.verify(); await fixture.readEntered.promise
  epochs.viewEpoch++; assert.equal(c.verification.value, null)
  response.resolve(); await pending
  assert.equal(c.verification.value, null); assert.equal(c.busy.value, false)
})


test('maintenance navigation preserves preparation drafts and never rotates valid credentials', async t => {
  const { c, fixture } = await onboardingController(t)
  await c.refresh(); c.cidr.value = '192.0.2.8/32'; c.localPrepared.value = true
  await c.showMaintenance()
  assert.equal(c.panel.value, 'maintenance'); assert.equal(c.admitted.value, true)
  await c.changeStep(1); await c.showOverview(); await c.showMaintenance()
  assert.equal(c.cidr.value, '192.0.2.8/32'); assert.equal(c.localPrepared.value, true)
  assert.deepEqual(fixture.calls, ['status'])
  assert.match(c.statusCheckedAt.value, /^\d{4}-\d{2}-\d{2}T/)
})
test('maintenance unapprove needs its own permission and explicit object-impact confirmation', async t => {
  const { c, fixture, props } = await onboardingController(t)
  props.setup.site.title = 'alpha-office'; props.setup.agent.title = 'edge-a'
  await c.refresh(); await c.unapprove()
  assert.deepEqual(fixture.calls, ['status']); assert.equal(fixture.confirmations, undefined)
  fixture.allowed.add('agents.unapprove'); fixture.confirmRejected = true
  await c.unapprove(); assert.deepEqual(fixture.calls, ['status'])
  fixture.confirmRejected = false
  await c.unapprove()
  assert.deepEqual(fixture.calls, ['status', 'unapprove:agent:7', 'status'])
  assert.equal(c.admitted.value, false); assert.equal(c.status.value.state, 'pending')
  assert.equal(c.unknown.value, ''); assert.equal(c.busy.value, false)
  assert.match(fixture.confirmations.at(-1)[0], /alpha-office/)
  assert.match(fixture.confirmations.at(-1)[0], /edge-a/)
  assert.match(fixture.confirmations.at(-1)[0], /全部启用应用/)
  assert.match(fixture.confirmations.at(-1)[0], /凭据/)
  assert.equal(fixture.confirmations.at(-1)[2].cancelButtonText, '保留准入')
})
test('maintenance confirmation cannot authorize after epoch, permission, target or approval version changed', async t => {
  for (const change of ['epoch', 'permission', 'version', 'target']) {
    const { c, fixture, epochs, props, vue } = await onboardingController(t)
    fixture.allowed.add('agents.unapprove'); await c.refresh()
    const barrier = Promise.withResolvers(); fixture.confirmBarrier = barrier.promise
    const pending = c.unapprove()
    if (change === 'epoch') epochs.viewEpoch++
    else if (change === 'permission') fixture.allowed.delete('agents.unapprove')
    else if (change === 'target') { props.setup.application.routingRevision++; await vue.nextTick(); await c.refresh() }
    else { fixture.status.approvalVersion++; await c.refresh() }
    barrier.resolve(); await pending
    assert.equal(fixture.calls.some(x => x.startsWith('unapprove:')), false, change)
    assert.equal(c.confirmingMaintenance.value, false)
  }
})
test('maintenance unknown unapprove is reconciled by GET only, never replayed by refresh or recover', async t => {
  const { c, fixture } = await onboardingController(t)
  fixture.allowed.add('agents.unapprove'); await c.refresh(); await c.verify()
  fixture.unapproveError = Object.assign(Error('private failure'), { response: { status: 503 } })
  await c.unapprove()
  assert.equal(c.unknown.value, 'unapprove'); assert.equal(c.admitted.value, false)
  assert.equal(c.targetFact.value.label, '尚未核对')
  await c.refresh(); await c.unapprove()
  assert.equal(c.unknown.value, 'unapprove'); assert.equal(c.admitted.value, false)
  await c.recover()
  assert.equal(c.unknown.value, ''); assert.equal(c.admitted.value, true)
  assert.equal(fixture.calls.filter(x => x.startsWith('unapprove:')).length, 1)
})
test('maintenance confirmed revoke survives failed subsequent status read as unknown without old proof', async t => {
  const { c, fixture } = await onboardingController(t)
  fixture.allowed.add('agents.unapprove'); await c.refresh()
  fixture.afterUnapprove = () => { fixture.readError = Object.assign(Error('private read'), { response: { status: 503 } }) }
  await c.unapprove()
  assert.equal(c.unknown.value, 'unapprove-status'); assert.equal(c.statusReady.value, false)
  assert.equal(c.admitted.value, false)
  fixture.readError = null; await c.recover()
  assert.equal(c.status.value.state, 'pending'); assert.equal(c.unknown.value, '')
  assert.equal(fixture.calls.filter(x => x.startsWith('unapprove:')).length, 1)
})
test('maintenance cancellation after known revoke keeps its read-only reconciliation and releases its own lock', async t => {
  const { c, fixture } = await onboardingController(t)
  fixture.allowed.add('agents.unapprove'); await c.refresh()
  const barrier = Promise.withResolvers(), entered = Promise.withResolvers()
  fixture.afterUnapprove = () => { fixture.readBarrier = barrier.promise; fixture.readEntered = entered }
  const pending = c.unapprove(); await entered.promise
  c.cancelOperation(); assert.equal(c.unknown.value, 'unapprove-status')
  barrier.resolve(); await pending
  assert.equal(c.busy.value, false); assert.equal(c.admitted.value, false)
  fixture.readBarrier = null; await c.recover()
  assert.equal(c.unknown.value, ''); assert.equal(c.status.value.state, 'pending')
  assert.equal(fixture.calls.filter(x => x.startsWith('unapprove:')).length, 1)
})
test('maintenance stale approval conflict requires read-back before another explicit revoke', async t => {
  const { c, fixture } = await onboardingController(t)
  fixture.allowed.add('agents.unapprove'); await c.refresh()
  fixture.unapproveError = Object.assign(Error('version'), { response: { status: 409 } })
  await c.unapprove(); assert.equal(c.unknown.value, 'unapprove-conflict')
  await c.unapprove(); assert.equal(fixture.calls.filter(x => x.startsWith('unapprove:')).length, 1)
  fixture.unapproveError = null; await c.recover()
  assert.equal(fixture.calls.filter(x => x.startsWith('unapprove:')).length, 1)
})
test('maintenance failed reconciliation keeps unknown and the original single mutation', async t => {
  const { c, fixture } = await onboardingController(t)
  fixture.allowed.add('agents.unapprove'); await c.refresh()
  fixture.unapproveError = Object.assign(Error('private unknown'), { response: { status: 503 } })
  await c.unapprove()
  fixture.readError = Error('private read error'); await c.recover()
  assert.equal(c.unknown.value, 'unapprove'); assert.equal(c.admitted.value, false)
  assert.equal(c.busy.value, false); assert.equal(fixture.calls.filter(x => x.startsWith('unapprove:')).length, 1)
})


test('maintenance cancellation returns focus only at the confirmation vnode unmount boundary', async t => {
  const { c, fixture } = await onboardingController(t)
  fixture.allowed.add('agents.unapprove'); fixture.confirmRejected = true
  await c.refresh(); await c.showMaintenance()
  let focused = 0; const invoker = { isConnected: true, disabled: false, focus: () => focused++ }
  await c.unapprove({ currentTarget: invoker })
  assert.equal(focused, 0, 'the closing focus trap still owns focus before unmount')
  fixture.confirmations[0][2].onVnodeUnmounted()
  assert.equal(focused, 1); assert.equal(fixture.calls.some(x => x.startsWith('unapprove:')), false)
})
test('maintenance late close never pulls focus across a session, selection, panel or unmount boundary', async t => {
  for (const boundary of ['epoch', 'selection', 'panel', 'unmounted']) {
    const { c, fixture, epochs, props } = await onboardingController(t)
    fixture.allowed.add('agents.unapprove'); fixture.confirmRejected = true
    await c.refresh(); await c.showMaintenance()
    let focused = 0; const invoker = { isConnected: true, disabled: false, focus: () => focused++ }
    await c.unapprove({ currentTarget: invoker })
    if (boundary === 'epoch') epochs.viewEpoch++
    else if (boundary === 'selection') props.setup.application.routingRevision++
    else if (boundary === 'panel') await c.showOverview()
    else fixture.unmount()
    fixture.confirmations[0][2].onVnodeUnmounted()
    assert.equal(focused, 0, boundary)
  }
})
test('maintenance successful confirmation returns focus to the current maintenance result', async t => {
  const { c, fixture } = await onboardingController(t)
  fixture.allowed.add('agents.unapprove'); await c.refresh(); await c.showMaintenance()
  let invokerFocus = 0, resultFocus = 0
  const invoker = { isConnected: true, disabled: false, focus: () => invokerFocus++ }
  c.maintenanceHeading.value = { focus: () => resultFocus++ }
  await c.unapprove({ currentTarget: invoker })
  fixture.confirmations[0][2].onVnodeUnmounted()
  assert.equal(resultFocus, 1); assert.equal(invokerFocus, 0)
  assert.equal(c.status.value.state, 'pending')
})

test('a slug conflict is editable without replaying the create or discarding the draft', async t => {
  const { c, fixture } = await setupEditorController(t, { creating: true })
  c.domain.value = { suffix: 'apps.example.net' }
  c.fields.slug = 'stock'
  fixture.editError = { response: { status: 409, data: { tunnelCode: 'slug_taken' } } }
  await c.submit()
  assert.equal(c.conflict.value, false)
  assert.equal(c.unknown.value, false)
  assert.equal(c.error.value, translate('zh-CN', 'identity.error.slug_taken'))
  assert.equal(c.fields.slug, 'stock')
  assert.equal(fixture.creates.length, 1)
  assert.equal(fixture.creates[0].slug, 'stock')
  assert(!Object.hasOwn(fixture.creates[0], 'entryId'))
  fixture.editError = null
  c.fields.slug = 'stock-eu'
  await c.submit()
  assert.equal(fixture.creates[1].slug, 'stock-eu')
  assert.equal(fixture.creates[1].requestId, fixture.creates[0].requestId)
})
