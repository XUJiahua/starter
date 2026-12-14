import {test} from 'node:test'
import assert from 'node:assert/strict'
import {requireNativeEvidence,nativeStages} from './verify-agent-native.mjs'
const binding={managerId:'11111111-1111-4111-8111-111111111111',allocationId:'22222222-2222-4222-8222-222222222222',sourceHash:'a'.repeat(64),buildId:'33333333-3333-4333-8333-333333333333'}
const report=()=>({format:'starter-edge-native/v1',status:'passed',...binding,agentId:'44444444-4444-4444-8444-444444444444',slots:['55555555-5555-4555-8555-555555555555','66666666-6666-4666-8666-666666666666'],nativeUid:997,mainPids:[1234,2345],stages:[...nativeStages],cleanup:'success'})
const pkg='github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel',name='TestNativeUbuntuSystemdAgentLifecycle'
const raw=(action='pass')=>Buffer.from([{Action:'run',Package:pkg,Test:name},{Action:action,Package:pkg,Test:name},{Action:action==='pass'?'pass':'fail',Package:pkg}].map(e=>JSON.stringify(e)).join('\n'))
test('native receipt requires same Source Build allocation actual case and exact cleanup',()=>{
 assert.equal(requireNativeEvidence(report(),raw(),binding),true)
 for(const edit of [r=>{r.buildId=binding.managerId},r=>{r.sourceHash='b'.repeat(64)},r=>{r.allocationId=binding.managerId},r=>{r.cleanup='failed'},r=>{r.status='failed'},r=>{r.stages.pop()},r=>{r.stages.push('invented')},r=>{r.slots[1]=r.slots[0]},r=>{r.mainPids[1]=r.mainPids[0]},r=>{r.nativeUid=0},r=>{r.secret='forbidden'}]){const r=report();edit(r);assert.throws(()=>requireNativeEvidence(r,raw(),binding))}
 for(const action of ['fail','skip'])assert.throws(()=>requireNativeEvidence(report(),raw(action),binding),/actually execute/)
 assert.throws(()=>requireNativeEvidence(report(),Buffer.from(''),binding),/actually execute/)
 assert.throws(()=>requireNativeEvidence(report(),Buffer.concat([raw(),Buffer.from('\n'),raw()]),binding),/actually execute/)
})
test('failure-only install observation cannot become native success evidence',()=>{
 for(const status of ['failed','passed']){
  const r={...report(),status,installFailure:{verb:'service-install',stage:'preparation',code:'preparation_failed',exitCode:1,resultValid:true}}
  assert.throws(()=>requireNativeEvidence(r,raw(),binding),/incomplete native/)
 }
})
