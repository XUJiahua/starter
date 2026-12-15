import {test} from 'node:test'
import assert from 'node:assert/strict'
import {bindNativeUpgrade,nativeUpgradeInvocation,requireNativeUpgradeEvidence,upgradeStages,upgradeTestName} from './verify-agent-native-upgrade.mjs'
const ids=['11111111-1111-4111-8111-111111111111','22222222-2222-4222-8222-222222222222','33333333-3333-4333-8333-333333333333','44444444-4444-4444-8444-444444444444','55555555-5555-4555-8555-555555555555','66666666-6666-4666-8666-666666666666','77777777-7777-4777-8777-777777777777','88888888-8888-4888-8888-888888888888']
const artifact=(n)=>({source:{commit:'a'.repeat(40),sourceHash:'b'.repeat(64),dirty:false},buildId:ids[n],manifest:{files:{starteredge:String(n).repeat(64)},toolchain:{go:'go1.27.2',node:'v24',pnpm:'10.34.8'}},releaseDirectory:'/private/release-'+n})
const a=artifact(0),b=artifact(1),binding={managerId:ids[2],allocationId:ids[3],...bindNativeUpgrade(a,b,a.source.commit)}
const absent=()=>Object.fromEntries(['parent','instance','deployment','config','ca','journalDirectory','journal'].map(k=>[k,'absent']))
const report=()=>({format:'starter-edge-native-upgrade/v1',status:'passed',...binding,agentId:ids[4],slots:ids.slice(5,8),mainPids:[101,202,303,404],nonceHashes:['a','b','c','d'].map(c=>c.repeat(64)),nativeUid:77,slotCounts:[1,1,2,2],securityPreserved:true,credentialPreserved:true,catalogRevision:1,catalogDigest:'c'.repeat(64),stages:[...upgradeStages],namespaceBefore:absent(),namespacePrepared:Object.fromEntries(Object.keys(absent()).map(k=>[k,'verified-owned'])),namespaceAfter:absent(),cleanup:'success'})
const pkg='github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel'
const raw=(action='pass')=>Buffer.from([{Action:'run',Package:pkg,Test:upgradeTestName},{Action:action,Package:pkg,Test:upgradeTestName},{Action:action==='pass'?'pass':'fail',Package:pkg}].map(v=>JSON.stringify(v)).join('\n'))
test('native upgrade binding keeps full checked source/toolchain and two actual build identities distinct',()=>{
 assert.equal(binding.sourceHash,a.source.sourceHash)
 for(const mutate of [a=>{a.buildId=b.buildId},a=>{a.source.sourceHash='e'.repeat(64)},a=>{a.source.commit='e'.repeat(40)},a=>{a.source.dirty=true},a=>{a.manifest.files.starteredge=b.manifest.files.starteredge},a=>{a.manifest.toolchain.go='other'},a=>{a.buildId='private?secret'},a=>{a.manifest.files.starteredge='https://secret'}]){const copy=structuredClone(a);mutate(copy);assert.throws(()=>bindNativeUpgrade(copy,b,b.source.commit))}
})
test('native upgrade invocation selects exactly one new case and original deadline with distinct checked inputs',()=>{
 const invocation=nativeUpgradeInvocation({STARTER_NATIVE_SERVICE_JOB:'starter-edge-native/v1'},a,b,'/private/report',binding)
 assert.deepEqual(invocation.args,['test','-mod=readonly','-race','-json','-count=1','-run','^'+upgradeTestName+'$','-timeout=150s','./internal/starter/tunnel'])
 assert.equal(invocation.env.STARTER_NATIVE_SERVICE_ARTIFACT,b.releaseDirectory)
 assert.equal(invocation.env.STARTER_NATIVE_UPGRADE_ARTIFACT_A,a.releaseDirectory)
 assert.equal(invocation.env.STARTER_NATIVE_SERVICE_BUILD_ID,b.buildId)
 assert.equal(invocation.env.STARTER_NATIVE_UPGRADE_BUILD_A,a.buildId)
 assert.equal(invocation.env.STARTER_NATIVE_UPGRADE_SHA_A,a.manifest.files.starteredge)
 assert.equal(invocation.env.STARTER_NATIVE_UPGRADE_SHA_B,b.manifest.files.starteredge)
})
test('native upgrade strict receipt rejects missing stages, invented success, foreign bindings and any incomplete cleanup',()=>{
 assert.equal(requireNativeUpgradeEvidence(report(),raw(),binding),true)
 for(const mutate of [r=>{r.status='failed'},r=>{r.cleanup='unconfirmed'},r=>{r.previousBuildId=r.buildId},r=>{r.previousBinarySHA256=r.currentBinarySHA256},r=>{r.sourceHash='e'.repeat(64)},r=>{r.managerId=ids[5]},r=>{r.allocationId=ids[5]},r=>{r.stages.pop()},r=>{r.mainPids[3]=r.mainPids[0]},r=>{r.nonceHashes[3]=r.nonceHashes[0]},r=>{r.slotCounts=[1,2,3,2]},r=>{r.securityPreserved=false},r=>{r.credentialPreserved=false},r=>{r.nativeUid=0},r=>{r.catalogRevision=0},r=>{r.catalogDigest='private?token'},r=>{r.slots[2]=r.slots[1]},r=>{r.extra='private arbitrary error'},r=>{r.namespaceAfter.secret='raw'},r=>{delete r.currentBinarySHA256}]){const r=report();mutate(r);assert.throws(()=>requireNativeUpgradeEvidence(r,raw(),binding))}
 for(const key of ['namespaceBefore','namespacePrepared','namespaceAfter'])for(const field of Object.keys(absent()))for(const state of ['present','unknown',null]){const r=report();r[key][field]=state;assert.throws(()=>requireNativeUpgradeEvidence(r,raw(),binding))}
 for(const action of ['fail','skip'])assert.throws(()=>requireNativeUpgradeEvidence(report(),raw(action),binding))
 assert.throws(()=>requireNativeUpgradeEvidence(report(),Buffer.alloc(0),binding))
 assert.throws(()=>requireNativeUpgradeEvidence(report(),Buffer.concat([raw(),Buffer.from('\n'),raw()]),binding))
 // An old-case-only pass or foreign package cannot prove the new privileged case.
 for(const text of [raw().toString().replaceAll(upgradeTestName,'TestNativeUbuntuSystemdAgentLifecycle'),raw().toString().replaceAll(pkg,'foreign/package')])assert.throws(()=>requireNativeUpgradeEvidence(report(),Buffer.from(text),binding))
})

test('native managed producer failure writes a nonempty zero-case finite report and preserves original cause without retry',async t=>{
 const fs=await import('node:fs/promises'),{tmpdir}=await import('node:os'),{join}=await import('node:path')
 const {runNativeUpgrade}=await import('./verify-agent-native-upgrade.mjs')
 const directory=await fs.mkdtemp(join(tmpdir(),'starter-native-upgrade-unit-'));await fs.chmod(directory,0o700);t.after(()=>fs.rm(directory,{recursive:true}))
 const root=join(directory,'manager'),attempt=join(directory,'attempt');await fs.mkdir(root,{mode:0o700});await fs.mkdir(attempt,{mode:0o700})
 const primary=Error('private original error https://secret.invalid/?token=private-marker');primary.releaseEvidence={phase:'release-script',exitCode:17,cleanup:'removed',source:{commit:b.source.commit,sourceHash:b.source.sourceHash},buildId:a.buildId,secret:'private-marker'}
 let calls=0
 const producer=async(r,source,output,options)=>{calls++;assert.equal(r,root);assert.equal(output,join(root,'artifacts'));assert.equal(source,process.cwd());assert.deepEqual(options,{clean:true});throw primary}
 await assert.rejects(runNativeUpgrade({manager:{root},owner:{managerId:binding.managerId},artifact:b,expected:b.source.commit,attempt,env:{STARTER_NATIVE_SERVICE_ALLOCATION:binding.allocationId},checkPlatform:()=>assert.fail('no native case may run after producer failure')},producer),e=>e===primary)
 assert.equal(calls,1)
 const file=join(attempt,'upgrade/result.json'),text=await fs.readFile(file,'utf8'),result=JSON.parse(text)
 assert.ok(text.length>0);assert.equal((await fs.stat(file)).mode&0o777,0o600)
 assert.equal(result.status,'failed');assert.equal(result.caseCount,0);assert.equal(result.phase,'previous-build');assert.equal(result.cleanup,'not-created');assert.equal(result.buildId,b.buildId);assert.equal(result.sourceHash,b.source.sourceHash)
 assert.equal(result.releaseEvidence.phase,'release-script');assert.equal(result.releaseEvidence.exitCode,17);assert.equal(result.releaseEvidence.cleanup,'removed');assert.equal(result.releaseEvidence.buildId,a.buildId)
 for(const value of ['private-marker','https://','token='])assert.equal(text.includes(value),false)
 assert.equal((await fs.readFile(join(attempt,'upgrade/raw-go.json'))).length,0)
})
