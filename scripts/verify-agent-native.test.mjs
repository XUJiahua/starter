import {test} from 'node:test'
import assert from 'node:assert/strict'
import {createHash} from 'node:crypto'
import {requireNativeEvidence,nativeStages,summarizeNativeCleanupEvidence,nativeCleanupSucceeded} from './verify-agent-native.mjs'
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

test('platform proof is additional to exact native lifecycle and binds restored fixed directory identity',async()=>{
 const {requireNativePlatformEvidence:check}=await import('./verify-agent-native.mjs')
 const fact=(inode,mode='0755')=>({available:true,directory:true,nonSymlink:true,rootOwner:true,uid:0,gid:42,noSpecialBits:true,mode,device:'2049',inode})
 const absent=()=>Object.fromEntries(['optParent','stateParent','base','state','unit','wants','lock','account','group','service'].map(k=>[k,'absent']))
 const fixture=mode=>({format:'starter-native-platform/v1',status:'passed',...binding,agentId:report().agentId,exclusiveRunner:true,before:{root:fact('2'),opt:fact('3',mode)},prepared:{root:fact('2'),opt:fact('3')},after:{root:fact('2'),opt:fact('3',mode)},namespaceBefore:absent(),namespacePrepared:absent(),namespaceAfter:absent(),changeIntent:mode==='0777',changed:mode==='0777',preparationConfirmed:true,restoreState:mode==='0777'?'restored':'not-needed',code:'complete',preparationCode:'prepared',restoreCode:'',nativeCleanup:'success'})
 // Original native proof accepts its own valid record, never an absent platform proof.
 assert.equal(requireNativeEvidence(report(),raw(),binding),true)
 assert.throws(()=>check(null,report(),binding))
 for(const mode of ['0755','0777']){
  assert.equal(check(fixture(mode),report(),binding),true)
  for(const edit of [r=>{r.buildId=binding.managerId},r=>{r.managerId=binding.allocationId},r=>{r.sourceHash='b'.repeat(64)},r=>{r.agentId=binding.managerId},r=>{r.status='failed'},r=>{r.exclusiveRunner=false},r=>{r.nativeCleanup='failed'},r=>{r.restoreCode='unknown'},r=>{r.preparationCode='unknown'},r=>{r.preparationConfirmed=false},r=>{r.changeIntent=!r.changeIntent},r=>{r.changed=!r.changed},r=>{r.restoreState='blocked'},r=>{r.before.opt.mode='0775'},r=>{r.after.opt.mode='0700'},r=>{r.prepared.root.mode='0700'},r=>{r.prepared.opt.mode='0777'},r=>{r.after.opt.inode='4'},r=>{r.prepared.root.device='4'},r=>{r.after.opt.rootOwner=false},r=>{r.before.opt.nonSymlink=false},r=>{r.after.root.mode='0777'},r=>{r.after.opt.inode='18446744073709551616'},r=>{r.before.opt.device='01'},r=>{r.extra='forbidden'},r=>{r.before.opt.extra='forbidden'},r=>{r.namespaceAfter.secret='forbidden'}]){
   const p=fixture(mode);edit(p);assert.throws(()=>check(p,report(),binding))
  }
  for(const key of ['namespaceBefore','namespacePrepared','namespaceAfter'])for(const field of Object.keys(absent()))for(const state of ['present','unknown']){const p=fixture(mode);p[key][field]=state;assert.throws(()=>check(p,report(),binding))}
 }
})

test('platform UID GID proof preserves initial group and rejects missing malformed or changed ownership',async()=>{
 const {requireNativePlatformEvidence:check}=await import('./verify-agent-native.mjs')
 const fact=(inode,gid,mode='0755')=>({available:true,directory:true,nonSymlink:true,rootOwner:true,uid:0,gid,noSpecialBits:true,mode,device:'2049',inode})
 const absent=()=>Object.fromEntries(['optParent','stateParent','base','state','unit','wants','lock','account','group','service'].map(k=>[k,'absent']))
 const fixture=()=>({format:'starter-native-platform/v1',status:'passed',...binding,agentId:report().agentId,exclusiveRunner:true,before:{root:fact('2',23),opt:fact('3',42,'0777')},prepared:{root:fact('2',23),opt:fact('3',42)},after:{root:fact('2',23),opt:fact('3',42,'0777')},namespaceBefore:absent(),namespacePrepared:absent(),namespaceAfter:absent(),changeIntent:true,changed:true,preparationConfirmed:true,restoreState:'restored',code:'complete',preparationCode:'prepared',restoreCode:'',nativeCleanup:'success'})
 assert.equal(check(fixture(),report(),binding),true)
 for(const phase of ['before','prepared','after'])for(const path of ['root','opt']){
  for(const field of ['uid','gid'])for(const value of [undefined,'0',null,-1,0.5,4294967296,NaN,Infinity]){
   const p=fixture();if(value===undefined)delete p[phase][path][field];else p[phase][path][field]=value
   assert.throws(()=>check(p,report(),binding))
  }
  for(const edit of [f=>{f.uid=99;f.rootOwner=true},f=>{f.uid=0;f.rootOwner=false},f=>{f.gid=99}]){const p=fixture();edit(p[phase][path]);assert.throws(()=>check(p,report(),binding))}
 }
})

test('wrapper cleanup summary separates native/platform/upgrade and blocks missing mismatch or actual failure',()=>{
 const sha=b=>createHash('sha256').update(b).digest('hex')
 const receipt=(field,value)=>Buffer.from(JSON.stringify({format:'synthetic-cleanup',[field]:value}))
 const entry=(field,value,verified=true)=>{const bytes=receipt(field,value);return {bytes,field,verifiedSHA256:verified?sha(bytes):null}}
 const native=entry('cleanup','success'),platform=entry('nativeCleanup','success'),upgrade=entry('cleanup','success')
 const normal=summarizeNativeCleanupEvidence({native,platform,upgrade})
 assert.deepEqual(normal,{native:{status:'success',sha256:sha(native.bytes)},platform:{status:'success',sha256:sha(platform.bytes)},upgrade:{status:'success',sha256:sha(upgrade.bytes)}})
 assert.equal(nativeCleanupSucceeded(normal),true)
 const noUpgrade=summarizeNativeCleanupEvidence({native,platform,upgrade:{bytes:null,field:'cleanup',requested:false}})
 assert.equal(noUpgrade.upgrade.status,'not-requested');assert.equal(nativeCleanupSucceeded(noUpgrade,{upgrade:false}),true);assert.equal(nativeCleanupSucceeded(noUpgrade,{upgrade:true}),false)
 const missingNative=summarizeNativeCleanupEvidence({native:{bytes:null,field:'cleanup'},platform,upgrade})
 assert.equal(missingNative.native.status,'missing');assert.equal(nativeCleanupSucceeded(missingNative),false)
 const missingPlatform=summarizeNativeCleanupEvidence({native,platform:{bytes:null,field:'nativeCleanup'},upgrade})
 assert.equal(missingPlatform.platform.status,'missing');assert.equal(nativeCleanupSucceeded(missingPlatform),false)
 const missingUpgrade=summarizeNativeCleanupEvidence({native,platform,upgrade:{bytes:null,field:'cleanup',requested:true}})
 assert.equal(missingUpgrade.upgrade.status,'missing');assert.equal(nativeCleanupSucceeded(missingUpgrade),false)
 const mismatch=summarizeNativeCleanupEvidence({native:{...native,verifiedSHA256:'f'.repeat(64)},platform,upgrade})
 assert.equal(mismatch.native.status,'mismatch');assert.equal(nativeCleanupSucceeded(mismatch),false)
 const unverified=summarizeNativeCleanupEvidence({native:{bytes:native.bytes,field:'cleanup',verifiedSHA256:null},platform,upgrade})
 assert.equal(unverified.native.status,'unconfirmed');assert.equal(nativeCleanupSucceeded(unverified),false)
 const failedNative=summarizeNativeCleanupEvidence({native:entry('cleanup','failed'),platform,upgrade})
 assert.equal(failedNative.native.status,'failed');assert.equal(nativeCleanupSucceeded(failedNative),false)
 const failedPlatform=summarizeNativeCleanupEvidence({native,platform:entry('nativeCleanup','failed'),upgrade})
 assert.equal(failedPlatform.platform.status,'failed');assert.equal(nativeCleanupSucceeded(failedPlatform),false)
 const mixed=summarizeNativeCleanupEvidence({native,platform,upgrade:entry('cleanup','not-created')})
 assert.equal(mixed.native.status,'success');assert.equal(mixed.platform.status,'success');assert.equal(mixed.upgrade.status,'not-created');assert.equal(nativeCleanupSucceeded(mixed),false)
 const bad=Buffer.from('not-json')
 const unknown=summarizeNativeCleanupEvidence({native:{bytes:bad,field:'cleanup',verifiedSHA256:sha(bad)},platform,upgrade})
 assert.equal(unknown.native.status,'unknown');assert.equal(nativeCleanupSucceeded(unknown),false)
})
