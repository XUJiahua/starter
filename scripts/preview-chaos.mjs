#!/usr/bin/env node
// Real task-owned processes/files only; the human-shaped control is allocated by this run.
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {join,resolve} from 'node:path'
import {parseArgs} from 'node:util'
import {Environment,describe} from './runtime-env/environment.mjs'
import {loadArtifact} from './runtime-env/artifact.mjs'
import {checkoutSource,fingerprint} from './runtime-env/source.mjs'
import {run,write,json,uuid,hash,buildHome,alive,identity,stopProcess,withCleanup,installCancellation} from './runtime-env/core.mjs'
import {startProcess,processChildren} from './runtime-env/process.mjs'
installCancellation()
const {values}=parseArgs({options:{artifact:{type:'string'}}}),build=await loadArtifact(values.artifact),manager=new Environment();await manager.init()
const runId=uuid(),root=join(manager.root,'chaos',runId),worktrees=[join(root,'runner'),join(root,'human-control')];await fs.mkdir(root,{recursive:true,mode:0o700})
const result={format:'starter-preview-chaos/v1',runId,source:build.source,buildId:build.buildId,artifactSHA256:build.artifactSHA256,managerSource:{commit:(await run('git',['rev-parse','HEAD'])).toString().trim(),...await fingerprint(process.cwd())},status:'failed',checks:[],cleanup:{status:'not-run'}}
let runner,human,fill,fillIdentity,child,stage='checkout-source'
try{
 for(const path of worktrees)await checkoutSource(process.cwd(),path,build.source.commit,build.source)
 stage='prepare-runner'
 runner=await manager.prepareRun(build,'roles-basic',{worktree:worktrees[0],clean:true,build,runId})
 stage='prepare-human-control'
 human=await manager.up({worktree:worktrees[1],fixture:'none',mode:'preview',build,runId})
 stage='human-read-only-control'
 const target=join(root,'human-target.json');await write(target,describe(human))
 await assert.rejects(run(process.execPath,[resolve('scripts/test-e2e.mjs'),'--suite','embedded','--target',target]))
 const smoke=await run(process.execPath,[resolve('scripts/test-e2e.mjs'),'--suite','smoke','--target',target]);assert.equal(JSON.parse(smoke).status,'passed')
 result.checks.push({id:'E2E08-human',status:'passed',humanInstance:human.instanceId,mutationTarget:'refused',readOnlySmoke:'passed'})
 // Allocate pages in this task's hard-capped filesystem, never fill the root/shared mount.
 stage='low-space-control'
 const before=await fs.statfs(buildHome()),bytes=Math.ceil((before.bavail*before.bsize-4.5*1024**3)/4096)*4096
 assert.ok(bytes>0&&bytes<4*1024**3,'safe owned low-space control budget')
 fill=join(buildHome(),'low-space-'+runId);await fs.writeFile(fill,'',{mode:0o600,flag:'wx'});fillIdentity=await fs.lstat(fill)
 await run('fallocate',['-l',String(bytes),fill]);const low=await fs.statfs(buildHome());assert.ok(low.bavail*low.bsize<5*1024**3)
 let refusal
 try{await manager.refresh(runner.instanceId);assert.fail('low disk refresh unexpectedly ran')}catch(e){assert.match(e.message,/low disk/);refusal=e.message}
 await manager.probe(runner);await manager.probe(human)
 await write(join(root,'low-space-attempt.json'),{status:'environment-failed',expectedControl:true,error:refusal,allocatedBytes:bytes,freeBytes:low.bavail*low.bsize,unchangedActiveBuild:runner.build.buildId})
 const actual=await fs.lstat(fill);assert.equal(actual.ino,fillIdentity.ino);assert.equal(actual.uid,process.getuid());await fs.rm(fill);fill=null
 result.checks.push({id:'PV08-low-space',status:'passed',allocatedBytes:bytes,refusal,runnerAndHuman:'still ready'})
 // Cancel an actual new candidate while its install/build subprocess is alive.
 stage='candidate-cancellation-control'
 const builds=join(runner.root,'builds'),prior=new Set(await fs.readdir(builds).catch(()=>[])),log=join(root,'cancelled-refresh.log')
 child=await startProcess(process.execPath,[resolve('scripts/preview.mjs'),'refresh','--instance',runner.instanceId],{env:process.env,log})
 let candidate,worker
 for(let n=0;n<1000;n++){
  if(!await alive(child))throw new Error('candidate finished before real cancellation control')
  for(const id of (await fs.readdir(builds).catch(()=>[])).filter(id=>!prior.has(id))){const file=join(builds,id,'state.json');try{const state=await json(file);if(state.state==='building')candidate={id,file,state}}catch{}}
  if(candidate){
   const visit=async pid=>{
    const current=await identity(pid);if(!current||current.boot!==child.boot)return null
    const command=(await fs.readFile(`/proc/${pid}/cmdline`).catch(()=>Buffer.alloc(0))).toString().replaceAll('\0',' ')
    if(current.executable===process.execPath&&!command.includes('/runtime-env/process-host.mjs')&&command.includes('pnpm')&&command.includes('install'))return {...current,commandLineSHA256:hash(command)}
    for(const next of await processChildren(pid)){const found=await visit(next);if(found)return found}
    return null
   }
   worker=await visit(child.pid)
   if(worker)break
  }
  await new Promise(r=>setTimeout(r,10))
 }
 assert.ok(candidate&&worker,'real candidate/source and install/build worker required before cancelling')
 await stopProcess(child);assert.equal(await alive(child),false)
 const raw=await fs.readFile(log);assert.ok(raw.includes('environment-failed'))
 const current=await manager.select(runner.instanceId);assert.equal(current.activeBuildId,runner.build.buildId);assert.equal(current.pendingBuild.state,'failed');await manager.probe(current);await manager.probe(human)
 const failures=(await fs.readdir(join(builds,candidate.id))).filter(name=>name.startsWith('failure-'));assert.ok(failures.length>0)
 const evidence={status:'environment-failed',expectedControl:true,process:child,worker,candidateBuildId:candidate.id,sourceHash:candidate.state.source.sourceHash,logSHA256:hash(raw),failures,activeBuildId:current.activeBuildId}
 await write(join(root,'cancelled-build-attempt.json'),evidence)
 result.checks.push({id:'PV07/PV08/E2E08-cancel',status:'passed',attempt:evidence,controlStatus:'passed',runnerAndHuman:'still ready'})
 result.status='passed'
}catch(e){result.failureStage=stage;result.error=e.message;await fs.writeFile(join(root,'failure.log'),String(e.cause||e.stack),{mode:0o600})}
finally{
 const errors=[]
 await withCleanup(async()=>{
  if(child&&await alive(child))try{await stopProcess(child)}catch(e){errors.push({process:child,error:e.message})}
  if(fill)try{const actual=await fs.lstat(fill);if(actual.ino!==fillIdentity.ino||actual.uid!==process.getuid())throw new Error('fill ownership changed');await fs.rm(fill)}catch(e){errors.push({fill,error:e.message})}
  for(const d of (await manager.status()).filter(d=>d.runId===runId&&worktrees.includes(d.worktree)))try{await manager.destroy(d.instanceId,d.allocationId)}catch(e){errors.push({instanceId:d.instanceId,error:e.message})}
  for(const path of worktrees)try{if(await fs.lstat(path).then(()=>true,()=>false))await run('git',['worktree','remove','--force',path])}catch(e){errors.push({worktree:path,error:e.message})}
 })
 result.cleanup={status:errors.length?'failed':'success',errors};await write(join(root,'result.json'),result);console.log(JSON.stringify({status:result.status,cleanup:result.cleanup.status,failureStage:result.failureStage??null,evidence:root}));process.exitCode=result.status==='passed'&&!errors.length?0:1
}
