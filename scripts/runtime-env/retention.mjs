// Collect only per-instance build payloads; original attempts/logs/metadata remain immutable evidence.
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {json,write,exists,privateRoot,fail,uuid,hash,run} from './core.mjs'
import {absentInspect} from './containers.mjs'
const idPattern=/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/
export function referencedBuilds(descriptors){
 const ids=new Set()
 for(const d of descriptors)for(const id of [d.build?.buildId,d.previousBuild?.buildId,d.pendingBuild?.buildId,d.activeBuildId,d.artifactContainer?.buildId,d.resetJournal?.oldBuild?.buildId,...(Array.isArray(d.tunnel?.retirement?.referencedBuildIds)?d.tunnel.retirement.referencedBuildIds:[]),...(Array.isArray(d.retirement?.referencedBuildIds)?d.retirement.referencedBuildIds:[])])if(id)ids.add(id)
 for(const d of descriptors)for(const b of [d.tunnel?.fixtureBuild,...Object.values(d.tunnel?.componentBuilds||{}),d.tunnel?.refreshJournal?.oldBuild,d.tunnel?.refreshJournal?.candidate])if(b?.buildId)ids.add(b.buildId)
 return ids
}
export async function collectBuilds(manager,d,descriptors,{dryRun=true,now=Date.now()}={}){
 const directory=join(d.root,'builds'),references=referencedBuilds(descriptors),results=[]
 if(!await exists(directory))return results
 await privateRoot(directory)
 const runtimeFailures=[]
 const runtime=join(d.root,'runtime')
 if(await exists(runtime)){
  await privateRoot(runtime)
  for(const name of await fs.readdir(runtime))if(/^runtime-failure-[a-f0-9-]{36}\.json$/.test(name)){
   const event=await json(join(runtime,name))
   if(event.format!=='starter-runtime-failure/v1'||event.managerId!==d.managerId||event.instanceId!==d.instanceId||event.allocationId!==d.allocationId||!idPattern.test(event.buildId)||!Number.isFinite(Date.parse(event.failedAt)))fail('runtime failure retention identity/time mismatch')
   runtimeFailures.push(event)
  }
 }
 for(const id of await fs.readdir(directory)){
  if(!idPattern.test(id)||references.has(id))continue
  const path=join(directory,id);await privateRoot(path)
  if(!await exists(join(path,'state.json')))continue // Incomplete/unknown intent is retained for explicit diagnosis.
  const state=await json(join(path,'state.json'))
  if(state.buildId!==id)fail('build retention ownership mismatch')
  if(state.retention?.status==='collected')continue
  const failed=(await fs.readdir(path)).filter(name=>/^failure-[a-f0-9-]+\.json$/.test(name))
  const failureTimes=await Promise.all(failed.map(async name=>{const file=join(path,name),event=await json(file);return event.failedAt?Date.parse(event.failedAt):(await fs.stat(file)).mtimeMs}))
  for(const event of runtimeFailures.filter(event=>event.buildId===id)){
   if(event.sourceHash!==state.source?.sourceHash||event.artifactSHA256!==state.artifactSHA256)fail('runtime failure Build provenance mismatch')
   failureTimes.push(Date.parse(event.failedAt))
  }
  // Old descriptors did not distinguish a stopped running container from probe rejection.
  // Conservatively retain that legacy evidence from its observed log time, never build mtime.
  for(const log of d.runtimeLogEvidence||[])if(log.buildId===id&&!log.outcome&&(log.exitCode===null||log.exitCode!==0))failureTimes.push(log.observedAt?Date.parse(log.observedAt):(await fs.stat(log.file)).mtimeMs)
  if(failureTimes.some(time=>!Number.isFinite(time)))fail('invalid failure retention timestamp')
  if(state.state!=='built'&&!failed.length)continue
  const rejected=failureTimes.length>0,latestFailureAt=rejected?Math.max(...failureTimes):null
  if(rejected&&latestFailureAt>now-7*86400000)continue
  const entry={kind:'build-payload',instanceId:d.instanceId,allocationId:d.allocationId,buildId:id,path,sourceHash:state.source?.sourceHash,latestFailureAt:rejected?new Date(latestFailureAt).toISOString():null,policy:rejected?'failed>=7days':'outside current/previous/referenced builds',status:dryRun?'candidate':'collecting'}
  if(!dryRun){
   // Re-check the exact image and its complete container-use inventory; never force image removal.
   const imageFile=join(manager.root,'images',id+'.json')
   if(await exists(imageFile)){
    const ref=await json(imageFile);if(ref.managerId!==d.managerId||ref.buildId!==id)fail('build image retention identity mismatch')
    let image;try{image=JSON.parse(await run('docker',['image','inspect',ref.id||ref.tag]))[0]}catch(error){if(!absentInspect(error,ref.id||ref.tag,'image'))throw error}
    if(image){if(image.Id!==ref.id||image.Config.Labels?.['starter.manager']!==d.managerId||image.Config.Labels?.['starter.build']!==id||image.Config.Labels?.['starter.artifact']!==ref.artifactSHA256)fail('build image retention labels mismatch');if((await run('docker',['ps','-aq','--filter','ancestor='+ref.id])).length)continue;await run('docker',['image','rm',ref.id]);entry.imageId=ref.id}
   }
   const evidence=join(d.root,'runtime','build-retention-'+uuid()+'.json');await write(evidence,{...entry,source:state.source,at:new Date(now).toISOString()})
   // Only finite payload names. Keep source inventory, state, raw logs and every failure forever by default.
   for(const name of await fs.readdir(path))if(['source','release'].includes(name)||/^release-failed-[a-f0-9-]{36}$/.test(name)){const target=join(path,name),stat=await fs.lstat(target);if(!stat.isDirectory()||stat.isSymbolicLink()||await fs.realpath(target)!==target)fail('build payload identity mismatch');await fs.rm(target,{recursive:true})}
   state.retention={status:'collected',at:new Date(now).toISOString(),evidence,sha256:hash(await fs.readFile(evidence))};await write(join(path,'state.json'),state);entry.status='collected'
  }
  results.push(entry)
 }
 return results
}
