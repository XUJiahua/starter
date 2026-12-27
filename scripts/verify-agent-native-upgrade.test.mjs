import {platform,foreign} from './tests/release-fixture.mjs'
import {test} from 'node:test'
import assert from 'node:assert/strict'
import {bindNativeUpgrade,nativeBindingFailureReason,nativeUpgradeInvocation,requireNativeUpgradeEvidence,upgradeStages,upgradeTestName,previousBuildStages,previousBuildErrorClass} from './verify-agent-native-upgrade.mjs'
const ids=['11111111-1111-4111-8111-111111111111','22222222-2222-4222-8222-222222222222','33333333-3333-4333-8333-333333333333','44444444-4444-4444-8444-444444444444','55555555-5555-4555-8555-555555555555','66666666-6666-4666-8666-666666666666','77777777-7777-4777-8777-777777777777','88888888-8888-4888-8888-888888888888']
const artifact=(n)=>({source:{commit:'a'.repeat(40),sourceHash:'b'.repeat(64),dirty:false},buildId:ids[n],manifest:{target:platform.target,files:{starteredge:String(n).repeat(64)},toolchain:{go:'go1.27.2',node:'v24',pnpm:'10.34.8'}},releaseDirectory:'/private/release-'+n})
const a=artifact(0),b=artifact(1),binding={managerId:ids[2],allocationId:ids[3],...bindNativeUpgrade(a,b,a.source.commit)}
const absent=()=>Object.fromEntries(['parent','instance','deployment','config','journalDirectory','journal'].map(k=>[k,'absent']))
const maintenanceStages=['rollback-baseline','previous-discarded','candidate-staged','candidate-cancelled']
const maintenance=()=>({format:'starter-edge-native-maintenance/v1',currentBuildId:a.buildId,currentSlot:ids[6],retiredSlot:ids[7],candidateSlot:'99999999-9999-4999-8999-999999999999',discardOperation:'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',stageOperation:'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',normalProcessGuard:'passed',extraProcessRejection:'not-exercised',observations:maintenanceStages.map((stage,i)=>({stage,version:[4,5,5,5][i],journalVersion:[18,22,25,27][i],currentSlot:ids[6],previousSlot:i===0?ids[7]:'',mainPid:404,nonceHash:'d'.repeat(64),slotCount:[2,1,2,1][i],agentVersion:2,approvalVersion:3,generation:1,accessVerified:true,securityPreserved:true,credentialPreserved:true,retiredAbsenceVerified:i>0,candidateAbsenceVerified:i===3}))})
const failureRecovery=()=>({format:'starter-edge-native-failure-recovery/v1',mode:'controlled-stopped-candidate',badBundleStage:'stage_bundle',badBundleRejected:true,badBundleCurrentPid:202,badBundleCurrentNonceHash:'b'.repeat(64),badBundleCurrentUnchanged:true,stoppedBuildId:b.buildId,stoppedPid:303,stoppedNonceHash:'c'.repeat(64),candidateInactive:true,recoveredBuildId:a.buildId,recoveredPid:404,recoveredNonceHash:'d'.repeat(64),accessVerified:true,securityPreserved:true,credentialPreserved:true})
const report=()=>({format:'starter-edge-native-upgrade/v1',status:'passed',...binding,agentId:ids[4],slots:ids.slice(5,8),mainPids:[101,202,303,404],nonceHashes:['a','b','c','d'].map(c=>c.repeat(64)),nativeUid:77,slotCounts:[1,1,2,2],securityPreserved:true,credentialPreserved:true,catalogRevision:1,catalogDigest:'c'.repeat(64),stages:[...upgradeStages],namespaceBefore:absent(),namespacePrepared:Object.fromEntries(Object.keys(absent()).map(k=>[k,'verified-owned'])),namespaceAfter:absent(),cleanup:'success',maintenance:maintenance(),failureRecovery:failureRecovery()})
const pkg='github.com/XUJiahua/starter/server/internal/starter/tunnel'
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
 // Starter no longer installs a CA file, so a stale namespace entry for one is not an exact report.
 for(const key of ['namespaceBefore','namespacePrepared','namespaceAfter']){const r=report();r[key]={...r[key],ca:r[key].config};assert.throws(()=>requireNativeUpgradeEvidence(r,raw(),binding))}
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
 assert.equal(result.previousBuildStage,'produce');assert.equal(result.errorClass,'build')
 assert.equal(result.releaseEvidence.phase,'release-script');assert.equal(result.releaseEvidence.exitCode,17);assert.equal(result.releaseEvidence.cleanup,'removed');assert.equal(result.releaseEvidence.buildId,a.buildId)
 for(const value of ['private-marker','https://','token='])assert.equal(text.includes(value),false)
 assert.equal((await fs.readFile(join(attempt,'upgrade/raw-go.json'))).length,0)
})

test('previous-build failures report only finite stage and errorClass while preserving original rejection',async t=>{
 const fs=await import('node:fs/promises'),{tmpdir}=await import('node:os'),{join}=await import('node:path')
 const {runNativeUpgrade}=await import('./verify-agent-native-upgrade.mjs')
 assert.deepEqual([...previousBuildStages],['produce','load','bind','write-intent'])
 assert.equal(previousBuildErrorClass({code:'ENOENT'}),'missing')
 assert.equal(previousBuildErrorClass({code:'EACCES'}),'permission')
 assert.equal(previousBuildErrorClass({code:'EEXIST'}),'exists')
 assert.equal(previousBuildErrorClass({code:'ENOSPC'}),'storage')
 assert.equal(previousBuildErrorClass({code:'EIO'}),'io')
 assert.equal(previousBuildErrorClass({code:'ERR_INVALID_ARG_TYPE'}),'invalid')
 assert.equal(previousBuildErrorClass(Error('private URL https://secret.invalid/?token=private-marker')),'unknown')
 const cases=[
  {stage:'produce',code:'ENOSPC',expected:'storage',label:'private-produce-canary'},
  {stage:'load',code:'ENOENT',expected:'missing',label:'private-load-canary'},
  {stage:'bind',code:'ERR_INVALID_ARG_TYPE',expected:'invalid',label:'private-bind-canary'},
  {stage:'write-intent',code:'EIO',expected:'io',label:'private-write-intent-canary'},
  {stage:'produce',plain:true,expected:'unknown',label:'private-unknown-canary'},
 ]
 for(const item of cases){
  const directory=await fs.mkdtemp(join(tmpdir(),'starter-native-prev-unit-'));t.after(()=>fs.rm(directory,{recursive:true,force:true}))
  const root=join(directory,'manager'),attempt=join(directory,'attempt'),aDir=join(directory,'release-a'),bDir=join(directory,'release-b')
  await fs.mkdir(root,{mode:0o700});await fs.mkdir(attempt,{mode:0o700});await fs.mkdir(aDir,{mode:0o700});await fs.mkdir(bDir,{mode:0o700})
  await fs.writeFile(join(aDir,'manifest.json'),'{"stub":"a"}\n');await fs.writeFile(join(bDir,'manifest.json'),'{"stub":"b"}\n')
  const artifactA={...structuredClone(a),releaseDirectory:aDir},artifactB={...structuredClone(b),releaseDirectory:bDir}
  const primary=Error('private original error https://secret.invalid/?token='+item.label+' '+item.label)
  if(!item.plain)primary.code=item.code
  primary.stack='Error: '+item.label+'\n    at /private/path/'+item.label
  primary.path='/private/path/'+item.label;primary.url='https://secret.invalid/?token='+item.label;primary.dsn='postgres://starter:'+item.label+'@private/db'
  let calls=0
  const producer=async()=>{calls++;if(item.plain)throw primary;if(item.stage==='produce')throw primary;return {releaseDirectory:aDir}}
  const deps={
   loadArtifact:item.stage==='load'?async()=>{throw primary}:async()=>artifactA,
   bindNativeUpgrade:item.stage==='bind'?()=>{throw primary}:bindNativeUpgrade,
   ...(item.stage==='write-intent'?{write:async()=>{throw primary}}:{}),
  }
  await assert.rejects(runNativeUpgrade({manager:{root},owner:{managerId:binding.managerId},artifact:artifactB,expected:artifactB.source.commit,attempt,env:{STARTER_NATIVE_SERVICE_ALLOCATION:binding.allocationId},checkPlatform:()=>assert.fail('native case must not run after previous-build failure')},producer,deps),e=>e===primary)
  assert.equal(calls,1)
  const file=join(attempt,'upgrade/result.json'),text=await fs.readFile(file,'utf8'),result=JSON.parse(text)
  assert.equal(result.status,'failed');assert.equal(result.phase,'previous-build');assert.equal(result.cleanup,'not-created')
  assert.equal(result.caseCount,0);assert.equal(result.caseCountState,'not-run')
  assert.equal(result.previousBuildStage,item.stage);assert.equal(result.errorClass,item.expected)
  assert.equal((await fs.stat(file)).mode&0o777,0o600)
  assert.equal((await fs.readFile(join(attempt,'upgrade/raw-go.json'))).length,0)
  for(const value of [item.label,'https://','token=','postgres://','/private/'])assert.equal(text.includes(value),false,item.stage)
 }
})
test('native command preparation failures do not count an unobserved case; original stdout error and ordinary parent count are preserved',async t=>{
 const {captureNativeUpgradeRun,publishNativeUpgradeResult,applyNativeUpgradeExecution}=await import('./verify-agent-native-upgrade.mjs')
 const fs=await import('node:fs/promises'),{tmpdir}=await import('node:os'),{join}=await import('node:path'),{createHash}=await import('node:crypto')
 const directory=await fs.mkdtemp(join(tmpdir(),'starter-native-count-unit-'));t.after(()=>fs.rm(directory,{recursive:true}))
 const result={format:'starter-native-upgrade-result/v1',status:'failed',...binding,caseCount:0,caseCountState:'not-run',phase:'native-case',cleanup:'unconfirmed'}
 const primary=Error('private preparation /secret?token=not-public')
 primary.stdout=Buffer.from([{Action:'build-output',ImportPath:pkg,Output:'private compile details'},{Action:'build-fail',ImportPath:pkg},{Action:'fail',Package:pkg}].map(e=>JSON.stringify(e)).join('\n'))
 const output={raw:Buffer.alloc(0)},invocation=nativeUpgradeInvocation({},a,b,'/private/report',binding);let calls=0
 await assert.rejects(captureNativeUpgradeRun(invocation,result,output,async(command,args,options)=>{calls++;assert.equal(command,'go');assert.deepEqual(args,invocation.args);assert.equal(options.privateFiles,true);throw primary}),e=>e===primary)
 assert.equal(calls,1);assert.equal(output.raw,primary.stdout)
 assert.equal(result.caseCount,0);assert.equal(result.caseCountState,'not-run')
 await publishNativeUpgradeResult(directory,result,output.raw)
 const text=await fs.readFile(join(directory,'result.json'),'utf8'),ordinary=JSON.parse(text)
 assert.equal(ordinary.caseCount,0);assert.equal(ordinary.caseCountState,'not-run');assert.equal(ordinary.rawSHA256,createHash('sha256').update(primary.stdout).digest('hex'))
 assert.equal((await fs.stat(join(directory,'result.json'))).mode&0o777,0o600)
 for(const secret of ['private compile details','token=','/secret'])assert.equal(text.includes(secret),false)
 const parent={caseCount:1};applyNativeUpgradeExecution(parent,ordinary);assert.equal(parent.caseCount,1)
})

test('native execution counts only one exact target package run and marks ambiguous or malformed streams unknown',async()=>{
 const {nativeUpgradeExecution,applyNativeUpgradeExecution}=await import('./verify-agent-native-upgrade.mjs')
 assert.deepEqual(nativeUpgradeExecution(Buffer.alloc(0)),{caseCount:0,caseCountState:'not-run'})
 for(const action of ['pass','fail','skip'])assert.deepEqual(nativeUpgradeExecution(raw(action)),{caseCount:1,caseCountState:'ran'})
 for(const bytes of [Buffer.from('not JSON'),Buffer.from('null'),Buffer.from('[]'),Buffer.from('{"Action":"run","Action":"output","Package":"'+pkg+'","Test":"'+upgradeTestName+'"}'),Buffer.from(raw().toString().replaceAll(upgradeTestName,'wrong-test')),Buffer.from(raw().toString().replaceAll(pkg,'wrong/pkg')),Buffer.concat([raw(),Buffer.from('\n'),raw()]),Buffer.from([{Action:'pass',Package:pkg,Test:upgradeTestName},{Action:'pass',Package:pkg}].map(v=>JSON.stringify(v)).join('\n'))]){
  const execution=nativeUpgradeExecution(bytes);assert.deepEqual(execution,{caseCount:null,caseCountState:'invalid'})
  const parent={caseCount:1};applyNativeUpgradeExecution(parent,{status:'failed',...execution});assert.equal(parent.caseCount,null);assert.equal(parent.originalCaseCount,1);assert.equal(parent.caseCountState,'invalid')
 }
 // A terminal pass without a real run event is no longer a success receipt.
 const noRun=Buffer.from([{Action:'pass',Package:pkg,Test:upgradeTestName},{Action:'pass',Package:pkg}].map(v=>JSON.stringify(v)).join('\n'))
 assert.throws(()=>requireNativeUpgradeEvidence(report(),noRun,binding))
})

test('native command actual run failure and success count one; corrupt or foreign output preserves first failure and unknown total',async t=>{
 const {captureNativeUpgradeRun,publishNativeUpgradeResult,applyNativeUpgradeExecution}=await import('./verify-agent-native-upgrade.mjs')
 const fs=await import('node:fs/promises'),{tmpdir}=await import('node:os'),{join}=await import('node:path')
 const directory=await fs.mkdtemp(join(tmpdir(),'starter-native-entered-unit-'));t.after(()=>fs.rm(directory,{recursive:true}))
 const cases=[{bytes:Buffer.alloc(0),count:0,state:'not-run'},{bytes:raw('fail'),count:1,state:'ran'},{bytes:raw(),count:1,state:'ran',success:true},{bytes:Buffer.from(raw('fail').toString().replaceAll(pkg,'foreign/pkg')),count:null,state:'invalid'},{bytes:Buffer.from(raw('fail').toString().replaceAll(upgradeTestName,'foreign-test')),count:null,state:'invalid'},{bytes:Buffer.concat([raw('fail'),Buffer.from('\n'),raw('fail')]),count:null,state:'invalid'},{bytes:Buffer.from('private broken JSON /secret?token=hidden'),count:null,state:'invalid'}]
 for(const [index,item] of cases.entries()){
  const result={format:'starter-native-upgrade-result/v1',status:'failed',...binding,caseCount:0,caseCountState:'not-run',phase:'native-case',cleanup:'unconfirmed'},output={raw:Buffer.alloc(0)},primary=Error('private original failure')
  primary.stdout=item.bytes;let calls=0
  const execute=async()=>{calls++;if(item.success)return item.bytes;throw primary}
  const command=captureNativeUpgradeRun(nativeUpgradeInvocation({},a,b,'/private/report',binding),result,output,execute)
  if(item.success){await command;assert.equal(requireNativeUpgradeEvidence(report(),output.raw,binding),true);result.status='passed'}else await assert.rejects(command,e=>e===primary)
  assert.equal(calls,1);assert.equal(output.raw,item.bytes);assert.equal(result.caseCount,item.count);assert.equal(result.caseCountState,item.state)
  const path=join(directory,String(index));await fs.mkdir(path,{mode:0o700});await publishNativeUpgradeResult(path,result,output.raw)
  const text=await fs.readFile(join(path,'result.json'),'utf8'),ordinary=JSON.parse(text),parent={caseCount:1}
  assert.equal(ordinary.caseCount,item.count);assert.equal(ordinary.caseCountState,item.state);assert.equal(text.includes('private'),false)
  applyNativeUpgradeExecution(parent,ordinary);assert.equal(parent.originalCaseCount,1);assert.equal(parent.caseCount,item.count===null?null:1+item.count)
 }
 for(const child of [{status:'passed',caseCount:0,caseCountState:'not-run'},{status:'failed',caseCount:1},{status:'failed',caseCount:null,caseCountState:'ran'}]){const parent={caseCount:1};assert.throws(()=>applyNativeUpgradeExecution(parent,child));assert.equal(parent.caseCount,null);assert.equal(parent.originalCaseCount,1)}
})

test('maintenance proof strictly extends original native oracle and never counts simulated observations as execution',()=>{
 assert.equal(requireNativeUpgradeEvidence(report(),raw(),binding),true)
 const mutations=[r=>{delete r.maintenance},r=>{r.maintenance.observations=[]},r=>{r.maintenance.currentBuildId=r.buildId},r=>{r.maintenance.currentSlot=r.slots[2]},r=>{r.maintenance.candidateSlot=r.slots[2]},r=>{r.maintenance.stageOperation=r.maintenance.discardOperation},r=>{r.maintenance.normalProcessGuard='not-run'},r=>{r.maintenance.extraProcessRejection='passed'},r=>{r.maintenance.secret='private'},r=>{r.maintenance.observations[0].retiredAbsenceVerified=true}]
 for(let index=0;index<4;index++)for(const mutate of [o=>{o.currentSlot=ids[7]},o=>{o.mainPid++},o=>{o.nonceHash='e'.repeat(64)},o=>{o.generation++},o=>{o.agentVersion++},o=>{o.approvalVersion++},o=>{o.accessVerified=false},o=>{o.securityPreserved=false},o=>{o.credentialPreserved=false},o=>{o.extra='private'},o=>{o.version++},o=>{o.slotCount=3},o=>{o.previousSlot=ids[5]},o=>{o.journalVersion=0}]){
  const r=report();mutate(r.maintenance.observations[index]);assert.throws(()=>requireNativeUpgradeEvidence(r,raw(),binding))
 }
 for(const mutate of mutations){const r=report();mutate(r);assert.throws(()=>requireNativeUpgradeEvidence(r,raw(),binding))}
 for(const index of [1,2,3]){const r=report();r.maintenance.observations[index].retiredAbsenceVerified=false;assert.throws(()=>requireNativeUpgradeEvidence(r,raw(),binding))}
 const r=report();r.maintenance.observations[3].candidateAbsenceVerified=false;assert.throws(()=>requireNativeUpgradeEvidence(r,raw(),binding))
 assert.throws(()=>requireNativeUpgradeEvidence(report(),Buffer.alloc(0),binding))
})

test('native failure recovery is required in addition to original seven stages and maintenance',()=>{
 const missing=report();delete missing.failureRecovery
 assert.throws(()=>requireNativeUpgradeEvidence(missing,raw(),binding))
})

test('native failure recovery refuses partial, simulated or cross-build observations without weakening old oracle',()=>{
 assert.equal(requireNativeUpgradeEvidence(report(),raw(),binding),true)
 for(const key of Object.keys(failureRecovery())){
  for(const value of [undefined,null,false,'unknown']){
   const r=report();if(value===undefined)delete r.failureRecovery[key];else r.failureRecovery[key]=value
   assert.throws(()=>requireNativeUpgradeEvidence(r,raw(),binding))
  }
 }
 for(const mutate of [f=>{f.badBundleCurrentPid=101},f=>{f.badBundleCurrentNonceHash='a'.repeat(64)},f=>{f.stoppedBuildId=a.buildId},f=>{f.stoppedPid=202},f=>{f.recoveredBuildId=b.buildId},f=>{f.recoveredPid=303},f=>{f.mode='natural-crash'},f=>{f.extra='https://secret'}]){const r=report();mutate(r.failureRecovery);assert.throws(()=>requireNativeUpgradeEvidence(r,raw(),binding))}
})

test('native bind failures preserve fixed rejection semantics while projecting only closed finite reasons and unknown safely',async t=>{
 const fs=await import('node:fs/promises'),{tmpdir}=await import('node:os'),{join}=await import('node:path')
 const {runNativeUpgrade,nativeBindingFailureReason,nativeBindFailureReasons}=await import('./verify-agent-native-upgrade.mjs')
 assert.deepEqual([...nativeBindFailureReasons],['source_commit','dirty_source','source_hash','same_build','same_binary','toolchain','invalid_artifact','unknown'])
 const cases=[
  {reason:'source_commit',mutate:x=>{x.source.commit='f'.repeat(40)},message:'native upgrade requires two complete same reviewed source toolchain distinct real builds'},
  {reason:'dirty_source',mutate:x=>{x.source.dirty=true},message:'native upgrade requires two complete same reviewed source toolchain distinct real builds'},
  {reason:'source_hash',mutate:x=>{x.source.sourceHash='e'.repeat(64)},message:'native upgrade requires two complete same reviewed source toolchain distinct real builds'},
  {reason:'same_build',mutate:x=>{x.buildId=b.buildId},message:'native upgrade requires two complete same reviewed source toolchain distinct real builds'},
  {reason:'same_binary',mutate:x=>{x.manifest.files.starteredge=b.manifest.files.starteredge},message:'native upgrade requires two complete same reviewed source toolchain distinct real builds'},
  {reason:'toolchain',mutate:x=>{x.manifest.toolchain.go='go-private-canary'},message:'native upgrade requires two complete same reviewed source toolchain distinct real builds'},
  {reason:'invalid_artifact',mutate:x=>{x.buildId='private?token=canary'},message:'native upgrade artifact binding rejected'},
  {reason:'invalid_artifact',mutate:x=>{x.manifest.files.starteredge='https://secret.invalid/canary'},message:'native upgrade artifact binding rejected'},
 ]
 for(const item of cases){
  const copy=structuredClone(a);item.mutate(copy)
  assert.throws(()=>bindNativeUpgrade(copy,b,b.source.commit),error=>{assert.equal(error.message,item.message);assert.equal(nativeBindingFailureReason(error),item.reason);return true})
  const directory=await fs.mkdtemp(join(tmpdir(),'starter-native-bind-reason-'));t.after(()=>fs.rm(directory,{recursive:true}))
  const root=join(directory,'manager'),attempt=join(directory,'attempt'),aDir=join(directory,'release-a'),bDir=join(directory,'release-b')
  await fs.mkdir(root,{mode:0o700});await fs.mkdir(attempt,{mode:0o700});await fs.mkdir(aDir,{mode:0o700});await fs.mkdir(bDir,{mode:0o700})
  const artifactA={...copy,releaseDirectory:aDir},artifactB={...structuredClone(b),releaseDirectory:bDir}
  let calls=0
  const producer=async()=>{calls++;return {releaseDirectory:aDir}}
  await assert.rejects(runNativeUpgrade({manager:{root},owner:{managerId:binding.managerId},artifact:artifactB,expected:artifactB.source.commit,attempt,env:{STARTER_NATIVE_SERVICE_ALLOCATION:binding.allocationId},checkPlatform:()=>assert.fail('native case must not run after bind failure')},producer,{loadArtifact:async()=>artifactA}),error=>error.message===item.message&&nativeBindingFailureReason(error)===item.reason)
  assert.equal(calls,1)
  const text=await fs.readFile(join(attempt,'upgrade/result.json'),'utf8'),result=JSON.parse(text)
  assert.equal(result.phase,'previous-build');assert.equal(result.previousBuildStage,'bind');assert.equal(result.caseCount,0);assert.equal(result.caseCountState,'not-run');assert.equal(result.errorClass,'unknown');assert.equal(result.bindFailureReason,item.reason);assert.equal(result.cleanup,'not-created')
  assert.equal(text.includes('private'),false);assert.equal(text.includes('canary'),false);assert.equal(text.includes('https://'),false);assert.equal(text.includes('go-private'),false)
 }
 // Unknown binding failures project unknown without changing errorClass or leaking the original error.
 const directory=await fs.mkdtemp(join(tmpdir(),'starter-native-bind-unknown-'));t.after(()=>fs.rm(directory,{recursive:true}))
 const root=join(directory,'manager'),attempt=join(directory,'attempt'),aDir=join(directory,'release-a')
 await fs.mkdir(root,{mode:0o700});await fs.mkdir(attempt,{mode:0o700});await fs.mkdir(aDir,{mode:0o700})
 const primary=Error('private unknown binding canary');primary.code='EIO';primary.url='https://secret.invalid/canary';primary.path='/private/canary';primary.dsn='postgres://secret-canary@private/db'
 let calls=0
 await assert.rejects(runNativeUpgrade({manager:{root},owner:{managerId:binding.managerId},artifact:b,expected:b.source.commit,attempt,env:{STARTER_NATIVE_SERVICE_ALLOCATION:binding.allocationId},checkPlatform:()=>assert.fail('native case must not run')},async()=>{calls++;return {releaseDirectory:aDir}},{loadArtifact:async()=>a,bindNativeUpgrade:()=>{throw primary}}),e=>e===primary)
 assert.equal(calls,1)
 const text=await fs.readFile(join(attempt,'upgrade/result.json'),'utf8'),result=JSON.parse(text)
 assert.equal(result.previousBuildStage,'bind');assert.equal(result.errorClass,'io');assert.equal(result.bindFailureReason,'unknown')
 for(const secret of ['unknown binding canary','secret.invalid','/private/','postgres://'])assert.equal(text.includes(secret),false)
 // Manifest hash read IO stays in existing errorClass and is not mislabeled as a binding failure.
 const ioDir=await fs.mkdtemp(join(tmpdir(),'starter-native-bind-io-'));t.after(()=>fs.rm(ioDir,{recursive:true}))
 const ioRoot=join(ioDir,'manager'),ioAttempt=join(ioDir,'attempt'),ioADir=join(ioDir,'release-a'),ioBDir=join(ioDir,'release-b')
 await fs.mkdir(ioRoot,{mode:0o700});await fs.mkdir(ioAttempt,{mode:0o700});await fs.mkdir(ioADir,{mode:0o700});await fs.mkdir(ioBDir,{mode:0o700})
 await fs.writeFile(join(ioADir,'manifest.json'),'{"a":1}\n');await fs.writeFile(join(ioBDir,'manifest.json'),'{"b":1}\n')
 const ioA={...structuredClone(a),releaseDirectory:ioADir},ioB={...structuredClone(b),releaseDirectory:ioBDir}
 await fs.rm(join(ioBDir,'manifest.json'))
 await assert.rejects(runNativeUpgrade({manager:{root:ioRoot},owner:{managerId:binding.managerId},artifact:ioB,expected:ioB.source.commit,attempt:ioAttempt,env:{STARTER_NATIVE_SERVICE_ALLOCATION:binding.allocationId},checkPlatform:()=>assert.fail('native case must not run')},async()=>({releaseDirectory:ioADir}),{loadArtifact:async()=>ioA}),error=>error.code==='ENOENT')
 const ioText=await fs.readFile(join(ioAttempt,'upgrade/result.json'),'utf8'),ioResult=JSON.parse(ioText)
 assert.equal(ioResult.previousBuildStage,'bind');assert.equal(ioResult.errorClass,'missing');assert.equal(Object.hasOwn(ioResult,'bindFailureReason'),false)
 for(const secret of ['manifest.json','/private','postgres://'])assert.equal(ioText.includes(secret),false)
 // Passed upgrade report stays compatible with the unchanged strict receipt oracle.
 assert.equal(requireNativeUpgradeEvidence(report(),raw(),binding),true)
})

test('native producer setup pins identical exact toolchain metadata and rejects actual node difference without widening',async()=>{
 const fs=await import('node:fs/promises')
 const workflow=await fs.readFile(new URL('../.github/workflows/ci.yaml',import.meta.url),'utf8')
 const block=name=>{
  const lines=workflow.split('\n'),start=lines.findIndex(line=>line===`  ${name}:`)
  assert.ok(start>=0,'missing job '+name)
  let end=lines.findIndex((line,i)=>i>start&&/^  [a-z][a-z0-9-]*:$/.test(line))
  if(end<0)end=lines.length
  return lines.slice(start,end).join('\n')
 }
 const setup=name=>{
  const b=block(name),match=b.match(/uses:\s*actions\/setup-node@v4[\s\S]*?node-version:\s*['"]([^'"]+)['"]/)
  assert.ok(match,'missing setup-node pin in '+name)
  return {node:match[1],goFile:/go-version-file:\s*server\/go\.mod/.test(b),pnpmPackage:/package_json_file:\s*web\/package\.json/.test(b)}
 }
 const release=setup('release'),native=setup('agent-native')
 assert.match(release.node,/^\d+\.\d+\.\d+$/,'release node version must be exact pinned')
 assert.equal(native.node,release.node,'native and release producers must use identical exact Node version')
 assert.equal(release.goFile,true);assert.equal(native.goFile,true)
 assert.equal(release.pnpmPackage,true);assert.equal(native.pnpmPackage,true)
 const releaseArtifact={...structuredClone(a),manifest:{...structuredClone(a.manifest),toolchain:{go:platform.toolchain.go,node:'v24.24.0',pnpm:'10.34.8'}}}
 const nativeArtifact={...structuredClone(b),manifest:{...structuredClone(b.manifest),toolchain:{go:platform.toolchain.go,node:'v24.22.3',pnpm:'10.34.8'}}}
 assert.throws(()=>bindNativeUpgrade(nativeArtifact,releaseArtifact,releaseArtifact.source.commit),error=>{assert.equal(error.message,'native upgrade requires two complete same reviewed source toolchain distinct real builds');assert.equal(nativeBindingFailureReason(error),'toolchain');return true})
 const sameToolchain={...structuredClone(nativeArtifact),manifest:{...structuredClone(nativeArtifact.manifest),toolchain:{go:platform.toolchain.go,node:'v24.24.0',pnpm:'10.34.8'}}}
 const bound=bindNativeUpgrade(sameToolchain,releaseArtifact,releaseArtifact.source.commit)
 assert.equal(bound.sourceHash,releaseArtifact.source.sourceHash);assert.equal(bound.buildId,releaseArtifact.buildId);assert.equal(bound.previousBuildId,sameToolchain.buildId)
})

test('both native upgrade slots must match the local target',()=>{
 for(const target of ['linux/'+foreign,undefined,'darwin/arm64']){
  const change=x=>({...x,manifest:{...x.manifest,target}})
  for(const [left,right] of [[change(a),b],[a,change(b)],[change(a),change(b)]]){
   assert.throws(()=>bindNativeUpgrade(left,right,a.source.commit),e=>nativeBindingFailureReason(e)==='invalid_artifact')
  }
 }
})
