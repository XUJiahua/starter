import test from 'node:test'
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import vm from 'node:vm'
import * as vue from 'vue'

// Actual component script/reactivity; API stubs are controller feedback, not
// browser, live authorization or WSS evidence.
async function healthController(t) {
  const source = await readFile(new URL('../../src/view/starter/tunnel/HealthPanel.vue', import.meta.url), 'utf8')
  const script = source.split('<script setup>')[1].split('</script>')[0].replace(/^import .*$/gm, '')
  const props = vue.reactive({ application: { id: 'A', title: 'app', routingRevision: 2 }, active: true, admitted: true, blocked: false, connectionStamp: 'nonce-1' })
  const epochs = vue.reactive({ sessionEpoch: 0, viewEpoch: 0 }), available = vue.ref(true)
  const fixture = { calls: [], allowed: new Set(['configure', 'check', 'history', 'schedule']), profile: { version: 1, routingRevision: 2, enabled: true, method: 'HEAD', path: '/health', expectedStatus: 0 }, schedule: { profileVersion: 1, state: 'not-configured' }, rows: [] }
  const api = name => async (...args) => {
    fixture.calls.push({ name, args })
    if (fixture.hooks?.[name]) return fixture.hooks[name](...args)
    if (name === 'app') return { data: { ...props.application, version: 4 } }
    if (name === 'profile') return { data: fixture.profile ? { ...fixture.profile } : null }
    if (name === 'schedule') return { data: { ...fixture.schedule } }
    if (name === 'history') return { data: fixture.rows }
    if (name === 'save') { fixture.profile = { ...args[2], version: args[2].version + 1, routingRevision: 2 }; fixture.schedule = { profileVersion: fixture.profile.version, state: 'not-configured' }; return { data: { ...fixture.profile } } }
    if (name === 'check') return { data: { state: 'complete', healthy: false, reachable: true, httpStatus: 503, historyStored: false, historyCode: 'unavailable', code: 'health_failed' } }
    if (name === 'setSchedule') { fixture.profile = { ...fixture.profile, version: fixture.profile.version + 1 }; fixture.schedule = { profileVersion: fixture.profile.version, state: 'active', lastRunState: 'never' }; return { data: fixture.schedule } }
  }
  const c = {}, scope = vue.effectScope()
  scope.run(() => vm.runInNewContext(script + '\nObject.assign(c,{load,readHistory,save,runCheck,toggleSchedule,recover,cancelOperation,openEditor,discardEditor,fields,dirty,baselineVersion,profile,monitor,monitorReady,result,rows,unknown,conflict,busy,ready,reading,editing,error,profileError,historyError,scheduleError,resultLabel,resultTone,trendText,scheduleLabel,heading,editHeading,actionable,comparison:typeof comparison === "undefined"?undefined:comparison,useComparedVersion:typeof useComparedVersion === "undefined"?undefined:useComparedVersion});', {
    ...vue, c, defineProps: () => props, defineEmits: () => () => {}, defineExpose: () => {}, useId: () => 'health', epochs, AbortController,
    session: { capture: () => ({ session: epochs.sessionEpoch, view: epochs.viewEpoch }), current: x => x.session === epochs.sessionEpoch && x.view === epochs.viewEpoch },
    usePageContext: () => ({ tenant: vue.ref('alpha'), principal: vue.ref('actor'), available }), usePageLoader: () => {}, onBeforeUnmount: fn => { fixture.unmount = fn },
    canAct: (_module, action) => fixture.allowed.has(action.split('.').at(-1)), errorText: () => '有限错误', discardOptions: x => x,
    confirmAction: async () => { if (fixture.confirm) await fixture.confirm() }, getApplication: api('app'), healthProfile: api('profile'), healthSchedule: api('schedule'), healthHistory: api('history'), saveHealthProfile: api('save'), checkHealth: api('check'), saveHealthSchedule: api('setSchedule')
  }))
  t.after(() => { fixture.unmount(); scope.stop() })
  return { c, fixture, props, epochs, available }
}
const count = (fixture, name) => fixture.calls.filter(x => x.name === name).length

test('health primary journey configure/check/history/edit invalidates current result without inventing continuous health', async t => {
  const { c, fixture } = await healthController(t)
  await c.load(); await c.openEditor(); c.fields.path = '/ready'; await c.save()
  assert.equal(c.profile.value.path, '/ready'); assert.equal(c.dirty.value, false)
  assert.equal(c.monitorReady.value, true)
  await c.runCheck()
  assert.equal(c.result.value.healthy, false); assert.equal(c.result.value.reachable, true)
  assert.equal(c.result.value.historyStored, false); assert.equal(c.resultLabel.value, '本次检查不符合预期')
  assert.equal(count(fixture, 'check'), 1); assert.equal(count(fixture, 'history'), 3)
  await c.openEditor(); c.fields.method = 'GET'; await c.save()
  assert.equal(c.result.value, null); assert.equal(c.profile.value.method, 'GET')
})
test('health same-epoch background refresh preserves edited fields and baseline; newer server version fences all submit paths', async t => {
  const { c, fixture } = await healthController(t)
  await c.load(); await c.openEditor(); c.fields.path = '/draft'
  await c.load(); assert.equal(c.fields.path, '/draft'); assert.equal(c.dirty.value, true)
  fixture.profile.version++; await c.load()
  assert.equal(c.conflict.value, true); assert.equal(c.baselineVersion.value, 1)
  await c.save(); await c.runCheck(); assert.equal(count(fixture, 'save'), 0); assert.equal(count(fixture, 'check'), 0)
  await c.recover(); assert.equal(c.fields.path, '/draft'); assert.equal(c.comparison.value.path, '/health')
  c.useComparedVersion(); assert.equal(c.baselineVersion.value, 2); assert.equal(c.conflict.value, false); assert.equal(c.dirty.value, true)
  await c.discardEditor(); assert.equal(c.fields.path, '/health'); assert.equal(c.dirty.value, false)
})
test('health pending check owns busy across background refresh; cancel/read-only recover never replays a mutation', async t => {
  const { c, fixture } = await healthController(t); await c.load()
  const held = Promise.withResolvers(); fixture.hooks = { check: () => held.promise }
  const pending = c.runCheck(); await c.load(); assert.equal(c.busy.value, true)
  c.cancelOperation(); assert.equal(c.unknown.value, 'check'); assert.equal(c.busy.value, false)
  await c.recover(); assert.equal(c.unknown.value, '')
  held.resolve({ data: { healthy: true, state: 'complete' } }); await pending
  assert.equal(c.result.value, null); assert.equal(count(fixture, 'check'), 1)
})
test('health unknown check without history rights remains unresolved; no unauthorized history/schedule request', async t => {
  const { c, fixture } = await healthController(t)
  fixture.allowed = new Set(['check']); await c.load()
  assert.equal(count(fixture, 'history'), 0); assert.equal(count(fixture, 'schedule'), 0)
  fixture.hooks = { check: async () => { throw Error('not public') } }; await c.runCheck(); await c.recover()
  assert.equal(c.unknown.value, 'check'); await c.runCheck(); assert.equal(count(fixture, 'check'), 1)
  await c.save(); await c.toggleSchedule(); assert.equal(count(fixture, 'save'), 0); assert.equal(count(fixture, 'setSchedule'), 0)
})
test('health history/schedule read failures do not withdraw a known current profile or pretend empty healthy history', async t => {
  const { c, fixture } = await healthController(t)
  fixture.hooks = { history: async () => { throw Error('private failure') }, schedule: async () => { throw Error('private failure') } }
  await c.load(); assert.equal(c.ready.value, true); assert.ok(c.historyError.value); assert.ok(c.scheduleError.value)
  assert.equal(c.monitorReady.value, false); assert.equal(c.result.value, null)
  await c.runCheck(); assert.equal(count(fixture, 'check'), 1); assert.equal(c.result.value.httpStatus, 503)
})
test('health known schedule POST followed by read failure stays unknown until independently successful schedule read', async t => {
  const { c, fixture } = await healthController(t); await c.load()
  fixture.hooks = { schedule: async () => { throw Error('read failed') } }
  await c.toggleSchedule(); assert.equal(count(fixture, 'setSchedule'), 1); assert.equal(c.unknown.value, 'schedule-read')
  await c.recover(); assert.equal(c.unknown.value, 'schedule-read'); assert.equal(c.monitorReady.value, false)
  fixture.hooks = {}; await c.recover(); assert.equal(c.unknown.value, ''); assert.equal(c.monitor.value.state, 'active')
  assert.equal(c.monitor.value.lastRunState, 'never'); assert.equal(c.scheduleLabel.value, '监测授权已保存')
  assert.equal(count(fixture, 'setSchedule'), 1)
})
test('health stale profile GET and stale check cannot overwrite a new actor/target; permission loss cancels owned wait', async t => {
  const { c, fixture, epochs, available } = await healthController(t)
  await c.load(); const held = Promise.withResolvers(); fixture.hooks = { check: () => held.promise }
  const pending = c.runCheck(); available.value = false; await vue.nextTick()
  assert.equal(c.busy.value, false); assert.equal(c.ready.value, false)
  held.resolve({ data: { healthy: true } }); await pending; assert.equal(c.result.value, null)
  available.value = true; epochs.viewEpoch++; await vue.nextTick()
  const read = Promise.withResolvers(); let reads = 0; fixture.hooks = { profile: () => ++reads === 1 ? read.promise : Promise.resolve({ data: { ...fixture.profile } }) }; const loading = c.load()
  epochs.sessionEpoch++; await vue.nextTick(); fixture.hooks = {}
  read.resolve({ data: { version: 99, path: '/stale', routingRevision: 2 } }); await loading
  assert.notEqual(c.profile.value?.version, 99)
})
test('health connection proof changes clear current result while display-only rename preserves it', async t => {
  const { c, props } = await healthController(t); await c.load(); await c.runCheck()
  props.application.title = 'renamed'; await vue.nextTick(); assert.equal(c.result.value.httpStatus, 503)
  props.connectionStamp = 'nonce-2'; assert.equal(c.result.value, null)
  await c.openEditor(); c.fields.path = '/draft'; props.active = false; props.active = true; await vue.nextTick(); await vue.nextTick()
  assert.equal(c.fields.path, '/draft')
})
test('health delayed discard confirmation cannot adopt configuration or focus a later view', async t => {
  const { c, fixture, epochs } = await healthController(t); await c.load(); await c.openEditor(); c.fields.path = '/draft'; c.unknown.value = 'save'
  const held = Promise.withResolvers(); fixture.confirm = () => held.promise
  const recovering = c.recover(), before = count(fixture, 'profile')
  epochs.viewEpoch++; await vue.nextTick(); held.resolve(); await recovering
  assert.equal(count(fixture, 'profile'), before + 1, 'only new-view watcher may load; old confirmation must not add another read')
})

test('health parent setup uncertainty cancels in-flight health without losing editable inputs', async t => {
  const { c, props, fixture } = await healthController(t); await c.load(); await c.openEditor(); c.fields.path = '/draft'; await c.discardEditor()
  const held = Promise.withResolvers(); fixture.hooks = { check: () => held.promise }; const pending = c.runCheck()
  props.blocked = true; await vue.nextTick()
  assert.equal(c.busy.value, false); assert.equal(c.unknown.value, 'check'); assert.equal(c.result.value, null)
  held.resolve({ data: { state: 'complete', healthy: true } }); await pending; assert.equal(c.result.value, null)
})

const rejected = status => ({ response: { status } })
test('health explicit 400 preserves draft and permits corrected explicit save without adopting server or auto retry', async t => {
  const { c, fixture } = await healthController(t); await c.load(); await c.openEditor(); c.fields.path = '/bad?query'
  fixture.hooks = { save: async () => { throw rejected(400) } }; await c.save()
  assert.equal(c.unknown.value, ''); assert.equal(c.conflict.value, false); assert.equal(c.fields.path, '/bad?query')
  assert.equal(c.dirty.value, true); assert.equal(count(fixture, 'save'), 1)
  fixture.hooks = {}; c.fields.path = '/fixed'; await c.save()
  assert.equal(count(fixture, 'save'), 2); assert.equal(c.profile.value.path, '/fixed'); assert.equal(c.dirty.value, false)
})
test('health save/check/schedule distinguish confirmed 400/403 rejections from submitted unknown writes', async t => {
  for (const name of ['save', 'check', 'setSchedule']) for (const status of [400, 403]) await t.test(`${name}:${status}`, async t => {
    const { c, fixture } = await healthController(t); await c.load()
    fixture.hooks = { [name]: async () => { throw rejected(status) } }
    await (name === 'save' ? c.save() : name === 'check' ? c.runCheck() : c.toggleSchedule())
    assert.equal(c.unknown.value, ''); assert.equal(c.conflict.value, false); assert.equal(c.busy.value, false); assert.ok(c.error.value)
    assert.equal(count(fixture, name), 1)
    fixture.hooks = {}; await (name === 'save' ? c.save() : name === 'check' ? c.runCheck() : c.toggleSchedule()); assert.equal(count(fixture, name), 2)
  })
})
test('health check-only explicit 409 recovers current profile without history/configure rights or another write', async t => {
  const { c, fixture } = await healthController(t); fixture.allowed = new Set(['check']); await c.load()
  fixture.hooks = { check: async () => { throw rejected(409) } }; await c.runCheck()
  assert.equal(c.unknown.value, ''); assert.equal(c.conflict.value, true)
  fixture.profile.version++; await c.recover()
  assert.equal(c.conflict.value, false); assert.equal(c.unknown.value, ''); assert.equal(c.profile.value.version, 2)
  assert.equal(count(fixture, 'history'), 0); assert.equal(count(fixture, 'save'), 0); assert.equal(count(fixture, 'setSchedule'), 0); assert.equal(count(fixture, 'check'), 1)
  fixture.hooks = {}; await c.runCheck(); assert.equal(count(fixture, 'check'), 2)
})
test('health explicit 409 reads for comparison without discarding draft and requires explicit current-version continuation', async t => {
  const { c, fixture } = await healthController(t); await c.load(); await c.openEditor(); c.fields.path = '/draft'
  fixture.hooks = { save: async () => { throw rejected(409) } }; await c.save()
  assert.equal(c.unknown.value, ''); assert.equal(c.conflict.value, true)
  fixture.profile = { ...fixture.profile, version: 2, path: '/other' }; fixture.hooks = {}; await c.load()
  assert.equal(c.conflict.value, true); assert.equal(c.fields.path, '/draft')
  await c.recover(); assert.equal(c.fields.path, '/draft'); assert.equal(c.baselineVersion.value, 1)
  assert.equal(c.comparison.value.path, '/other'); assert.equal(c.conflict.value, true)
  await c.save(); assert.equal(count(fixture, 'save'), 1)
  c.useComparedVersion(); assert.equal(c.baselineVersion.value, 2); assert.equal(c.fields.path, '/draft'); assert.equal(c.dirty.value, true)
  await c.save(); assert.equal(count(fixture, 'save'), 2)
  assert.equal(fixture.calls.filter(x => x.name === 'save')[1].args[2].version, 2)
})
test('health failed or late conflict reconciliation cannot unlock a version or replace the draft', async t => {
  const { c, fixture, props } = await healthController(t); await c.load(); await c.openEditor(); c.fields.path = '/draft'; c.conflict.value = true
  fixture.hooks = { profile: async () => { throw rejected(503) } }; await c.recover()
  assert.equal(c.conflict.value, true); assert.equal(c.fields.path, '/draft'); assert.equal(c.baselineVersion.value, 1)
  const held = Promise.withResolvers(); fixture.hooks = { profile: () => held.promise }; const recovering = c.recover()
  props.active = false; held.resolve({ data: { ...fixture.profile, version: 9 } }); await recovering
  assert.equal(c.conflict.value, true); assert.equal(c.fields.path, '/draft'); assert.equal(c.baselineVersion.value, 1)
})
test('health blocked initial load never starts a read; unblock restores reading and obsolete completion cannot release newer owner', async t => {
  const { c, fixture, props } = await healthController(t)
  props.blocked = true; await c.load(); assert.equal(c.reading.value, false); assert.equal(count(fixture, 'profile'), 0)
  const first = Promise.withResolvers(), second = Promise.withResolvers(); let reads = 0
  fixture.hooks = { profile: () => ++reads === 1 ? first.promise : second.promise }
  props.blocked = false; await vue.nextTick(); assert.equal(c.reading.value, true)
  props.blocked = true; assert.equal(c.reading.value, false)
  props.blocked = false; await vue.nextTick(); assert.equal(c.reading.value, true)
  first.resolve({ data: { ...fixture.profile, version: 8 } }); await vue.nextTick(); await vue.nextTick()
  assert.equal(c.reading.value, true); assert.notEqual(c.profile.value?.version, 8)
  second.resolve({ data: { ...fixture.profile } }); await new Promise(setImmediate) // Drain the settled API promises, without a timed sleep or polling.
  assert.equal(c.reading.value, false); assert.equal(c.ready.value, true)
})
test('health an inactive view cannot adopt or retain a reading lock from its old read', async t => {
  const { c, fixture, props } = await healthController(t)
  const held = Promise.withResolvers(); fixture.hooks = { profile: () => held.promise }; const loading = c.load()
  props.active = false; await vue.nextTick(); held.resolve({ data: { ...fixture.profile, version: 8 } }); await loading
  assert.equal(c.reading.value, false); assert.equal(c.profile.value, null)
})
test('health old check response cannot regain green after connection stamp changes; next explicit check is usable', async t => {
  const { c, fixture, props } = await healthController(t); await c.load()
  const held = Promise.withResolvers(); fixture.hooks = { check: () => held.promise }; const pending = c.runCheck()
  props.admitted = false; props.connectionStamp = 'recovering'; props.connectionStamp = 'nonce-1' // A -> B -> A must not revive the old operation.
  props.admitted = true
  held.resolve({ data: { state: 'complete', healthy: true, historyStored: true } }); await pending
  assert.equal(c.result.value, null); assert.notEqual(c.resultTone.value, 'success'); assert.equal(c.busy.value, false)
  fixture.hooks = {}; await c.runCheck(); assert.equal(c.result.value.httpStatus, 503); assert.equal(count(fixture, 'check'), 2)
})
test('health pure connection change does not discard independent save or schedule confirmation', async t => {
  for (const name of ['save', 'setSchedule']) await t.test(name, async t => {
    const { c, fixture, props } = await healthController(t); await c.load()
    const entered = Promise.withResolvers(), held = Promise.withResolvers()
    fixture.hooks = { [name]: async () => { entered.resolve(); await held.promise; if (name === 'save') fixture.profile = { ...fixture.profile, path: '/saved', version: 2 }; else { fixture.profile = { ...fixture.profile, version: 2 }; fixture.schedule = { state: 'active', profileVersion: 2 } } return { data: { ...fixture.profile } } } }
    if (name === 'save') { await c.openEditor(); c.fields.path = '/saved' }
    const pending = name === 'save' ? c.save() : c.toggleSchedule(); await entered.promise
    props.connectionStamp = 'different-connection'; held.resolve(); await pending
    assert.equal(c.unknown.value, ''); assert.equal(c.busy.value, false)
    if (name === 'save') assert.equal(c.profile.value.path, '/saved'); else assert.equal(c.monitor.value.state, 'active')
  })
})
test('health no-response and 5xx remain unknown for each mutation family and never replay automatically', async t => {
  for (const name of ['save', 'check', 'setSchedule']) for (const err of [Error('private network text'), rejected(503)]) await t.test(name + (err.response ? ':503' : ':network'), async t => {
    const { c, fixture } = await healthController(t); await c.load()
    fixture.hooks = { [name]: async () => { throw err } }; await (name === 'save' ? c.save() : name === 'check' ? c.runCheck() : c.toggleSchedule())
    assert.ok(c.unknown.value); assert.equal(count(fixture, name), 1)
    await (name === 'save' ? c.save() : name === 'check' ? c.runCheck() : c.toggleSchedule()); assert.equal(count(fixture, name), 1)
  })
})
test('health known schedule write followed by explicit 403 read remains a read-recovery obligation, not a rejected write', async t => {
  const { c, fixture } = await healthController(t); await c.load()
  fixture.hooks = { schedule: async () => { throw rejected(403) } }; await c.toggleSchedule()
  assert.equal(c.unknown.value, 'schedule-read'); assert.equal(count(fixture, 'setSchedule'), 1)
  await c.recover(); assert.equal(c.unknown.value, 'schedule-read'); assert.equal(count(fixture, 'setSchedule'), 1)
})

test('health schedule conflict reconciliation needs its own current state but no history/configure grant or write replay', async t => {
  const { c, fixture } = await healthController(t); fixture.allowed = new Set(['check', 'schedule']); await c.load()
  fixture.hooks = { setSchedule: async () => { throw rejected(409) } }; await c.toggleSchedule()
  assert.equal(c.conflict.value, true); assert.equal(c.unknown.value, '')
  fixture.profile.version++; fixture.schedule.profileVersion++; await c.recover()
  assert.equal(c.conflict.value, false); assert.equal(c.monitorReady.value, true)
  assert.equal(count(fixture, 'setSchedule'), 1); assert.equal(count(fixture, 'save'), 0); assert.equal(count(fixture, 'history'), 0)
})

test('health conflict read finishing after a newly opened editor preserves the newly entered draft', async t => {
  const { c, fixture } = await healthController(t); await c.load(); c.conflict.value = true; fixture.profile.version++
  const entered = Promise.withResolvers(), held = Promise.withResolvers()
  fixture.hooks = { history: async () => { entered.resolve(); await held.promise; return { data: [] } } }
  const recovering = c.recover(); await entered.promise
  await c.openEditor(); c.fields.path = '/new-draft'; held.resolve(); await recovering
  assert.equal(c.fields.path, '/new-draft'); assert.equal(c.comparison.value.version, 2); assert.equal(c.baselineVersion.value, 1)
})

test('health real component trend keeps profile routing and unknown facts distinct across three failures and recovery', async t => {
  const { c, fixture } = await healthController(t)
  const failed = i => ({ id: String(i), profileVersion: 1, routingRevision: 2, healthy: false, httpStatus: 503 })
  fixture.rows = [failed(3), failed(2), failed(1)]; await c.load()
  assert.equal(c.trendText.value, '最近连续 3 次实际观测不符合预期，请核对目标应用')
  fixture.rows = [{ ...failed(4), healthy: true, httpStatus: 200 }, ...fixture.rows]; await c.readHistory()
  assert.equal(c.trendText.value, '最近一次实际观测已恢复符合预期')
  fixture.rows = [failed(3), { ...failed(2), healthy: null }, failed(1)]; await c.readHistory()
  assert.equal(c.trendText.value, '本页按时间倒序展示实际观测；延后和未知不作健康失败')
  fixture.rows = [failed(3), { ...failed(2), profileVersion: 99 }, failed(1)]; await c.readHistory()
  assert.equal(c.trendText.value, '本页按时间倒序展示实际观测；延后和未知不作健康失败')
  fixture.rows = [failed(3), { ...failed(2), routingRevision: 99 }, failed(1)]; await c.readHistory()
  assert.equal(c.trendText.value, '本页按时间倒序展示实际观测；延后和未知不作健康失败')
  await c.runCheck(); assert.equal(c.result.value.historyStored, false)
  assert.equal(c.resultLabel.value, '本次检查不符合预期')
  fixture.hooks = { check: async () => ({ data: { state: 'deferred', healthy: null, historyStored: false } }) }
  await c.runCheck(); assert.equal(c.resultLabel.value, '检查已延后，请先核对连接、准入或容量')
})
