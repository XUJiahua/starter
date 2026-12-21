import assert from 'node:assert/strict'
import test from 'node:test'
import {setImmediate} from 'node:timers/promises'
import {withSharedSlowReader} from './runtime-env/tunnel-capacity.mjs'

test('slow command error survives a later workload assertion and both branches finish', async () => {
  const original = Object.assign(new Error('fixture failed'), {exitCode: 7})
  let joined = false
  const run = withSharedSlowReader(Promise.reject(original), async () => {
    await setImmediate()
    joined = true
    throw new Error('secondary file count failure')
  })
  await assert.rejects(run, error => error === original)
  assert.equal(joined, true)
})

test('a successful workload cannot turn a failed command into a pass', async () => {
  const original = new Error('slow command failed')
  await assert.rejects(withSharedSlowReader(Promise.reject(original), async () => true), error => error === original)
})

test('malformed slow reader output fails even when the workload succeeds', async () => {
  await assert.rejects(withSharedSlowReader(Promise.resolve('{'), async () => true), SyntaxError)
})

test('an earlier workload failure survives a late reader failure', async () => {
  const original = new Error('upload failed')
  const command = setImmediate().then(() => { throw new Error('late reader failure') })
  await assert.rejects(withSharedSlowReader(command, async () => { throw original }), error => error === original)
})

test('successful execution preserves the reader and workload measurements', async () => {
  const run = withSharedSlowReader(Promise.resolve(Buffer.from('{"readBytes":1024}')), async reader => {
    assert.equal((await reader).readBytes, 1024)
    return {gatewayP95: 20}
  })
  assert.deepEqual(await run, [{readBytes: 1024}, {gatewayP95: 20}])
})
