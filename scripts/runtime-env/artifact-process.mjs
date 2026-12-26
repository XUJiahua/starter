import {native,linuxTarget,requireNativeDocker} from './platform.mjs'
import {releasePath,recheckArtifact} from './artifact.mjs'
import {recordRuntimeFailure} from './runtime-failure.mjs'
import * as fs from 'node:fs/promises'
import { join } from 'node:path'
import { run,json,write,exists,fail,uuid,hash,lock } from './core.mjs'
import { startOwned,inspectOwned,removeOwned,absentInspect } from './containers.mjs'
export function requireArtifactImage(image,ref,d,build){
 const labels=image?.Config?.Labels
 if(image?.Os!=='linux'||image.Architecture!==native.arch||!/^sha256:[0-9a-f]{64}$/.test(image.Id)||
    (ref.id&&ref.id!==image.Id)||labels?.task!==d.task||labels?.['starter.manager']!==d.managerId||
    labels?.['starter.build']!==build.buildId||labels?.['starter.artifact']!==build.artifactSHA256){
  fail('artifact image platform or ownership mismatch')
 }
}
export async function ensureImage(manager,d,build){
 await requireNativeDocker(run)
 await recheckArtifact(build,{allowDirty:d.mode!=='test'})
 return lock(join(manager.root,'images',build.buildId+'.lock'),()=>prepareImage(manager,d,build),{waitSeconds:30})
}
async function prepareImage(manager,d,build){
 const file=join(manager.root,'images',build.buildId+'.json'),tag='starter-preview-'+d.managerId+'-'+build.buildId
 if(await exists(file)){
  const ref=await json(file)
  if(ref.tag!==tag||ref.managerId!==d.managerId||ref.buildId!==build.buildId||ref.artifactSHA256!==build.artifactSHA256)fail('artifact image reference mismatch')
  let image
  try{image=JSON.parse(await run('docker',['image','inspect',ref.id||ref.tag]))[0]}catch(e){
   // An intent without an ID may survive an interrupted build. A recorded full ID may never be replaced silently.
   if(ref.id||!absentInspect(e,ref.tag,'image'))throw e
  }
  if(image){
   requireArtifactImage(image,ref,d,build)
   return {...ref,id:image.Id}
  }
 }
 const ref={tag,managerId:d.managerId,buildId:build.buildId,artifactSHA256:build.artifactSHA256}
 await write(file,ref)
 await run('docker',['build','--platform',linuxTarget,'--label','task='+d.task,'--label','starter.manager='+d.managerId,'--label','starter.build='+build.buildId,'--label','starter.artifact='+build.artifactSHA256,'-t',tag,releasePath(build)])
 const image=JSON.parse(await run('docker',['image','inspect',tag]))[0]
 requireArtifactImage(image,ref,d,build);ref.id=image.Id
 await write(file,ref);return ref
}
export async function launchArtifact(manager,d,build,environment,image){
 const allowed=new Set(['STARTER_LISTEN','STARTER_PUBLIC_URL','STARTER_LOOPBACK_TEST','STARTER_DATABASE_DSN','STARTER_OBSERVE_TOKEN','STARTER_PREVIEW_INSTANCE','STARTER_TRUSTED_PROXIES','STARTER_OIDC_CONFIG','STARTER_SESSION_KEY','STARTER_PROVIDER_SECRET_KEY','STARTER_AUTH_MODE','STARTER_ALLOW_LOCAL_PASSWORD_LOGIN','SSL_CERT_FILE'])
 if(Object.entries(environment).some(([key,value])=>!allowed.has(key)||typeof value!=='string'))fail('unapproved app runtime environment key/type')
 if(environment.STARTER_DATABASE_DSN!==d.dataset.appDSN||environment.STARTER_PREVIEW_INSTANCE!==d.instanceId)fail('app runtime credential/instance mismatch')
 const args=['--platform',linuxTarget,'--network','host','--read-only','--cap-drop=ALL','--security-opt=no-new-privileges','--memory=256m','--cpus=1','--pids-limit=128','--label','starter.instance='+d.instanceId,'--label','starter.build='+build.buildId,'--label','starter.artifact='+build.artifactSHA256]
 for(const key of Object.keys(environment))args.push('-e',key)
 args.push(image.id)
 const ref=await startOwned({name:'starter-app-'+d.instanceId+'-'+build.buildId,allocationId:d.allocationId,managerId:d.managerId,task:d.task,args,env:{...process.env,...environment},record:async resource=>{d.artifactContainer={...resource,imageId:image.id,buildId:build.buildId,artifactSHA256:build.artifactSHA256,source:{commit:build.source.commit,sourceHash:build.source.sourceHash}};await manager.save(d)}})
 const c=await inspectOwned(ref)
 d.artifactContainer={...d.artifactContainer,id:ref.id,pid:c.State.Pid,startedAt:c.State.StartedAt,boot:(await fs.readFile('/proc/sys/kernel/random/boot_id','utf8')).trim()}
 await manager.save(d);return d.artifactContainer
}
export async function artifactAlive(d){
 if(!d.artifactContainer)return false
 try{
  const ref=d.artifactContainer,c=await inspectOwned(ref)
  return c.State.Running&&c.Image===ref.imageId&&c.State.Pid===ref.pid&&c.State.StartedAt===ref.startedAt&&ref.boot===(await fs.readFile('/proc/sys/kernel/random/boot_id','utf8')).trim()&&c.Config.Labels['starter.instance']===d.instanceId&&c.Config.Labels['starter.build']===ref.buildId&&c.Config.Labels['starter.artifact']===ref.artifactSHA256
 }catch{return false}
}
export async function retireArtifact(manager,d){
 const ref=d.artifactContainer;if(!ref)return
 const c=await inspectOwned(ref,{allowAbsent:true})
 if(c){
  if(c.Image!==ref.imageId||c.Config.Labels['starter.instance']!==d.instanceId||c.Config.Labels['starter.build']!==ref.buildId||c.Config.Labels['starter.artifact']!==ref.artifactSHA256)fail('artifact container identity mismatch; no signal sent')
  if(!c.State.Running&&c.State.ExitCode!==0){
   const b=[d.build,d.pendingBuild,d.previousBuild].find(b=>b?.buildId===ref.buildId&&b.source)||{buildId:ref.buildId,artifactSHA256:ref.artifactSHA256,source:ref.source}
   if(!b.source||!Number.isFinite(Date.parse(c.State.FinishedAt)))fail('runtime failure identity/time unavailable; retain owned container for diagnosis')
   await recordRuntimeFailure(manager,d,b,{phase:'runtime-exit',failedAt:c.State.FinishedAt,containerId:ref.id,error:new Error('owned artifact exited with code '+c.State.ExitCode)})
  }
  if(c.State.Running)await run('docker',['stop','--time','10',ref.id])
  const raw=await run('docker',['logs',ref.id],{combined:true}),file=join(d.root,'runtime','artifact-'+ref.buildId+'-'+uuid()+'.log')
  await fs.mkdir(join(d.root,'runtime'),{recursive:true,mode:0o700});await fs.writeFile(file,raw,{mode:0o600,flag:'wx'})
  ;(d.runtimeLogEvidence||=[]).push({file,sha256:hash(raw),containerId:ref.id,buildId:ref.buildId,exitCode:c.State.Running?null:c.State.ExitCode,outcome:c.State.Running?'stopped':c.State.ExitCode===0?'exited':'failed',observedAt:new Date().toISOString()})
  await removeOwned(ref)
 }
 d.lastReadyBuildId=d.activeBuildId||d.lastReadyBuildId||null;d.activeBuildId=null;d.artifactContainer=null;await manager.save(d)
}
