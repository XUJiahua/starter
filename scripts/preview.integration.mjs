#!/usr/bin/env node
import {prepareBrowserSource,releaseBrowserSource} from './runtime-env/browser.mjs'
import {failureRetentionControl} from './runtime-env/retention-control.mjs'
import {fileURLToPath} from 'node:url'
import {withCleanup} from './runtime-env/core.mjs'
import {datasetPrivate} from './runtime-env/state.mjs'
// Real lifecycle tests on owned test Datasets, never a human preview or production DB.
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import { join,resolve } from 'node:path'
import { parseArgs } from 'node:util'
import { Environment } from './runtime-env/environment.mjs'
import { loadArtifact } from './runtime-env/artifact.mjs'
import { json,write,uuid,run,hash,identity,stopProcess,alive,fail } from './runtime-env/core.mjs'
import { rowSnapshot,backupDataset } from './runtime-env/recovery.mjs'
import { sql,inspectDataset,destroyDataset } from './runtime-env/dataset.mjs'
import { fingerprint,checkoutSource } from './runtime-env/source.mjs'
import { probe } from './runtime-env/probe.mjs'
const {installCancellation}=await import('./runtime-env/core.mjs');installCancellation()
const {values}=parseArgs({options:{artifact:{type:'string'},tunnel:{type:'boolean'},'candidate-artifact':{type:'string'},'origins-file':{type:'string'}}})
if(values['candidate-artifact']&&!values.tunnel)fail('candidate-artifact requires the finite tunnel integration branch')
if(values['origins-file']&&!values.tunnel)fail('origins-file requires the finite tunnel integration branch')
if(values.tunnel){await (await import('./runtime-env/tunnel-integration.mjs')).verifyTunnelLifecycle(values.artifact,values['candidate-artifact'],values['origins-file'])}else{
const build=await loadArtifact(values.artifact),manager=new Environment();await manager.init()
const runId=uuid(),root=join(manager.root,'integration',runId);await fs.mkdir(root,{recursive:true,mode:0o700})
const worktrees=[join(root,'worktree-a'),join(root,'worktree-b')],allocated=[],checks=[]
const http=async(d,path,{token,method='GET',data,expected=200}={})=>{
 const response=await fetch(d.origins.local+path,{method,headers:{...(token?{'x-token':token}:{}),...(data?{'Content-Type':'application/json'}:{})},...(data?{body:JSON.stringify(data)}:{})})
 assert.equal(response.status,expected,path);return response.headers.get('content-type')?.includes('json')?await response.json():Buffer.from(await response.arrayBuffer())
}
const login=async(d,name)=>{const p=await json(datasetPrivate(d.dataset,'personas.json'));const result=await http(d,'/api/base/login',{method:'POST',data:{username:p.usernames[name],password:p.password}});assert.ok(result.data?.token);return result.data.token}
let browserSource,browserCompletion
let result={managerSource:{commit:(await run('git',['rev-parse','HEAD'])).toString().trim(),...await fingerprint(process.cwd())},format:'starter-preview-integration/v1',source:build.source.commit,sourceHash:build.source.sourceHash,buildId:build.buildId,artifactSHA256:build.artifactSHA256,status:'failed',checks}
try{
 for(const worktree of worktrees)await checkoutSource(process.cwd(),worktree,build.source.commit,build.source)
 const pair=await Promise.all(worktrees.map(worktree=>manager.up({worktree,mode:'test',fixture:'roles-basic',build,runId})))
 allocated.push(...pair);let [a,b]=pair
 assert.notEqual(a.slot,b.slot);assert.notEqual(a.instanceId,b.instanceId);assert.notEqual(a.dataset.datasetId,b.dataset.datasetId);assert.notEqual(a.dataset.passwords.app,b.dataset.passwords.app)
 await assert.rejects(probe(a.origins.local,b,b.build));checks.push({id:'PV01/PV04',status:'passed',instances:pair.map(d=>({instanceId:d.instanceId,datasetId:d.dataset.datasetId,origin:d.origins.local,buildId:d.build.buildId}))})
 await assert.rejects(manager.up({worktree:worktrees[0],mode:'test',fixture:'none'}),/full slot/)
 const token=await login(a,'alice'),reader=await login(a,'reader'),operator=await login(a,'operator')
 await http(b,'/api/starter/me',{token,expected:401})
 const record=(await http(a,'/api/starter/tenants/alpha/projects',{token,method:'POST',data:{title:'Persistent preview continuity'}})).data
 const p=await json(datasetPrivate(a.dataset,'personas.json')),path='/api/starter/tenants/alpha'
 // The platform token starts without tenant access; entering as owner is an
 // explicit, audited governance action before it can revoke tenant grants.
 await http(a,path+'/members',{token:operator,expected:403})
 const me=(await http(a,'/api/starter/me',{token:operator})).data,tenant=(await http(a,'/api/starter/platform/tenants/alpha',{token:operator})).data
 await http(a,'/api/starter/platform/tenants/alpha/owners',{token:operator,method:'POST',data:{accountId:me.account.id,tenantVersion:tenant.version,reason:'explicit lifecycle revocation operator entry'}})
 const member=(await http(a,path+'/members',{token:operator})).data.find(row=>row.accountId===p.subjects.reader.slice(4));assert.ok(member)
 await http(a,path+'/members/'+member.id+'/assignments',{token:operator,method:'PUT',data:{roleIds:[],memberVersion:member.version,assignmentVersion:member.assignmentVersion,reason:'explicit reader revocation continuity control'}})
 await http(a,path+'/projects',{token:reader,expected:403})
 const bytes=Buffer.from('owned-recovery-blob-'+runId),form=new FormData();form.set('file',new Blob([bytes]),'recovery.txt')
 const upload=await fetch(a.origins.local+'/api/starter/tenants/alpha/attachments',{method:'POST',headers:{'x-token':token},body:form});assert.equal(upload.status,200);const attachment=(await upload.json()).data
 assert.deepEqual(await http(a,'/api/starter/tenants/alpha/attachments/'+attachment.id+'/content',{token}),bytes)
 const origin=a.origins.local,oldBuild=a.build.buildId
 browserSource=await prepareBrowserSource(manager,worktrees[0],build.source,runId)
 const ui=join(root,'preview-ui');await fs.mkdir(ui,{mode:0o700});const browserConfig=join(ui,'config.json'),uiReady=join(ui,'ready.json'),uiContinue=join(ui,'continue.json')
 await write(browserConfig,{package:join(browserSource.directory,'source/web/package.json'),origin,username:p.usernames.alice,password:p.password,source:build.source,oldBuildId:oldBuild,instanceId:a.instanceId,datasetId:a.dataset.datasetId,ready:uiReady,continue:uiContinue,result:join(ui,'result.json'),trace:join(ui,'trace.zip'),screenshot:join(ui,'draft.png')})
 let browserError;browserCompletion=run(process.execPath,[fileURLToPath(new URL('./runtime-env/preview-browser.mjs',import.meta.url)),browserConfig]).catch(error=>{browserError=error})
 for(let n=0;n<1200;n++){if(browserError)throw browserError;if(await fs.stat(uiReady).then(()=>true,()=>false))break;if(n===1199)throw new Error('preview browser never reached real draft');await new Promise(r=>setTimeout(r,50))}
 // Password login persists its session and audit. The quiescent comparison
 // starts only after the real browser has logged in and reached its draft.
 const draft=await json(uiReady);assert.equal(draft.status,'draft-ready');assert.equal(draft.loginWrites,1);assert.equal(draft.writes,0)
 const before=await rowSnapshot(a.dataset)
 a=await manager.refresh(a.instanceId)
 await write(uiContinue,{newBuildId:a.build.buildId});await browserCompletion;if(browserError)throw browserError
 assert.equal((await json(join(ui,'result.json'))).status,'passed');await releaseBrowserSource(manager,browserSource);browserSource=null
 checks.push({id:'E2E10-preview-version',status:'passed',evidence:join(ui,'result.json'),humanReview:'not performed'})
 assert.equal(a.origins.local,origin);assert.notEqual(a.build.buildId,oldBuild)
 assert.deepEqual(await rowSnapshot(a.dataset),before)
 assert.equal((await http(a,'/api/starter/tenants/alpha/projects/'+record.id,{token})).data.title,'Persistent preview continuity')
 await http(a,'/api/starter/tenants/alpha/projects',{token:reader,expected:403})
 checks.push({id:'PV06/PV09',status:'passed',oldBuild,newBuild:a.build.buildId,rowHashes:before,revocation:'preserved',origin})
 // An invalid edited Source must never hide or stop an already running immutable Build.
 const sourceLink=join(worktrees[0],'preview-snapshot-control'),priorCandidates=new Set(await fs.readdir(join(a.root,'builds')))
 await fs.symlink('/dev/null',sourceLink)
 try{
  const observed=(await manager.status(a.instanceId))[0];assert.equal(observed.sourceChanged,true);assert.equal(observed.sourceState,'invalid-or-unreadable');assert.equal(observed.readiness.local,'ready')
  await assert.rejects(manager.refresh(a.instanceId),/source symlinks refused/);await manager.probe(a)
  const rejected=(await fs.readdir(join(a.root,'builds'))).filter(id=>!priorCandidates.has(id));assert.equal(rejected.length,1)
  const path=join(a.root,'builds',rejected[0]),attempt=await json(join(path,'source-attempt.json'));assert.equal(attempt.commit,build.source.commit);assert.equal(attempt.sourceHash,null);assert.ok((await fs.readdir(path)).some(name=>name.startsWith('failure-')&&name.endsWith('.log')))
  checks.push({id:'PV03-invalid-source',status:'passed',rejectedBuildId:rejected[0],requestedSourceCommit:attempt.commit,sourceHash:null,reason:'invalid Source rejected before any artifact exists',activeBuildId:a.build.buildId,service:'still ready; status and cleanup inventory available'})
 }finally{await fs.rm(sourceLink,{force:true})}
 // Real process crash and stopped PG restart, with the same owned persistent data.
 await run('docker',['kill','--signal=KILL',a.artifactContainer.id])
 await run('docker',['stop',a.dataset.containerId]);await manager.recover(a.instanceId)
 a=await manager.select(a.instanceId);assert.deepEqual(await rowSnapshot(a.dataset),before);await http(a,'/api/starter/tenants/alpha/projects',{token:reader,expected:403})
 checks.push({id:'PV07',status:'passed',event:'owned process crash and owned PG stop/restart; no rebootstrap'})
 // Free the second slot for an independent full restore target.
 await manager.closeRun(b.instanceId,b.allocationId)
 const backup=await backupDataset(a.dataset,join(root,'synthetic-backup.dump'));await write(join(root,'backup-manifest.json'),backup)
 const restored=await manager.prepareRun(a.build,'none',{worktree:worktrees[1],clean:true,build:a.build,restoreBackup:backup});allocated.push(restored)
 assert.notEqual(restored.dataset.containerId,a.dataset.containerId);assert.notEqual(restored.dataset.datasetId,a.dataset.datasetId)
 await fs.copyFile(datasetPrivate(a.dataset,'personas.json'),datasetPrivate(restored.dataset,'personas.json'))
 const restoredToken=await login(restored,'alice'),restoredReader=await login(restored,'reader')
 await http(restored,'/api/starter/tenants/alpha/projects/'+record.id,{token:restoredToken})
 assert.deepEqual(await http(restored,'/api/starter/tenants/alpha/attachments/'+attachment.id+'/content',{token:restoredToken}),bytes)
 await http(restored,'/api/starter/tenants/alpha/projects',{token:restoredReader,expected:403})
 checks.push({id:'E2E07',status:'passed',backupSHA256:backup.sha256,sourceDataset:a.dataset.datasetId,targetDataset:restored.dataset.datasetId,rows:backup.rows})
 checks.push(await failureRetentionControl(manager,await manager.select(a.instanceId),build,restored))
 await manager.closeRun(restored.instanceId,restored.allocationId)
 await manager.stop(a.instanceId);await run('git',['worktree','remove','--force',worktrees[0]]);await manager.recover(a.instanceId)
 checks.push({id:'PV07-deleted-worktree',status:'passed'})
 // Explicit reset allocates and retains; it cannot regrant/reseed the old Dataset.
 a=await manager.select(a.instanceId);const oldDataset=a.dataset,oldPassword=oldDataset.passwords.app
 const reset=await manager.resetPlan(a.instanceId,'roles-basic');await assert.rejects(manager.reset(a.instanceId,'roles-basic','wrong-plan'),/exact reviewed plan/)
 a=await manager.reset(a.instanceId,'roles-basic',reset.planSHA256)
 assert.equal(a.origins.local,origin);assert.notEqual(a.dataset.datasetId,oldDataset.datasetId);assert.notEqual(a.dataset.passwords.app,oldPassword)
 await http(a,'/api/starter/me',{token,expected:401});assert.deepEqual(await rowSnapshot(oldDataset),before)
 const newReader=await login(a,'reader');await http(a,'/api/starter/tenants/alpha/projects',{token:newReader})
 await assert.rejects(manager.purgeDataset(a.instanceId,oldDataset.datasetId,'foreign-allocation'),/exact allocation/)
 await assert.rejects(destroyDataset({...oldDataset,objectIdentity:'foreign OIDs'}),/OID mismatch/)
 checks.push({id:'PV06-reset-ownership',status:'passed',oldDatasetId:oldDataset.datasetId,newDatasetId:a.dataset.datasetId,resetPlanSHA256:reset.planSHA256,negativeOIDCleanup:'refused'})
 // Real stale metadata must never make TTL cleanup signal a live runtime.
 const live=await manager.select(a.instanceId),stale={...live,state:'stopped',updatedAt:'2000-01-01T00:00:00.000Z'}
 await write(join(live.root,'private/control.json'),stale);assert.equal((await manager.gc({dryRun:true})).some(item=>item.instanceId===a.instanceId),false);await manager.gc({dryRun:false})
 await probe(a.origins.local,live,live.build);await manager.save(live)
 await manager.purgeDataset(a.instanceId,oldDataset.datasetId,a.allocationId)
 checks.push({id:'PV08/PV10',status:'passed',liveTTL:'never collected',retiredDataset:'exact explicit purge'})
 result.status='passed'
}catch(e){result.error=e.message;await fs.writeFile(join(root,'failure.log'),String(e.cause||e.stack),{mode:0o600});throw e}
finally{
 const cleanup=[]
 if(browserCompletion){await write(join(root,'preview-ui/continue.json'),{newBuildId:'failed-control'});await browserCompletion}
 await fs.rm(join(root,'preview-ui/config.json'),{force:true})
 if(browserSource)try{await withCleanup(()=>releaseBrowserSource(manager,browserSource))}catch(e){cleanup.push({browserSource:browserSource.id,error:e.message})}
 const candidates=(await manager.status()).filter(d=>worktrees.includes(d.worktree)&&d.mode==='test'&&d.state!=='destroyed')
 for(const d of candidates){try{await manager.closeRun(d.instanceId,d.allocationId)}catch(e){cleanup.push({instanceId:d.instanceId,error:e.message})}}
 for(const worktree of worktrees){try{if(await fs.lstat(worktree).then(()=>true,error=>{if(error.code==='ENOENT')return false;throw error}))await run('git',['worktree','remove','--force',worktree])}catch(error){cleanup.push({worktree,error:error.message})}}
 result.cleanup={status:cleanup.length?'failed':'success',errors:cleanup};await write(join(root,'result.json'),result)
 console.log(JSON.stringify({status:result.status,cleanup:result.cleanup.status,evidence:root}));if(result.status!=='passed'||cleanup.length)process.exitCode=1
}

}
