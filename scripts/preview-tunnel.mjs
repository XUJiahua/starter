#!/usr/bin/env node
// Thin verbs on the original owner-locked Environment; no second controller.
import * as fs from 'node:fs/promises'
import {join,resolve} from 'node:path'
import {fileURLToPath} from 'node:url'
import {parseArgs} from 'node:util'
import {Environment} from './runtime-env/environment.mjs'
import {loadArtifact} from './runtime-env/artifact.mjs'
import {tunnelProfile} from './runtime-env/tunnel-profile.mjs'
import {readTunnelPublicOrigins} from './runtime-env/tunnel-origins.mjs'
import {parseTunnelCertificateValidityHours} from './runtime-env/tunnel-materials.mjs'
import {tunnelRoutes} from './runtime-env/tunnel-lifecycle.mjs'
import {run,uuid,installCancellation,withCleanup,fail} from './runtime-env/core.mjs'

const id=/^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$/
export async function previewTunnel(argv,manager=new Environment()){
 const {values:v,positionals}=parseArgs({args:argv,allowPositionals:true,options:{artifact:{type:'string'},source:{type:'string'},suite:{type:'string'},instance:{type:'string'},allocation:{type:'string'},operation:{type:'string'},'origins-file':{type:'string'},'certificate-validity-hours':{type:'string'}}})
 const action=positionals[0],actions=['up','status','routes','stop','recover','refresh','smoke','destroy','retire-stop']
 if(positionals.length!==1||!actions.includes(action))fail('one finite tunnel lifecycle action required')
 const allowed=new Set(action==='up'?['source','artifact','suite','origins-file','certificate-validity-hours']:action==='refresh'?['instance','allocation','source','artifact']:action==='recover'||action==='retire-stop'?['instance','allocation','operation']:['instance','allocation'])
 if(Object.keys(v).some(key=>!allowed.has(key)))fail('option not valid for lifecycle action')
 if(['up','refresh'].includes(action)&&(!/^[a-f0-9]{40}$/.test(v.source||'')||!v.artifact))fail('immutable source and complete artifact required')
 if(action!=='up'&&(!id.test(v.instance||'')||!id.test(v.allocation||''))||v.operation&&!id.test(v.operation))fail('exact lifecycle UUIDs required')
 if(action==='up'){
  const certificateValidityHours=parseTunnelCertificateValidityHours(v['certificate-validity-hours'])
  const profile=tunnelProfile(v.suite||'tunnel')
  if(v['origins-file'])await readTunnelPublicOrigins(v['origins-file'],{authentication:profile.authentication})
  if((await run('git',['rev-parse','HEAD'])).toString().trim()!==v.source||(await run('git',['status','--porcelain'])).length)fail('exact clean source required')
  const artifact=await loadArtifact(v.artifact,{sourceCommit:v.source})
  const d=await manager.up({mode:'preview',suite:v.suite||'tunnel',fixture:profile.fixture,targetKind:'tunnel-topology',build:artifact,worktree:process.cwd(),runId:uuid(),clean:true,...(v['origins-file']?{originsFile:v['origins-file']}:{}),...(certificateValidityHours!==undefined?{certificateValidityHours}:{})})
  return tunnelRoutes(d)
 }
 await manager.init()
 const d=await manager.select(v.instance)
 if(d.targetKind!=='tunnel-topology'||d.allocationId!==v.allocation)fail('exact owned tunnel allocation required')
 if(action==='status'){
  const [observed]=await manager.status(v.instance)
  return {...tunnelRoutes(observed),observedState:observed.observedState||null}
 }
 if(action==='routes')return manager.routes(v.instance)
 if(action==='smoke')return manager.smoke(v.instance)
 if(action==='destroy')return manager.destroy(v.instance,v.allocation)
 if(action==='stop')return tunnelRoutes(await manager.stop(v.instance))
 if(action==='recover')return tunnelRoutes(await manager.recover(v.instance,undefined,v.operation))
 if(action==='retire-stop')return manager.retireStop(v.instance,v.allocation,v.operation||null)
 const build=await loadArtifact(v.artifact,{sourceCommit:v.source})
 return tunnelRoutes(await manager.refresh(v.instance,{build}))
}
if(process.argv[1]&&resolve(process.argv[1])===fileURLToPath(import.meta.url)){
 installCancellation();const manager=new Environment()
 try{const result=await previewTunnel(process.argv.slice(2),manager);console.log(JSON.stringify(result));if(result?.status==='retirement-pending')process.exitCode=1}catch(error){
  let cleanup={status:'not-attempted'}
  // Only a failed initial up owns a just-created allocation to destroy. A
  // failed maintenance operation retains the existing preview for recovery.
  if(process.argv[2]==='up'&&id.test(error.instanceId||'')&&id.test(error.allocationId||''))try{cleanup=await withCleanup(()=>manager.destroy(error.instanceId,error.allocationId))}catch{cleanup={status:'failed'}}
  const directory=join(manager.root,'cleanup-failures'),file=join(directory,'tunnel-cli-'+uuid()+'.log')
  try{await fs.mkdir(directory,{recursive:true,mode:0o700});await fs.writeFile(file,String(error.stack||error),{mode:0o600,flag:'wx'})}catch{/* Original operation is already failed, never promote it to success. */}
  console.error(JSON.stringify({status:'environment-failed',phase:'tunnel-lifecycle',cleanup,...(error.retirementOperation?{operationId:error.retirementOperation}:{}),requiredAction:'read private failure; status/recover exact owned operation; do not retry automatically'}));process.exitCode=1
 }
}
