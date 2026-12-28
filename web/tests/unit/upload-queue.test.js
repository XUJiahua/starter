import test from 'node:test'
import assert from 'node:assert/strict'
import vm from 'node:vm'
import { readFile } from 'node:fs/promises'
import { isUnknownMutation } from '../../src/starter/errors.js'
import { useWriteOutcome } from '../../src/starter/write-outcome.js'

// Run the actual queue and shared mutation handler together, controlling only transport and context.
async function queueHarness(upload) {
  const component = await readFile(new URL('../../src/view/starter/attachments.vue', import.meta.url), 'utf8')
  const shared = await readFile(new URL('../../src/starter/crud.js', import.meta.url), 'utf8')
  const ref = value => ({ value })
  const scope = { fileInput: ref(null), uploadDisabled: ref(false), queue: ref([]), uploading: ref(false), queueKey: 0,
    uploadViewActive: true, session: { capture: () => ({}), current: () => scope.uploadViewActive },
    reactive: x => x, fileProblem: () => '', t: x => x, errorText: () => 'upload failed', api: { uploadAttachment: upload },
    result: ref(null), saving: ref(false), failure: ref(null), editorOpen: ref(false), conflict: ref(false), comparison: ref(null),
    ...useWriteOutcome(), fieldErrors: ref([]), options: { fields: ['name'] }, isUnknownMutation, tenant: ref('alpha'), load: async () => {} }
  const mutate = vm.runInNewContext('(' + shared.match(/async function mutate\(run, target,[\s\S]*?\n {2}\}/)[0] + ')', scope)
  scope.crud = { tenant: scope.tenant, available: ref(true), canCreate: ref(true), outcomeUnknown: scope.outcomeUnknown,
    failure: scope.failure, load: scope.load, setResult: () => {}, mutate }
  const pick = vm.runInNewContext('(' + component.match(/async function pickFiles\(list\) \{[\s\S]*?\n\}/)[0] + ')', scope)
  return { scope, pick }
}
const files = [{ name: 'first.txt' }, { name: 'second.txt' }]

for (const failure of [new Error('response lost'), { response: { status: 500 } }]) test(`unknown upload stops the queue and locks further writes: ${failure.message || '500'}`, async () => {
  let calls = 0
  const { scope, pick } = await queueHarness(async () => { calls++; throw failure })
  await pick(files)
  assert.equal(calls, 1)
  assert.equal(scope.outcomeUnknown.value, true)
  assert.equal(scope.singleUnknown.value, true)
  assert.equal(scope.uploading.value, false)
})

test('a departed view cannot send the next queued upload', async () => {
  const response = Promise.withResolvers()
  let calls = 0
  const { scope, pick } = await queueHarness(() => { if (++calls > 1) return Promise.resolve({ data: {} }); return response.promise })
  const pending = pick(files)
  scope.uploadViewActive = false
  response.resolve({ data: {} })
  await pending
  assert.equal(calls, 1)
})

test('known refusal allows the next file; successful uploads remain sequential', async () => {
  let calls = 0
  const { scope, pick } = await queueHarness(async () => { if (++calls === 1) throw { response: { status: 400 } }; return { data: {} } })
  await pick(files)
  assert.equal(calls, 2)
  assert.equal(scope.outcomeUnknown.value, false)
  assert.equal(scope.queue.value[1].state, 'done')
})

for (const reason of ['tenant', 'session', 'permission', 'unavailable']) test(`queued uploads stop after ${reason} changes`, async () => {
  const response = Promise.withResolvers()
  let calls = 0
  const { scope, pick } = await queueHarness(() => { calls++; return response.promise })
  const pending = pick(files)
  if (reason === 'tenant') scope.tenant.value = 'beta'
  if (reason === 'session') scope.session.current = () => false
  if (reason === 'permission') scope.crud.canCreate.value = false
  if (reason === 'unavailable') scope.crud.available.value = false
  response.resolve({ data: {} })
  await pending
  assert.equal(calls, 1)
  assert.equal(scope.queue.value[1].state, 'stopped')
  assert.equal(scope.queue.value[1].file, null)
})
