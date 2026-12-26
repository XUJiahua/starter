#!/usr/bin/env node
// Real offline transitions on one dedicated PG Dataset; private committed variants, no foundation SQL edits.
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {parseArgs} from 'node:util'
import {createServer} from 'node:net'
import {Environment} from './runtime-env/environment.mjs'
import {loadArtifact} from './runtime-env/artifact.mjs'
import {build as buildArtifact} from './runtime-env/build.mjs'
import {checkoutSource,fingerprint} from './runtime-env/source.mjs'
import {rowSnapshot} from './runtime-env/recovery.mjs'
import {migrationPlan,migrateDataset} from './runtime-env/migration.mjs'
import {datasetPrivate} from './runtime-env/state.mjs'
import {inspectOwned} from './runtime-env/containers.mjs'
import {json,write,run,uuid,hash,withCleanup,installCancellation} from './runtime-env/core.mjs'
installCancellation()
const {values}=parseArgs({options:{artifact:{type:'string'}}}),base=await loadArtifact(values.artifact),manager=new Environment();await manager.init()
const runId=uuid(),root=join(manager.root,'migration-controls',runId);await fs.mkdir(root,{recursive:true,mode:0o700})
const worktrees=[],checks=[],variants=[],result={format:'starter-preview-migrations/v1',runId,source:base.source,buildId:base.buildId,artifactSHA256:base.artifactSHA256,managerSource:{commit:(await run('git',['rev-parse','HEAD'])).toString().trim(),...await fingerprint(process.cwd())},status:'failed',checks,variants}
let d,switching
async function checkout(commit,source){const path=join(root,'source-'+uuid());await checkoutSource(process.cwd(),path,commit,source);worktrees.push(path);return path}
async function variant(parent,name,edit){
 const path=await checkout(parent),before=(await run('git',['rev-parse','HEAD'],{cwd:path})).toString().trim();await edit(path)
 await run('git',['add','.'],{cwd:path});const diff=await run('git',['diff','--cached','--binary'],{cwd:path});await fs.writeFile(join(root,name+'.patch'),diff,{mode:0o600})
 await run('git',['add','.'],{cwd:path});await run('git',['-c','core.hooksPath=/dev/null','-c','user.name=Preview fixture','-c','user.email=preview@example.invalid','commit','-m','fixture: '+name],{cwd:path})
 const commit=(await run('git',['rev-parse','HEAD'],{cwd:path})).toString().trim(),artifact=await buildArtifact(manager.root,path,join(d.root,'builds'),{clean:true})
 variants.push({name,parent:before,commit,sourceHash:artifact.source.sourceHash,buildId:artifact.buildId,artifactSHA256:artifact.artifactSHA256,patchSHA256:hash(diff)})
 return artifact
}
async function expectedFailure(name,operation,pattern){
 try{await operation();assert.fail('required refusal unexpectedly succeeded')}catch(error){assert.match(error.message,pattern);await write(join(root,name+'-'+uuid()+'.json'),{status:'environment-failed',expectedControl:true,error:error.message,instanceId:d.instanceId,datasetId:d.dataset.datasetId,activeBuildId:(await manager.select(d.instanceId)).activeBuildId});return error}
}
async function http(path,{token,method='GET',data,status=200}={}){const response=await fetch(d.origins.local+path,{method,headers:{...(token?{'x-token':token}:{}),...(data?{'Content-Type':'application/json'}:{})},...(data?{body:JSON.stringify(data)}:{})});assert.equal(response.status,status,path);return response.headers.get('content-type')?.includes('json')?response.json():null}
async function sourcePatch(path,file,change){const full=join(path,file),before=await fs.readFile(full,'utf8'),after=change(before);assert.notEqual(after,before,'variant anchor changed');await fs.writeFile(full,after)}
async function appendMigration(path){const directory=join(path,'server/internal/starter/migrate/sql'),names=(await fs.readdir(directory)).filter(name=>/^\d{4}_/.test(name));const sequence=Math.max(...names.map(name=>Number(name.slice(0,4))))+1;await fs.writeFile(join(directory,String(sequence).padStart(4,'0')+'_preview_control.sql'),'-- Private acceptance variant with no business schema change.\nSELECT 1;\n')}
try{
 const initial=await checkout(base.source.commit,base.source);d=await manager.prepareRun(base,'roles-basic',{worktree:initial,clean:true,build:base,runId});await fs.mkdir(join(d.root,'builds'),{recursive:true,mode:0o700})
 const personas=await json(datasetPrivate(d.dataset,'personas.json')),login=async name=>(await http('/api/base/login',{method:'POST',data:{username:personas.usernames[name],password:personas.password}})).data.token
 const alice=await login('alice'),reader=await login('reader'),operator=await login('operator'),project=(await http('/api/starter/tenants/alpha/projects',{method:'POST',token:alice,data:{title:'Offline continuity'}})).data
 const path='/api/starter/tenants/alpha'
 await http(path+'/members',{token:operator,status:403})
 const me=(await http('/api/starter/me',{token:operator})).data,tenant=(await http('/api/starter/platform/tenants/alpha',{token:operator})).data
 await http('/api/starter/platform/tenants/alpha/owners',{method:'POST',token:operator,data:{accountId:me.account.id,tenantVersion:tenant.version,reason:'explicit migration revocation operator entry'}})
 const member=(await http(path+'/members',{token:operator})).data.find(row=>row.accountId===personas.subjects.reader.slice(4));assert.ok(member)
 await http(path+'/members/'+member.id+'/assignments',{method:'PUT',token:operator,data:{roleIds:[],memberVersion:member.version,assignmentVersion:member.assignmentVersion,reason:'explicit reader revocation continuity control'}})
 await http(path+'/projects',{token:reader,status:403})
 const before=await rowSnapshot(d.dataset),originalDataset=d.dataset.datasetId,origin=d.origins.local
 const fixture=await variant(base.source.commit,'fixture-change',path=>sourcePatch(path,'scripts/e2e-fixture.py',text=>text+'\n# Explicit compatibility-review control.\n'))
 await expectedFailure('fixture-refusal',()=>manager.refresh(d.instanceId,{build:fixture}),/needs-fixture-action/);await manager.probe(d)
 const fixtureReview=await manager.fixturePlan(d.instanceId);await expectedFailure('fixture-plan-refusal',()=>manager.acceptFixture(d.instanceId,'wrong'),/exact reviewed plan/)
 await manager.acceptFixture(d.instanceId,fixtureReview.planSHA256);assert.deepEqual(await rowSnapshot(d.dataset),before)
 d=await manager.refresh(d.instanceId,{build:fixture});assert.deepEqual(await rowSnapshot(d.dataset),before);await http('/api/starter/tenants/alpha/projects',{token:reader,status:403})
 checks.push({id:'PV06-fixture',status:'passed',fixturePlanSHA256:fixtureReview.planSHA256,oldRows:'identical; no seed/grants/password replay',activeBuildId:d.activeBuildId})
 const schema=await variant(fixture.source.commit,'schema-append',appendMigration)
 await expectedFailure('schema-refusal',()=>manager.refresh(d.instanceId,{build:schema}),/needs-migration/);await manager.probe(d);assert.deepEqual(await rowSnapshot(d.dataset),before)
 const review=await manager.migrationPlan(d.instanceId);await expectedFailure('migration-plan-refusal',()=>manager.migrate(d.instanceId,'wrong'),/exact reviewed plan/)
 d=await manager.migrate(d.instanceId,review.planSHA256);const after=await rowSnapshot(d.dataset)
 for(const [table,digest] of Object.entries(before))if(table!=='starter_v2_schema_migrations')assert.equal(after[table],digest,table)
 assert.equal(d.dataset.datasetId,originalDataset);assert.equal(d.origins.local,origin);await http('/api/starter/tenants/alpha/projects/'+project.id,{token:alice});await http('/api/starter/tenants/alpha/projects',{token:reader,status:403})
 await expectedFailure('old-ledger-refusal',()=>manager.refresh(d.instanceId,{build:fixture}),/needs-migration/);await manager.probe(d)
 checks.push({id:'PV06-schema',status:'passed',migrationPlanSHA256:review.planSHA256,currentBuildId:d.build.buildId,oldLedgerBinary:'refused',nonLedgerRows:'identical'})
 const bad=await variant(schema.source.commit,'bad-runtime',path=>sourcePatch(path,'server/cmd/starterd/config.go',text=>text.replace('Modules: []string{"workorders"}','Modules: []string{"workorders", "missingcontrol"}')))
 await expectedFailure('safe-startup-failure',()=>manager.refresh(d.instanceId,{build:bad}),/owned starterd container exited/)
 d=await manager.select(d.instanceId);assert.equal(d.state,'ready');assert.equal(d.activeBuildId,schema.buildId);await manager.probe(d);assert.ok(d.runtimeLogEvidence.some(log=>log.buildId===bad.buildId&&log.exitCode!==null&&log.exitCode!==0))
 checks.push({id:'PV06-safe-rollback',status:'passed',failedBuildId:bad.buildId,actualNonzeroExit:true,restoredBuildId:d.activeBuildId})
 const delayed=await variant(schema.source.commit,'delayed-startup-failure',path=>sourcePatch(path,'server/cmd/starterd/main.go',text=>text.replace('gin.SetMode(gin.ReleaseMode)','time.Sleep(15*time.Second)\nreturn fmt.Errorf("owned negative startup control")\ngin.SetMode(gin.ReleaseMode)')))
 const advance=await variant(schema.source.commit,'concurrent-offline-advance',appendMigration)
 let settled=false;switching=manager.refresh(d.instanceId,{build:delayed}).then(()=>({unexpected:true}),error=>({error})).finally(()=>{settled=true})
 let starting
 for(let n=0;n<200;n++){const observed=await manager.select(d.instanceId);if(observed.artifactContainer?.id&&observed.artifactContainer.buildId===delayed.buildId&&(await inspectOwned(observed.artifactContainer)).State.Running){starting=observed;break}if(settled)break;await new Promise(resolve=>setTimeout(resolve,50))}
 assert.ok(starting&&!settled,'actual candidate must be running before explicit offline advance')
 await new Promise((yes,no)=>{const listener=createServer();listener.once('error',no);listener.listen(d.slot,'127.0.0.1',()=>listener.close(yes))})
 const directPlan=await migrationPlan({...starting,pendingBuild:advance},advance.buildId)
 await migrateDataset(starting,advance,directPlan.planSHA256)
 const outcome=await switching;assert.ok(outcome.error&&!outcome.unexpected)
 d=await manager.select(d.instanceId);assert.equal(d.state,'recovery-required');assert.equal(d.activeBuildId,null);assert.equal(d.artifactContainer,null)
 const failedRows=await rowSnapshot(starting.dataset);for(const [table,digest] of Object.entries(after))if(table!=='starter_v2_schema_migrations')assert.equal(failedRows[table],digest,table)
 await write(join(root,'unsafe-startup-attempt-'+uuid()+'.json'),{status:'environment-failed',expectedControl:true,error:outcome.error.message,source:delayed.source,buildId:delayed.buildId,artifactSHA256:delayed.artifactSHA256,datasetId:d.dataset.datasetId,offlineAdvancePlanSHA256:directPlan.planSHA256,oldBinary:'not restarted',actualLedger:advance.manifest.migrations})
 const repair=await manager.migrationPlan(d.instanceId,advance.buildId);d=await manager.migrate(d.instanceId,repair.planSHA256,advance.buildId);await manager.probe(d);await http('/api/starter/tenants/alpha/projects',{token:reader,status:403})
 checks.push({id:'PV06-unsafe-rollback',status:'passed',actualOfflineAdvance:true,failedBuildId:delayed.buildId,oldBinary:'refused against advanced ledger',explicitRecoveryPlanSHA256:repair.planSHA256,recoveredBuildId:d.activeBuildId})
 const retention=await manager.gc({dryRun:true});assert.ok(retention.some(item=>item.buildId===fixture.buildId),'old successful local fixture payload eligible outside current/previous')
 assert.equal(retention.some(item=>[d.build.buildId,d.previousBuild?.buildId,bad.buildId,delayed.buildId].includes(item.buildId)),false)
 const collected=await manager.gc({dryRun:false});assert.ok(collected.some(item=>item.buildId===fixture.buildId&&item.status==='collected'));await manager.probe(d)
 assert.equal((await fs.stat(join(fixture.directory,'state.json'))).isFile(),true);await assert.rejects(fs.stat(join(fixture.directory,'release')))
 checks.push({id:'PV08-build-retention',status:'passed',collected:collected.filter(item=>item.kind==='build-payload'),protected:'current/previous and recent actual failed runtime payloads',liveInstance:'ready'})
 result.status='passed'
}catch(error){result.error=error.message;await fs.writeFile(join(root,'failure.log'),String(error.cause||error.stack),{mode:0o600})}
finally{
 if(switching)await switching
 const errors=[];await withCleanup(async()=>{for(const item of (await manager.status()).filter(item=>item.mode==='test'&&item.runId===runId))try{await manager.closeRun(item.instanceId,item.allocationId)}catch(error){errors.push({instanceId:item.instanceId,error:error.message,evidence:error.cleanupEvidencePath||null})}for(const path of worktrees)try{await run('git',['worktree','remove','--force',path])}catch(error){errors.push({worktree:path,error:error.message})}})
 result.cleanup={status:errors.length?'failed':'success',errors};await write(join(root,'result.json'),result);console.log(JSON.stringify({status:result.status,cleanup:result.cleanup.status,evidence:root}));process.exitCode=result.status==='passed'&&!errors.length?0:1
}
