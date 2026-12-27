// Additional case inside the existing dedicated agent-native entry, not a runner.
import * as fs from 'node:fs/promises'
import {linuxTarget} from './runtime-env/platform.mjs'
import {join,resolve} from 'node:path'
import {build} from './runtime-env/build.mjs'
import {loadArtifact} from './runtime-env/artifact.mjs'
import {run,write,json,hash} from './runtime-env/core.mjs'
import {secureEvidence} from './runtime-env/evidence.mjs'
import {releaseBuildEvidence} from './runtime-env/release-evidence.mjs'
export const upgradeTestName='TestNativeUbuntuSystemdBinaryUpgradeRollback'
export const upgradeStages=Object.freeze(['intent','v1_a_running_then_stopped','same_binary_a2_adopted','fresh_a2_started','b_staged','b_switched_verified_access','a2_rollback_verified_access','v2_rotation_verified_access',
 'v2_recovery_stopped','v2_credential_revoked','v2_loss_injected','v2_loss_observed','v2_recovery_issued','v2_recovery_stored','v2_recovery_started','v2_credential_recovery_verified_access'])
export const previousBuildStages=Object.freeze(['produce','load','bind','write-intent'])
const previousBuildErrorClassCodes=new Map([['ENOENT','missing'],['EACCES','permission'],['EPERM','permission'],['EEXIST','exists'],['ENOSPC','storage'],['EIO','io'],['ERR_INVALID_ARG_TYPE','invalid'],['ERR_INVALID_STATE','invalid']])
export function previousBuildErrorClass(error){
 const code=error&&typeof error==='object'&&typeof error.code==='string'?error.code:''
 if(previousBuildErrorClassCodes.has(code))return previousBuildErrorClassCodes.get(code)
 if(error&&typeof error==='object'&&error.releaseEvidence)return 'build'
 return 'unknown'
}
const exact=(v,keys)=>v&&typeof v==='object'&&!Array.isArray(v)&&JSON.stringify(Object.keys(v).sort())===JSON.stringify([...keys].sort())
const id=v=>typeof v==='string'&&/^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(v)&&v!=='00000000-0000-0000-0000-000000000000'
const digest=v=>typeof v==='string'&&/^[a-f0-9]{64}$/.test(v)
export const nativeBindFailureReasons=Object.freeze(['source_commit','dirty_source','source_hash','same_build','same_binary','toolchain','invalid_artifact','unknown'])
const nativeBindFailureReasonsByError=new WeakMap()
function bindFailure(message,reason){
 const error=Error(message)
 nativeBindFailureReasonsByError.set(error,reason)
 return error
}
export function nativeBindingFailureReason(error){
 try{
  const reason=error&&typeof error==='object'?nativeBindFailureReasonsByError.get(error):undefined
  return nativeBindFailureReasons.includes(reason)?reason:'unknown'
 }catch{return 'unknown'}
}
export function bindNativeUpgrade(a,b,expected){
 // Both arguments come from the full loadArtifact gate, not a caller manifest.
 const sourceCommit=a.source.commit!==expected||b.source.commit!==expected
 const dirtySource=a.source.dirty||b.source.dirty
 const sourceHash=a.source.sourceHash!==b.source.sourceHash
 const sameBuild=a.buildId===b.buildId
 const sameBinary=a.manifest.files.starteredge===b.manifest.files.starteredge
 const toolchain=JSON.stringify(a.manifest.toolchain)!==JSON.stringify(b.manifest.toolchain)
 if(sourceCommit||dirtySource||sourceHash||sameBuild||sameBinary||toolchain){
  const reason=sourceCommit?'source_commit':dirtySource?'dirty_source':sourceHash?'source_hash':sameBuild?'same_build':sameBinary?'same_binary':'toolchain'
  throw bindFailure('native upgrade requires two complete same reviewed source toolchain distinct real builds',reason)
 }
 for(const x of [a,b])if(x.manifest.target!==linuxTarget||!id(x.buildId)||!digest(x.source.sourceHash)||!digest(x.manifest.files.starteredge))throw bindFailure('native upgrade artifact binding rejected','invalid_artifact')
 return {sourceHash:b.source.sourceHash,buildId:b.buildId,previousBuildId:a.buildId,previousBinarySHA256:a.manifest.files.starteredge,currentBinarySHA256:b.manifest.files.starteredge}
}
export function nativeUpgradeInvocation(env,a,b,report,binding){
 return {args:['test','-mod=readonly','-race','-json','-count=1','-run','^'+upgradeTestName+'$','-timeout=150s','./internal/starter/tunnel'],env:{...env,STARTER_NATIVE_SERVICE_ARTIFACT:b.releaseDirectory,STARTER_NATIVE_SERVICE_REPORT:report,STARTER_NATIVE_SERVICE_REVISION:b.source.commit,STARTER_NATIVE_SERVICE_SOURCE_HASH:b.source.sourceHash,STARTER_NATIVE_SERVICE_BUILD_ID:b.buildId,STARTER_NATIVE_UPGRADE_ARTIFACT_A:a.releaseDirectory,STARTER_NATIVE_UPGRADE_BUILD_A:a.buildId,STARTER_NATIVE_UPGRADE_SHA_A:binding.previousBinarySHA256,STARTER_NATIVE_UPGRADE_SHA_B:binding.currentBinarySHA256}}
}
// This private command/output seam is shared by the real producer path and
// fixed command failures. It never loads or fabricates an approved artifact.
export function nativeUpgradeExecution(raw){
 const invalid=()=>({caseCount:null,caseCountState:'invalid'})
 if(!Buffer.isBuffer(raw)&&typeof raw!=='string')return invalid()
 const pkg='github.com/XUJiahua/starter/server/internal/starter/tunnel'
 const actions=new Set(['start','run','pause','cont','pass','bench','fail','output','skip','build-output','build-fail'])
 let count=0,terminal=false,packageTerminal=false
 try{
  for(const line of raw.toString().split('\n').filter(s=>s.trim())){
   const e=JSON.parse(line)
   if(!e||typeof e!=='object'||Array.isArray(e)||!actions.has(e.Action)||Object.values(e).some(v=>v!==null&&typeof v==='object'))return invalid()
   // Go test events are flat. Match complete JSON string tokens, never the
   // escaped contents of Output, and reject duplicate keys/escaped spellings.
   const keys=new Set()
   for(const token of line.matchAll(/"(?:\\.|[^"\\])*"/g))if(line.slice(token.index+token[0].length).trimStart().startsWith(':')){
    const key=JSON.parse(token[0]);if(keys.has(key))return invalid();keys.add(key)
   }
   const build=e.Action==='build-output'||e.Action==='build-fail'
   if(build){if(e.Test!==undefined||!(typeof e.ImportPath==='string'&&e.ImportPath||typeof e.Package==='string'&&e.Package))return invalid();continue}
   if(e.Package!==pkg)return invalid()
   if(e.Test!==undefined){
    if(e.Test!==upgradeTestName)return invalid()
    if(e.Action==='run'){if(++count!==1||terminal||packageTerminal)return invalid()}
    else if(['pass','fail','skip'].includes(e.Action)){if(count!==1||terminal||packageTerminal)return invalid();terminal=true}
    else if(['pause','cont','bench'].includes(e.Action)&&count!==1)return invalid()
   }else if(e.Action==='run'||['pause','cont','bench'].includes(e.Action))return invalid()
   else if(['pass','fail','skip'].includes(e.Action)){if(packageTerminal)return invalid();packageTerminal=true}
  }
 }catch{return invalid()}
 return {caseCount:count,caseCountState:count===1?'ran':'not-run'}
}
export async function captureNativeUpgradeRun(invocation,result,output,execute=run){
 try{
  try{output.raw=await execute('go',invocation.args,{cwd:resolve('server'),env:invocation.env,privateFiles:true})}
  catch(error){output.raw=error.stdout||output.raw;throw error}
 }finally{Object.assign(result,nativeUpgradeExecution(output.raw))}
 if(result.caseCountState==='invalid')throw Error('invalid native upgrade test event stream')
}
export function applyNativeUpgradeExecution(parent,child){
 // Called only after the original native case and platform oracle passed.
 Object.assign(parent,{originalCaseCount:1,caseCount:null,caseCountState:'invalid'})
 if(!child||!['passed','failed'].includes(child.status))throw Error('invalid native upgrade execution evidence')
 parent.upgradeStatus=child.status;parent.upgradeCaseCountState=child.caseCountState
 if(child.caseCount===null&&child.caseCountState==='invalid'&&child.status==='failed')return
 if(!(child.caseCount===0&&child.caseCountState==='not-run'||child.caseCount===1&&child.caseCountState==='ran')||child.status==='passed'&&child.caseCount!==1)throw Error('invalid native upgrade execution evidence')
 parent.caseCount=1+child.caseCount;parent.caseCountState='recorded'
}
export async function publishNativeUpgradeResult(directory,result,raw){
 await fs.writeFile(join(directory,'raw-go.json'),raw,{mode:0o600});result.rawSHA256=hash(raw)
 for(const [key,name] of [['nativeReportSHA256','native.json'],['platformReportSHA256','native-platform.json']])if(await fs.lstat(join(directory,name)).then(()=>true,()=>false))result[key]=hash(await fs.readFile(join(directory,name)))
 await write(join(directory,'result.json'),result);await secureEvidence(directory)
}
export function requireNativeUpgradeEvidence(r,raw,binding){
 const keys=['format','status','managerId','allocationId','sourceHash','buildId','previousBuildId','previousBinarySHA256','currentBinarySHA256','agentId','slots','mainPids','nonceHashes','nativeUid','slotCounts','securityPreserved','credentialPreserved','catalogRevision','catalogDigest','stages','namespaceBefore','namespacePrepared','namespaceAfter','cleanup','maintenance','failureRecovery']
 const fail=()=>{throw Error('incomplete native upgrade identity lifecycle or cleanup proof')}
 if(!exact(r,keys)||r.format!=='starter-edge-native-upgrade/v1'||r.status!=='passed'||r.cleanup!=='success'||!id(r.agentId)||!Number.isSafeInteger(r.nativeUid)||r.nativeUid<1||r.nativeUid>0xffffffff)fail()
 for(const key of ['managerId','allocationId','sourceHash','buildId','previousBuildId','previousBinarySHA256','currentBinarySHA256'])if(r[key]!==binding[key])fail()
 if(!id(r.previousBuildId)||r.previousBuildId===r.buildId||r.previousBinarySHA256===r.currentBinarySHA256||![r.sourceHash,r.previousBinarySHA256,r.currentBinarySHA256,r.catalogDigest].every(digest)||!Number.isSafeInteger(r.catalogRevision)||r.catalogRevision<1)fail()
 if(!Array.isArray(r.slots)||r.slots.length!==3||r.slots.some(s=>!id(s))||new Set(r.slots).size!==3||!Array.isArray(r.mainPids)||r.mainPids.length!==4||r.mainPids.some(p=>!Number.isSafeInteger(p)||p<1||p>0x7fffffff)||new Set(r.mainPids).size!==4||!Array.isArray(r.nonceHashes)||r.nonceHashes.length!==4||!r.nonceHashes.every(digest)||new Set(r.nonceHashes).size!==4)fail()
 if(JSON.stringify(r.slotCounts)!==JSON.stringify([1,1,2,2])||r.securityPreserved!==true||r.credentialPreserved!==true||JSON.stringify(r.stages)!==JSON.stringify(upgradeStages))fail()
 requireNativeMaintenance(r.maintenance,r,fail)
 requireNativeFailureRecovery(r.failureRecovery,r,fail)
 const ns=['parent','instance','deployment','config','journalDirectory','journal']
 for(const k of ['namespaceBefore','namespacePrepared','namespaceAfter'])if(!exact(r[k],ns)||!ns.every(n=>r[k][n]===(k==='namespacePrepared'?'verified-owned':'absent')))fail()
 const pkg='github.com/XUJiahua/starter/server/internal/starter/tunnel'
 const events=raw.toString().split('\n').filter(Boolean).map(s=>JSON.parse(s)),results=events.filter(e=>e.Test===upgradeTestName&&['pass','fail','skip'].includes(e.Action)),packages=events.filter(e=>!e.Test&&['pass','fail','skip'].includes(e.Action))
 const execution=nativeUpgradeExecution(raw)
 if(execution.caseCount!==1||execution.caseCountState!=='ran'||results.length!==1||results[0].Action!=='pass'||results[0].Package!==pkg||packages.length!==1||packages[0].Action!=='pass'||packages[0].Package!==pkg||events.some(e=>e.Action==='fail'||e.Action==='skip'||e.Test&&e.Test!==upgradeTestName))fail()
 return true
}
// Finite actual observations; original counts/stages, raw Go and cleanup AND
// remain mandatory. A stopped candidate is never reported as a natural crash.
function requireNativeFailureRecovery(f,r,fail){
 const keys=['format','mode','badBundleStage','badBundleRejected','badBundleCurrentPid','badBundleCurrentNonceHash','badBundleCurrentUnchanged','stoppedBuildId','stoppedPid','stoppedNonceHash','candidateInactive','recoveredBuildId','recoveredPid','recoveredNonceHash','accessVerified','securityPreserved','credentialPreserved']
 if(!exact(f,keys)||f.format!=='starter-edge-native-failure-recovery/v1'||f.mode!=='controlled-stopped-candidate'||f.badBundleStage!=='stage_bundle'||f.badBundleRejected!==true||f.badBundleCurrentUnchanged!==true||f.badBundleCurrentPid!==r.mainPids[1]||f.badBundleCurrentNonceHash!==r.nonceHashes[1]||f.stoppedBuildId!==r.buildId||f.stoppedPid!==r.mainPids[2]||f.stoppedNonceHash!==r.nonceHashes[2]||f.candidateInactive!==true||f.recoveredBuildId!==r.previousBuildId||f.recoveredPid!==r.mainPids[3]||f.recoveredNonceHash!==r.nonceHashes[3]||f.accessVerified!==true||f.securityPreserved!==true||f.credentialPreserved!==true)fail()
}
// An additional AND after the unchanged seven-stage/four-process oracle. This
// describes real observations in the same case, not another synthetic case.
function requireNativeMaintenance(m,r,fail){
 const keys=['format','currentBuildId','currentSlot','retiredSlot','candidateSlot','discardOperation','stageOperation','normalProcessGuard','extraProcessRejection','observations']
 const stages=['rollback-baseline','previous-discarded','candidate-staged','candidate-cancelled']
 const rowKeys=['stage','version','journalVersion','currentSlot','previousSlot','mainPid','nonceHash','slotCount','agentVersion','approvalVersion','generation','accessVerified','securityPreserved','credentialPreserved','retiredAbsenceVerified','candidateAbsenceVerified']
 if(!exact(m,keys)||m.format!=='starter-edge-native-maintenance/v1'||m.currentBuildId!==r.previousBuildId||m.currentSlot!==r.slots[1]||m.retiredSlot!==r.slots[2]||!id(m.candidateSlot)||r.slots.includes(m.candidateSlot)||!id(m.discardOperation)||!id(m.stageOperation)||m.discardOperation===m.stageOperation||m.normalProcessGuard!=='passed'||m.extraProcessRejection!=='not-exercised'||!Array.isArray(m.observations)||m.observations.length!==4)fail()
 const first=m.observations[0]
 for(const key of ['agentVersion','approvalVersion','generation','journalVersion'])if(!Number.isSafeInteger(first?.[key])||first[key]<1)fail()
 for(const [index,o] of m.observations.entries()){
  if(!exact(o,rowKeys)||o.stage!==stages[index]||o.version!==[4,5,5,5][index]||!Number.isSafeInteger(o.journalVersion)||o.journalVersion!==first.journalVersion+[0,4,7,9][index]||o.currentSlot!==m.currentSlot||o.previousSlot!==(index===0?m.retiredSlot:'')||o.mainPid!==r.mainPids[3]||o.nonceHash!==r.nonceHashes[3]||o.slotCount!==[2,1,2,1][index]||o.agentVersion!==first.agentVersion||o.approvalVersion!==first.approvalVersion||o.generation!==first.generation||o.accessVerified!==true||o.securityPreserved!==true||o.credentialPreserved!==true||o.retiredAbsenceVerified!==(index>0)||o.candidateAbsenceVerified!==(index===3))fail()
 }
}
// The producer seam is only for a fixed-failure owned-file unit test. Production
// always uses the original full managed build, and still full-loads its output.
export async function runNativeUpgrade({manager,owner,artifact,expected,attempt,env,checkPlatform},produce=build,deps={}){
 const directory=join(attempt,'upgrade');await fs.mkdir(directory,{mode:0o700})
 const loadNativeArtifact=deps.loadArtifact??loadArtifact,bindNative= deps.bindNativeUpgrade??bindNativeUpgrade,writeIntent=deps.write??write,readFile=deps.readFile??fs.readFile
 const report=join(directory,'native.json'),result={format:'starter-native-upgrade-result/v1',status:'failed',sourceCommit:expected,managerId:owner.managerId,allocationId:env.STARTER_NATIVE_SERVICE_ALLOCATION,sourceHash:artifact.source.sourceHash,buildId:artifact.buildId,caseCount:0,caseCountState:'not-run',phase:'previous-build',cleanup:'not-created'}
 const output={raw:Buffer.alloc(0)};let primaryError,previousBuildStage='produce',bindingFailureReason
 try{
  // Original managed producer and scratch lock; a replay would keep BuildID and
  // cannot be used as the second build. No release export or envelope mutation.
  const artifacts=join(manager.root,'artifacts');await fs.mkdir(artifacts,{recursive:true,mode:0o700})
  const produced=await produce(manager.root,process.cwd(),artifacts,{clean:true})
  previousBuildStage='load'
  const a=await loadNativeArtifact(join(produced.releaseDirectory,'manifest.json'),{sourceCommit:expected})
  previousBuildStage='bind'
  let bound
  try{bound=bindNative(a,artifact,expected)}catch(error){bindingFailureReason=nativeBindingFailureReason(error);throw error}
  const binding={managerId:owner.managerId,allocationId:result.allocationId,...bound}
  const previousManifestSHA256=hash(await readFile(join(a.releaseDirectory,'manifest.json'))),currentManifestSHA256=hash(await readFile(join(artifact.releaseDirectory,'manifest.json')))
  Object.assign(result,binding,{previousArtifactSHA256:a.artifactSHA256,currentArtifactSHA256:artifact.artifactSHA256,previousManifestSHA256,currentManifestSHA256})
  previousBuildStage='write-intent'
  await writeIntent(join(directory,'intent.json'),{...result,phase:'native-case',cleanup:'unconfirmed'})
  previousBuildStage=''
  result.phase='native-case';result.cleanup='unconfirmed'
  const invocation=nativeUpgradeInvocation(env,a,artifact,report,binding)
  await captureNativeUpgradeRun(invocation,result,output)
  const raw=output.raw
  const native=await json(report);requireNativeUpgradeEvidence(native,raw,binding)
  checkPlatform(await json(join(directory,'native-platform.json')),native,{managerId:binding.managerId,allocationId:binding.allocationId,sourceHash:binding.sourceHash,buildId:binding.buildId})
  result.status='passed';result.cleanup='success'
  return result
 }catch(error){
  primaryError=error
  if(previousBuildStage){
   result.previousBuildStage=previousBuildStage
   result.errorClass=previousBuildErrorClass(error)
   if(previousBuildStage==='bind'&&bindingFailureReason!==undefined)result.bindFailureReason=bindingFailureReason
  }
  if(error.releaseEvidence)result.releaseEvidence=releaseBuildEvidence({...error.releaseEvidence,source:error.releaseSource??error.releaseEvidence.source})
  throw error
 }finally{
  try{
  await publishNativeUpgradeResult(directory,result,output.raw)
  }catch(error){if(!primaryError)throw error}
 }
}
