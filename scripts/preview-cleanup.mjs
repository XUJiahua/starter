#!/usr/bin/env node
// Explicit cleanup of registered test allocations only; human previews remain untouched.
import * as fs from 'node:fs/promises'
import { join } from 'node:path'
import { Environment } from './runtime-env/environment.mjs'
import { home,exists,json,write,withCleanup,privateRoot,fail } from './runtime-env/core.mjs'
if(!process.env.STARTER_PREVIEW_HOME||!process.env.STARTER_PREVIEW_TASK)fail('cleanup requires explicit task and private state; no default home is scanned')
const root=home(),errors=[],results=[]
if(!await exists(root))fail('cleanup state does not exist; no files created')
await privateRoot(root)
if(await exists(join(root,'registry.json'))){
 const manager=new Environment(root)
 await withCleanup(async()=>{
  if((await manager.registry()).task!==process.env.STARTER_PREVIEW_TASK)fail('cleanup registry task ownership mismatch')
  const active=await manager.status()
  for(const d of active.filter(d=>d.mode==='test').sort((a,b)=>Number(Boolean(b.datasetOwner))-Number(Boolean(a.datasetOwner)))){
   try{results.push(await manager.destroy(d.instanceId,d.allocationId))}catch(e){errors.push({instanceId:d.instanceId,error:e.message})}
  }
  const seen=new Set()
  for(const entry of (await manager.registry()).instances){const d=await manager.select(entry.instanceId),ref=d.devSourceRef;if(ref&&!seen.has(ref.id)&&await exists(ref.directory)){seen.add(ref.id);try{await manager.releaseDevSource(ref,ref.runId)}catch(e){errors.push({sourceId:ref.id,error:e.message})}}}
  if((await manager.status()).some(d=>d.mode!=='test'))errors.push({error:'human preview retained; build scratch must remain mounted'})
 })
}
const result={format:'starter-preview-cleanup/v1',status:errors.length?'failed':'success',results,errors}
await write(join(root,'ci-cleanup-result.json'),result)
console.log(JSON.stringify(result));process.exitCode=errors.length?1:0
