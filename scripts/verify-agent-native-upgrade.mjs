// Additional case inside the existing dedicated agent-native entry, not a runner.
import * as fs from 'node:fs/promises'
import {join,resolve} from 'node:path'
import {build} from './runtime-env/build.mjs'
import {loadArtifact} from './runtime-env/artifact.mjs'
import {run,write,json,hash} from './runtime-env/core.mjs'
import {secureEvidence} from './runtime-env/evidence.mjs'
import {releaseBuildEvidence} from './runtime-env/release-evidence.mjs'
export const upgradeTestName='TestNativeUbuntuSystemdBinaryUpgradeRollback'
export const upgradeStages=Object.freeze(['intent','v1_a_running_then_stopped','same_binary_a2_adopted','fresh_a2_started','b_staged','b_switched_verified_access','a2_rollback_verified_access'])
const exact=(v,keys)=>v&&typeof v==='object'&&!Array.isArray(v)&&JSON.stringify(Object.keys(v).sort())===JSON.stringify([...keys].sort())
const id=v=>typeof v==='string'&&/^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(v)&&v!=='00000000-0000-0000-0000-000000000000'
const digest=v=>typeof v==='string'&&/^[a-f0-9]{64}$/.test(v)
export function bindNativeUpgrade(a,b,expected){
 // Both arguments come from the full loadArtifact gate, not a caller manifest.
 if(a.source.commit!==expected||b.source.commit!==expected||a.source.dirty||b.source.dirty||a.source.sourceHash!==b.source.sourceHash||a.buildId===b.buildId||a.manifest.files.starteredge===b.manifest.files.starteredge||JSON.stringify(a.manifest.toolchain)!==JSON.stringify(b.manifest.toolchain))throw Error('native upgrade requires two complete same reviewed source toolchain distinct real builds')
 for(const x of [a,b])if(!id(x.buildId)||!digest(x.source.sourceHash)||!digest(x.manifest.files.starteredge))throw Error('native upgrade artifact binding rejected')
 return {sourceHash:b.source.sourceHash,buildId:b.buildId,previousBuildId:a.buildId,previousBinarySHA256:a.manifest.files.starteredge,currentBinarySHA256:b.manifest.files.starteredge}
}
export function nativeUpgradeInvocation(env,a,b,report,binding){
 return {args:['test','-mod=readonly','-race','-json','-count=1','-run','^'+upgradeTestName+'$','-timeout=150s','./internal/starter/tunnel'],env:{...env,STARTER_NATIVE_SERVICE_ARTIFACT:b.releaseDirectory,STARTER_NATIVE_SERVICE_REPORT:report,STARTER_NATIVE_SERVICE_REVISION:b.source.commit,STARTER_NATIVE_SERVICE_SOURCE_HASH:b.source.sourceHash,STARTER_NATIVE_SERVICE_BUILD_ID:b.buildId,STARTER_NATIVE_UPGRADE_ARTIFACT_A:a.releaseDirectory,STARTER_NATIVE_UPGRADE_BUILD_A:a.buildId,STARTER_NATIVE_UPGRADE_SHA_A:binding.previousBinarySHA256,STARTER_NATIVE_UPGRADE_SHA_B:binding.currentBinarySHA256}}
}
export function requireNativeUpgradeEvidence(r,raw,binding){
 const keys=['format','status','managerId','allocationId','sourceHash','buildId','previousBuildId','previousBinarySHA256','currentBinarySHA256','agentId','slots','mainPids','nonceHashes','nativeUid','slotCounts','securityPreserved','credentialPreserved','catalogRevision','catalogDigest','stages','namespaceBefore','namespacePrepared','namespaceAfter','cleanup']
 const fail=()=>{throw Error('incomplete native upgrade identity lifecycle or cleanup proof')}
 if(!exact(r,keys)||r.format!=='starter-edge-native-upgrade/v1'||r.status!=='passed'||r.cleanup!=='success'||!id(r.agentId)||!Number.isSafeInteger(r.nativeUid)||r.nativeUid<1||r.nativeUid>0xffffffff)fail()
 for(const key of ['managerId','allocationId','sourceHash','buildId','previousBuildId','previousBinarySHA256','currentBinarySHA256'])if(r[key]!==binding[key])fail()
 if(!id(r.previousBuildId)||r.previousBuildId===r.buildId||r.previousBinarySHA256===r.currentBinarySHA256||![r.sourceHash,r.previousBinarySHA256,r.currentBinarySHA256,r.catalogDigest].every(digest)||!Number.isSafeInteger(r.catalogRevision)||r.catalogRevision<1)fail()
 if(!Array.isArray(r.slots)||r.slots.length!==3||r.slots.some(s=>!id(s))||new Set(r.slots).size!==3||!Array.isArray(r.mainPids)||r.mainPids.length!==4||r.mainPids.some(p=>!Number.isSafeInteger(p)||p<1||p>0x7fffffff)||new Set(r.mainPids).size!==4||!Array.isArray(r.nonceHashes)||r.nonceHashes.length!==4||!r.nonceHashes.every(digest)||new Set(r.nonceHashes).size!==4)fail()
 if(JSON.stringify(r.slotCounts)!==JSON.stringify([1,1,2,2])||r.securityPreserved!==true||r.credentialPreserved!==true||JSON.stringify(r.stages)!==JSON.stringify(upgradeStages))fail()
 const ns=['parent','instance','deployment','config','ca','journalDirectory','journal']
 for(const k of ['namespaceBefore','namespacePrepared','namespaceAfter'])if(!exact(r[k],ns)||!ns.every(n=>r[k][n]===(k==='namespacePrepared'?'verified-owned':'absent')))fail()
 const pkg='github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel'
 const events=raw.toString().split('\n').filter(Boolean).map(s=>JSON.parse(s)),results=events.filter(e=>e.Test===upgradeTestName&&['pass','fail','skip'].includes(e.Action)),packages=events.filter(e=>!e.Test&&['pass','fail','skip'].includes(e.Action))
 if(results.length!==1||results[0].Action!=='pass'||results[0].Package!==pkg||packages.length!==1||packages[0].Action!=='pass'||packages[0].Package!==pkg||events.some(e=>e.Action==='fail'||e.Action==='skip'||e.Test&&e.Test!==upgradeTestName))fail()
 return true
}
// The producer seam is only for a fixed-failure owned-file unit test. Production
// always uses the original full managed build, and still full-loads its output.
export async function runNativeUpgrade({manager,owner,artifact,expected,attempt,env,checkPlatform},produce=build){
 const directory=join(attempt,'upgrade');await fs.mkdir(directory,{mode:0o700})
 const report=join(directory,'native.json'),result={format:'starter-native-upgrade-result/v1',status:'failed',sourceCommit:expected,managerId:owner.managerId,allocationId:env.STARTER_NATIVE_SERVICE_ALLOCATION,sourceHash:artifact.source.sourceHash,buildId:artifact.buildId,caseCount:0,phase:'previous-build',cleanup:'not-created'}
 let raw=Buffer.alloc(0),primaryError
 try{
  // Original managed producer and scratch lock; a replay would keep BuildID and
  // cannot be used as the second build. No release export or envelope mutation.
  const artifacts=join(manager.root,'artifacts');await fs.mkdir(artifacts,{recursive:true,mode:0o700})
  const produced=await produce(manager.root,process.cwd(),artifacts,{clean:true})
  const a=await loadArtifact(join(produced.releaseDirectory,'manifest.json'),{sourceCommit:expected})
  const binding={managerId:owner.managerId,allocationId:result.allocationId,...bindNativeUpgrade(a,artifact,expected)}
  Object.assign(result,binding,{previousArtifactSHA256:a.artifactSHA256,currentArtifactSHA256:artifact.artifactSHA256,previousManifestSHA256:hash(await fs.readFile(join(a.releaseDirectory,'manifest.json'))),currentManifestSHA256:hash(await fs.readFile(join(artifact.releaseDirectory,'manifest.json'))),caseCount:1,phase:'native-case',cleanup:'unconfirmed'})
  await write(join(directory,'intent.json'),result)
  const invocation=nativeUpgradeInvocation(env,a,artifact,report,binding)
  try{raw=await run('go',invocation.args,{cwd:resolve('server'),env:invocation.env,privateFiles:true})}catch(error){raw=error.stdout||raw;throw error}
  const native=await json(report);requireNativeUpgradeEvidence(native,raw,binding)
  checkPlatform(await json(join(directory,'native-platform.json')),native,{managerId:binding.managerId,allocationId:binding.allocationId,sourceHash:binding.sourceHash,buildId:binding.buildId})
  result.status='passed';result.cleanup='success'
  return result
 }catch(error){
  primaryError=error
  if(error.releaseEvidence)result.releaseEvidence=releaseBuildEvidence({...error.releaseEvidence,source:error.releaseSource??error.releaseEvidence.source})
  throw error
 }finally{
  try{
  await fs.writeFile(join(directory,'raw-go.json'),raw,{mode:0o600});result.rawSHA256=hash(raw)
  for(const [key,name] of [['nativeReportSHA256','native.json'],['platformReportSHA256','native-platform.json']])if(await fs.lstat(join(directory,name)).then(()=>true,()=>false))result[key]=hash(await fs.readFile(join(directory,name)))
  await write(join(directory,'result.json'),result);await secureEvidence(directory)
  }catch(error){if(!primaryError)throw error}
 }
}
