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

test('each reservation needs its own uncached, open response from the expected edge',async()=>{
 const {startHeldRequests,requireHeldRequests}=await import('./runtime-env/tunnel-capacity.mjs')
 const {runInNewContext}=await import('node:vm')
 for(const fault of ['none','wrong-edge','full','fetch','early-close']){
  const paths=[],window={}
  const fetch=async(path,{cache,signal})=>{
   const first=!paths.length
   paths.push({path,cache})
   if(first&&fault==='fetch')throw new TypeError('private')
   const full=first&&fault==='full'
   const headers=new Headers({'x-tunnel-fixture-edge':first&&fault==='wrong-edge'?'b':'a','x-starter-tunnel-error':full?'gateway_capacity':'private'})
   return {status:full?429:200,headers,text:()=>first&&fault==='early-close'?Promise.resolve():new Promise(resolve=>signal.addEventListener('abort',resolve,{once:true}))}
  }
  runInNewContext('('+startHeldRequests.toString()+')()',{window,fetch,AbortController,performance})
  await setImmediate()
  const {controllers,pending,rows}=window.capacityHeld
  try{
   assert.equal(paths.length,6)
   assert.equal(new Set(paths.map(r=>r.path)).size,6)
   assert.ok(paths.every(r=>r.cache==='no-store'&&r.path.startsWith('/held?')))
   const snapshot=structuredClone(rows)
   assert.doesNotMatch(JSON.stringify(snapshot),/private/)
   if(fault==='none'){
    requireHeldRequests('a',snapshot)
    assert.throws(()=>requireHeldRequests('a',snapshot.slice(1)))
    assert.throws(()=>requireHeldRequests('a',[...snapshot.slice(1),snapshot[1]]))
   }else assert.throws(()=>requireHeldRequests('a',snapshot))
  }finally{for(const c of controllers)c.abort();await Promise.all(pending)}
 }
})
