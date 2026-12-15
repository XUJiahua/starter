#!/usr/bin/env node
// Finite native service specialist. Uses the existing owner, source/artifact,
// resource budgets and evidence family; no new daemon or environment manager.
import * as fs from 'node:fs/promises'
import {join,resolve} from 'node:path'
import {pathToFileURL} from 'node:url'
import {parseArgs} from 'node:util'
import {Environment} from './runtime-env/environment.mjs'
import {loadArtifact} from './runtime-env/artifact.mjs'
import {fingerprint} from './runtime-env/source.mjs'
import {setup} from './preview-setup.mjs'
import {run,write,json,uuid,hash,privateRoot,installCancellation} from './runtime-env/core.mjs'
import {secureEvidence} from './runtime-env/evidence.mjs'
import {runNativeUpgrade} from './verify-agent-native-upgrade.mjs'
const testName='TestNativeUbuntuSystemdAgentLifecycle'
export const nativeStages=Object.freeze(['intent','verified_binary_prepared_inactive','actual_low_uid_wss_pending','acl_denial_then_local_diagnosis','explicit_config_fix_preserved_registration','verified_actual_gateway_access','systemd_restart_fresh_nonce_same_credential_automatic_recovery'])
const canonical=value=>typeof value==='string'&&/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(value)&&!/^0{8}-0{4}-0{4}-0{4}-0{12}$/.test(value)
export function requireNativeEvidence(report,raw,{managerId,allocationId,sourceHash,buildId}){
 const keys=['format','status','allocationId','managerId','sourceHash','buildId','agentId','slots','nativeUid','mainPids','stages','cleanup'].sort()
 if(!report||JSON.stringify(Object.keys(report).sort())!==JSON.stringify(keys)||report.format!=='starter-edge-native/v1'||report.status!=='passed'||report.cleanup!=='success'||report.managerId!==managerId||report.allocationId!==allocationId||report.sourceHash!==sourceHash||report.buildId!==buildId||!canonical(report.agentId)||!Array.isArray(report.slots)||report.slots.length!==2||report.slots.some(s=>!canonical(s))||new Set(report.slots).size!==2||!Number.isSafeInteger(report.nativeUid)||report.nativeUid<1||report.nativeUid>0xffffffff||!Array.isArray(report.mainPids)||report.mainPids.length!==2||report.mainPids.some(p=>!Number.isSafeInteger(p)||p<1||p>0x7fffffff)||report.mainPids[0]===report.mainPids[1]||JSON.stringify(report.stages)!==JSON.stringify(nativeStages))throw Error('incomplete native service Source Build owner stage or cleanup proof')
 const events=raw.toString().split('\n').filter(Boolean).map(line=>JSON.parse(line)),results=events.filter(e=>e.Test===testName&&['pass','fail','skip'].includes(e.Action)),packages=events.filter(e=>!e.Test&&['pass','fail','skip'].includes(e.Action))
 const pkg='github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel'
 if(results.length!==1||results[0].Action!=='pass'||results[0].Package!==pkg||packages.length!==1||packages[0].Action!=='pass'||packages[0].Package!==pkg||events.some(e=>e.Action==='fail'||e.Action==='skip'||e.Test&&e.Test!==testName))throw Error('native case must actually execute once and pass without skip or retry')
 return true
}
// Additional CI-platform proof; the original native lifecycle proof stays mandatory.
export function requireNativePlatformEvidence(report,native,binding){
 const exact=(value,keys)=>value&&typeof value==='object'&&!Array.isArray(value)&&JSON.stringify(Object.keys(value).sort())===JSON.stringify([...keys].sort())
 const top=['format','status','managerId','allocationId','sourceHash','buildId','agentId','exclusiveRunner','before','prepared','after','namespaceBefore','namespacePrepared','namespaceAfter','changeIntent','changed','preparationConfirmed','restoreState','code','preparationCode','restoreCode','nativeCleanup']
 const fail=()=>{throw Error('incomplete native platform Source Build identity absence or restore proof')}
 if(!exact(report,top)||report.format!=='starter-native-platform/v1'||report.status!=='passed'||report.code!=='complete'||report.preparationCode!=='prepared'||report.restoreCode!==''||report.nativeCleanup!=='success'||report.exclusiveRunner!==true||report.preparationConfirmed!==true||report.agentId!==native.agentId||!canonical(report.agentId))fail()
 for(const key of ['managerId','allocationId','sourceHash','buildId'])if(report[key]!==binding[key]||report[key]!==native[key])fail()
 const decimal=s=>typeof s==='string'&&/^(0|[1-9][0-9]{0,19})$/.test(s)&&BigInt(s)<=0xffffffffffffffffn
 const owner=n=>Number.isSafeInteger(n)&&n>=0&&n<=0xffffffff
 const fact=f=>exact(f,['available','directory','nonSymlink','rootOwner','uid','gid','noSpecialBits','mode','device','inode'])&&['available','directory','nonSymlink','rootOwner','noSpecialBits'].every(k=>f[k]===true)&&owner(f.uid)&&owner(f.gid)&&f.uid===0&&typeof f.mode==='string'&&/^0[0-7]{3}$/.test(f.mode)&&decimal(f.device)&&decimal(f.inode)&&f.inode!=='0'
 const same=(a,b)=>a.device===b.device&&a.inode===b.inode&&a.uid===b.uid&&a.gid===b.gid
 for(const key of ['before','prepared','after']){
  const snap=report[key]
  if(!exact(snap,['root','opt'])||!fact(snap.root)||!fact(snap.opt)||(parseInt(snap.root.mode,8)&0o22)!==0)fail()
 }
 const {before,prepared,after}=report
 if(!['0755','0777'].includes(before.opt.mode)||prepared.opt.mode!=='0755'||after.opt.mode!==before.opt.mode)fail()
 for(const snap of [prepared,after])if(!same(before.root,snap.root)||!same(before.opt,snap.opt)||before.root.mode!==snap.root.mode)fail()
 const namespace=['optParent','stateParent','base','state','unit','wants','lock','account','group','service']
 for(const key of ['namespaceBefore','namespacePrepared','namespaceAfter'])if(!exact(report[key],namespace)||!namespace.every(k=>report[key][k]==='absent'))fail()
 const change=before.opt.mode==='0777'
 if(report.changeIntent!==change||report.changed!==change||report.restoreState!==(change?'restored':'not-needed'))fail()
 return true
}
async function main(){
 installCancellation()
 const {values}=parseArgs({options:{artifact:{type:'string'},upgrade:{type:'boolean'}}})
 if(process.env.GITHUB_ACTIONS!=='true'||process.env.RUNNER_ENVIRONMENT!=='github-hosted'||!values.artifact)throw Error('dedicated GitHub-hosted native service job required')
 const expected=(await run('git',['rev-parse','HEAD'])).toString().trim()
 if((await run('git',['status','--porcelain'])).length)throw Error('native service requires exact clean source')
 const artifact=await loadArtifact(resolve(values.artifact),{sourceCommit:expected})
 if((await fingerprint(process.cwd())).sourceHash!==artifact.source.sourceHash)throw Error('native service artifact differs from reviewed source')
 await setup({budgetOnly:true})
 const manager=new Environment();await manager.init();const owner=await manager.registry(),allocationId=uuid(),root=join(manager.root,'native-service'),attempt=join(root,allocationId)
 await privateRoot(root);await fs.mkdir(attempt,{mode:0o700})
 const binding={managerId:owner.managerId,allocationId,sourceHash:artifact.source.sourceHash,buildId:artifact.buildId}
 const result={format:'starter-native-service-result/v1',status:'failed',...binding,sourceCommit:expected,artifactSHA256:artifact.artifactSHA256,caseCount:1,testName,cleanup:'unconfirmed'}
 const reportPath=join(attempt,'native.json'),rawPath=join(attempt,'raw-go.json'),platformPath=join(attempt,'native-platform.json')
 await write(join(attempt,'intent.json'),{...result,task:owner.task})
 let raw=Buffer.alloc(0)
 try{
  const osRelease=await fs.readFile('/etc/os-release','utf8'),pid1=(await fs.readFile('/proc/1/comm','utf8')).trim()
  if(process.platform!=='linux'||process.arch!=='x64'||pid1!=='systemd'||!/^ID="?ubuntu"?$/m.test(osRelease)||!/^VERSION_ID="?24\.04"?$/m.test(osRelease)) {result.status='environment-failed';result.caseCount=0;result.cleanup='not-created';throw Error('native runner platform precondition unavailable')}
  const env={...process.env,STARTER_NATIVE_SERVICE_JOB:'starter-edge-native/v1',STARTER_NATIVE_SERVICE_ARTIFACT:artifact.releaseDirectory,STARTER_NATIVE_SERVICE_REPORT:reportPath,STARTER_NATIVE_SERVICE_ALLOCATION:allocationId,STARTER_NATIVE_SERVICE_MANAGER:owner.managerId,STARTER_NATIVE_SERVICE_REVISION:expected,STARTER_NATIVE_SERVICE_SOURCE_HASH:artifact.source.sourceHash,STARTER_NATIVE_SERVICE_BUILD_ID:artifact.buildId}
  try{raw=await run('go',['test','-mod=readonly','-race','-json','-count=1','-run','^'+testName+'$','-timeout=150s','./internal/starter/tunnel'],{cwd:resolve('server'),env,privateFiles:true})}catch(error){raw=error.stdout||raw;throw error}
  const report=await json(reportPath);requireNativeEvidence(report,raw,binding)
  requireNativePlatformEvidence(await json(platformPath),report,binding)
  if(values.upgrade){
   let primaryError
   try{
    const upgrade=await runNativeUpgrade({manager,owner,artifact,expected,attempt,env,checkPlatform:requireNativePlatformEvidence})
    if(upgrade.status!=='passed'||upgrade.cleanup!=='success')throw Error('native upgrade proof failed')
   }catch(error){primaryError=error;throw error}
   finally{
    try{
     const file=join(attempt,'upgrade/result.json'),upgrade=await json(file)
     if(![0,1].includes(upgrade.caseCount)||!['passed','failed'].includes(upgrade.status))throw Error('invalid native upgrade attempt count')
     result.caseCount=1+upgrade.caseCount;result.upgradeStatus=upgrade.status
     result.upgradeResultSHA256=hash(await fs.readFile(file))
    }catch(error){if(!primaryError)throw error}
   }
  }
  result.status='passed';result.cleanup='success'
 }finally{
  await fs.writeFile(rawPath,raw,{mode:0o600});result.rawSHA256=hash(raw)
  if(await fs.lstat(reportPath).then(()=>true,()=>false)){result.nativeReportSHA256=hash(await fs.readFile(reportPath));if(result.status!=='passed')result.cleanup='unconfirmed'}
  if(await fs.lstat(platformPath).then(()=>true,()=>false))result.platformReportSHA256=hash(await fs.readFile(platformPath))
  await write(join(attempt,'result.json'),result);await secureEvidence(attempt)
  console.log(JSON.stringify({format:result.format,status:result.status,sourceCommit:expected,buildId:artifact.buildId,allocationId,cleanup:result.cleanup}))
 }
}
if(process.argv[1]&&import.meta.url===pathToFileURL(resolve(process.argv[1])).href)main().catch(()=>{console.error('native service specialist failed; inspect private owned evidence');process.exitCode=1})
