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
  scope.run(() => vm.runInNewContext(script + '\nObject.assign(c,{load,readHistory,save,runCheck,toggleSchedule,recover,cancelOperation,openEditor,discardEditor,fields,dirty,baselineVersion,profile,monitor,monitorReady,result,rows,unknown,conflict,busy,ready,editing,profileError,historyError,scheduleError,resultLabel,resultTone,scheduleLabel,heading,editHeading,actionable});', {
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
  await c.recover(); assert.equal(c.fields.path, '/health'); assert.equal(c.baselineVersion.value, 2)
  assert.equal(c.conflict.value, false); assert.equal(c.dirty.value, false)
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
  await c.toggleSchedule(); assert.equal(count(fixture, 'setSchedule'), 1); assert.equal(c.unknown.value, 'schedule')
  await c.recover(); assert.equal(c.unknown.value, 'schedule'); assert.equal(c.monitorReady.value, false)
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
