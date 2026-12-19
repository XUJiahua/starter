import {encryptionKeyBytes} from './identity-contract.mjs'
import {collectBuilds} from './retention.mjs'
import {startTunnel,probeTunnel,stopTunnel,destroyTunnel,recoverTunnel} from './tunnel-environment.mjs'
import {retirementGuard,readRetirementJournal,retirementSummary,retireStopTunnel} from './tunnel-retirement.mjs'
import {refreshTunnel,smokeTunnel,tunnelRoutes,retainedTunnel} from './tunnel-lifecycle.mjs'
import {recordRuntimeFailure} from './runtime-failure.mjs'
import {suites} from './suites.mjs'
import {isTunnelSuite,tunnelProfile} from './tunnel-profile.mjs'
import {startDocumented,probeDocumented} from './documented-dev.mjs'
import {inspectOwned,removeOwned} from './containers.mjs'
import {prepareTLS,resumeTLS,probeTLS,stopTLS,configureDatasetTLS,provisionTLSIdentity,writeTLSIdentity} from './tls.mjs'
import {ensureImage,launchArtifact,artifactAlive,retireArtifact} from './artifact-process.mjs'
import {fixturePlan,resetPlan,candidateBuild} from './fixture-action.mjs'
import {saveState,publicState,datasetBrief,saveDataset,datasetPrivate} from './state.mjs'
import * as fs from 'node:fs/promises'
import { join, resolve, isAbsolute } from 'node:path'
import { spawn } from 'node:child_process'
import { createServer } from 'node:net'
import { randomBytes } from 'node:crypto'
import { home, privateRoot, lock, run, json, write, uuid, exists, fail, identity, alive, stopProcess, buildHome, withCleanup, throwIfCancelled, hash } from './core.mjs'
import { restoreDataset,rowSnapshot } from './recovery.mjs'
import { loadArtifact,releasePath } from './artifact.mjs'
import { migrationPlan, migrateDataset } from './migration.mjs'
import { build, resumeBuild, budget, stateBudget } from './build.mjs'
import { fingerprint } from './source.mjs'
import { createDataset, checkDataset, destroyDataset, reconcileDataset,prepareDatasetDestruction } from './dataset.mjs'
import { destroyDevIdP,stopIdP,configureOwnedProvider } from './idp.mjs'
import { startDev, probeDev } from './dev-fixture.mjs'
import { probe } from './probe.mjs'
import {assertTunnelCertificateValidityHours} from './tunnel-materials.mjs'

async function portFree(port) {
 await new Promise((yes,no)=> {const s=createServer();s.once('error',()=>no(new Error('occupied port; no service reused')));s.listen(port,'127.0.0.1',()=>s.close(yes))})
}
export class Environment {
 constructor(root=home()){if(!isAbsolute(root))fail('preview home must be absolute');this.root=resolve(root)}
 async cleanupOperation(id,fn){return withCleanup(async()=>{
  try{return await this.operation(id,fn)}catch(error){
   const file=join(this.root,'cleanup-failures',uuid()+'.log'),raw=String(error.cause||error.stack)
   await fs.mkdir(join(this.root,'cleanup-failures'),{recursive:true,mode:0o700});await fs.writeFile(file,raw,{mode:0o600,flag:'wx'})
   await write(file+'.json',{format:'starter-cleanup-failure/v1',status:'cleanup-failed',instanceId:id,error:error.message,rawLog:file,sha256:hash(raw)});error.cleanupEvidencePath=file;throw error
  }
 })}
 async registryLock(fn){return lock(join(this.root,'registry.lock'),fn,{waitSeconds:30})}
 async init(){
  if(!await exists(this.root))fail('private persistent state not configured; provision owned0700 state and a separate capped build mount as documented; manager never creates host roots or mounts')
  await privateRoot(this.root)
  await this.registryLock(async()=>{
   const file=join(this.root,'registry.json')
   if(!await exists(file))await write(file,{format:'starter-registry/v1',managerId:uuid(),task:process.env.STARTER_PREVIEW_TASK||'starter-preview',slots:[31601,31602],instances:[]})
  })
 }
 async registry(){const r=await json(join(this.root,'registry.json')),id=/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/;if(r.format!=='starter-registry/v1'||!id.test(r.managerId)||!Array.isArray(r.slots)||r.slots.length<1||r.slots.length>4||new Set(r.slots).size!==r.slots.length||r.slots.some(p=>!Number.isInteger(p)||p<1025||p>65535)||!Array.isArray(r.instances)||r.instances.some(d=>!id.test(d.instanceId)||!id.test(d.allocationId)||typeof d.worktree!=='string')||new Set(r.instances.map(d=>d.instanceId)).size!==r.instances.length)fail('invalid registry format or ownership inventory');return r}
 async save(d){await saveState(d)}
 async select(instance,worktree=process.cwd()) {
  const r=await this.registry(), matches=r.instances.filter(d=>instance?d.instanceId===instance:d.worktree===resolve(worktree)&&!d.destroyed)
  if(matches.length!==1)fail('instance selector must resolve exactly one allocation')
  const instanceRoot=join(this.root,'instances',matches[0].instanceId),control=join(instanceRoot,'private/control.json');let d;if(await exists(control)){if(await fs.realpath(join(instanceRoot,'private'))!==join(instanceRoot,'private'))fail('private state symlink refused');d=await json(control)}else d=await json(join(instanceRoot,'environment.json'));if(d.instanceId!==matches[0].instanceId||d.root!==join(this.root,'instances',d.instanceId)||d.managerId!==r.managerId||d.allocationId!==matches[0].allocationId)fail('descriptor ownership mismatch');await privateRoot(d.root);return d
 }
 async operation(id,fn){if(!/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(id))fail('invalid instance UUID');return lock(join(this.root,'locks',id+'.lock'),async()=>fn(await this.select(id)))}
 async retireStop(id,allocation,operation=null,deps={}){
  return this.operation(id,async d=>{
   if(!allocation||d.allocationId!==allocation)fail('retire-stop requires exact owned allocation')
   return retireStopTunnel(this,d,{operation,deps})
  })
 }
 async up(request){
  if(request&&Object.hasOwn(request,'certificateValidityHours')){
   if(request.certificateValidityHours===undefined)fail('certificate validity hours must be a strict integer between 1 and 168')
   assertTunnelCertificateValidityHours(request.certificateValidityHours)
   if(request.targetKind!=='tunnel-topology'&&!isTunnelSuite(request.suite))fail('certificate validity option requires a tunnel preview allocation')
  }
  if(request.fixture==='tunnel-restore'&&(request.mode!=='test'||request.prepareOnly!==true||!request.build||(request.targetKind!==undefined&&request.targetKind!=='artifact')||request.tls||request.reuseDataset||request.restoreBackup))fail('recovery fixture requires a supplied artifact and isolated prepare-only test Dataset')
  if((request.fixture==='readme'||request.targetKind==='readme-dev')&&(request.fixture!=='readme'||request.targetKind!=='readme-dev'))fail('README replay requires its explicit readme fixture')
  if((request.fixture?.startsWith('dev:')||request.targetKind==='dev-fixture')&&(request.fixture!=='dev:'+request.suite||request.targetKind!=='dev-fixture'||suites[request.suite]?.kind!=='dev-fixture'))fail('explicit suite-owned development fixture required')
  if(request.reuseDataset&&!request.replicaProof)fail('Dataset sharing is restricted to a verified replica test operation')
  if(request.build){const checked=await loadArtifact(releasePath(request.build,'manifest.json'),{allowDirty:request.mode!=='test'});if(checked.buildId!==request.build.buildId||checked.artifactSHA256!==request.build.artifactSHA256)fail('supplied build identity mismatch');request={...request,build:{...request.build,...checked}}}
  if(request.restoreBackup&&request.mode!=='test')fail('restore requires explicit isolated test allocation')
  await this.init()
  const worktree=await fs.realpath(request.worktree||process.cwd())
  const common=await fs.realpath(resolve(worktree,(await run('git',['rev-parse','--git-common-dir'],{cwd:worktree})).toString().trim()))
  const git=await fs.realpath(resolve(worktree,(await run('git',['rev-parse','--git-dir'],{cwd:worktree})).toString().trim()))
  if(common===git)fail('main checkout refused; use isolated linked worktree')
  let descriptor=await this.registryLock(async()=>{
   const r=await this.registry(), prior=request.mode==='test'?null:r.instances.find(d=>d.worktree===worktree&&!d.destroyed&&d.mode!=='test')
   if(prior)return json(join(this.root,'instances',prior.instanceId,'environment.json'))
   const tunnel=isTunnelSuite(request.suite)&&request.fixture===tunnelProfile(request.suite).fixture&&request.targetKind==='tunnel-topology'&&['test','preview'].includes(request.mode)
   if(!tunnel&&!(request.mode==='test'?['roles-basic','none','embedded-delivery','oidc-strict','readme','tunnel-restore'].includes(request.fixture)||request.fixture==='dev:'+request.suite&&suites[request.suite]?.kind==='dev-fixture'||/^module:[a-z][a-z0-9]{1,30}$/.test(request.fixture||''):['roles-basic','none'].includes(request.fixture)))fail('new up requires explicit --fixture roles-basic|none or finite tunnel allocation')
   const used=r.instances.filter(d=>!d.destroyed).map(d=>d.slot)
   const port=request.slot?Number(request.slot):r.slots.find(p=>!used.includes(p))
   if(!r.slots.includes(port)||used.includes(port))fail('unknown or full slot')
   await portFree(port)
   await budget(buildHome());await privateRoot(buildHome());await stateBudget(this.root)
   const instanceId=uuid(),root=join(this.root,'instances',instanceId)
   await fs.mkdir(root,{recursive:true,mode:0o700})
   if(request.build)await loadArtifact(releasePath(request.build,'manifest.json'),{allowDirty:request.mode!=='test'})
   const d={...(request.build?{build:request.build}:{}),format:'starter-environment/v1',instanceId,allocationId:uuid(),managerId:r.managerId,task:r.task||'starter-preview',root,worktree,slot:port,mode:request.mode||'preview',targetKind:'artifact',runId:request.runId||null,state:'allocated',fixture:request.fixture,origins:{local:`http://127.0.0.1:${port}`,public:null},readiness:{local:'not-ready',public:'not-configured'},activeBuildId:null}
   await this.save(d);r.instances.push({instanceId,allocationId:d.allocationId,worktree,slot:port,mode:d.mode});await write(join(this.root,'registry.json'),r)
   return d
  })
  return this.operation(descriptor.instanceId,async d=>{
   await retirementGuard(d)
   if(d.cleanupJournal)fail('allocation cleanup is pending; finish exact destroy before any up')
   if(request&&Object.hasOwn(request,'certificateValidityHours')&&d.tunnel)fail('certificate validity is creation-only; existing allocation unchanged')
   if(d.state!=='allocated'&&request.tls!==undefined&&Boolean(request.tls)!==Boolean(d.tls))fail('existing TLS shape differs; up never silently changes identity configuration')
   if(d.state!=='allocated'&&request.build&&d.build&&(request.build.buildId!==d.build.buildId||request.build.artifactSHA256!==d.build.artifactSHA256))fail('existing Build differs; use explicit refresh')
   if(request.fixture&&request.fixture!==d.fixture)fail('needs-fixture-action: existing Dataset is never implicitly reset')
   if(d.targetKind==='tunnel-topology'&&d.state==='stopped')fail('stopped tunnel requires explicit recover; up never reseeds')
   if(d.state==='ready'){if(d.targetKind==='tunnel-topology'){await probeTunnel(this,d);return d}if(d.targetKind==='readme-dev'){await probeDocumented(d);return d}if(d.targetKind==='dev-fixture'){await probeDev(d);return d}if(!await artifactAlive(d))fail('registered artifact process is gone; recover explicitly');await this.probe(d,d.build);return d}
   if(d.state!=='allocated'&&d.state!=='stopped')fail('failed/interrupted allocation requires explicit diagnosis; no implicit reset')
   try {
    if(request.targetKind==='tunnel-topology')return await startTunnel(this,d,request)
    if(request.targetKind==='readme-dev')return await startDocumented(this,d,request)
    if(request.targetKind==='dev-fixture')return await startDev(this,d,request)
    if(request.build&&!d.build){d.build=request.build;await this.save(d)}
    if(!d.build){d.state='building';await this.save(d);await fs.mkdir(join(d.root,'builds'),{recursive:true,mode:0o700});d.build=await build(this.root,worktree,join(d.root,'builds'),request)}
    if(request.reuseDataset){d.datasetOwner=request.datasetOwner;await this.save(d)}
    if(!d.dataset){d.state='preparing';await this.save(d);d.dataset=request.reuseDataset||await createDataset(d,d.build,d.fixture,{empty:Boolean(request.restoreBackup)});if(request.restoreBackup)await restoreDataset(d.dataset,d.build,request.restoreBackup);await this.save(d)}
    await checkDataset(d.dataset,d.build)
    if(request.tls&&!d.tls)await prepareTLS(this,d)
    if(request.reuseDataset){d.datasetOwner=request.datasetOwner;await write(join(d.root,'private/runtime-env.json'),request.replicaEnvironment);await this.save(d)}
    if(request.prepareOnly){d.state='stopped';await this.save(d);return d}
    await this.start(d,d.build)
    return d
   }catch(e){d.state='failed';d.error=e.message;await fs.writeFile(join(d.root,'failure-'+uuid()+'.log'),String(e.cause||e.stack),{mode:0o600});await this.save(d);e.instanceId=d.instanceId;e.allocationId=d.allocationId;throw e}
  })
 }
 async start(d,b){
  if(d.targetKind==='tunnel-topology')fail('finite tunnel lifecycle required; generic start never seeds or replaces it')
  if(d.fixture==='tunnel-restore')fail('recovery fixture is Dataset-only; application start refused')
  throwIfCancelled();await portFree(d.slot)
  const privateDir=join(d.root,'private');await fs.mkdir(privateDir,{recursive:true,mode:0o700})
  const file=join(privateDir,'runtime-env.json')
  let env
  if(await exists(file))env=await json(file)
  else {
   env={STARTER_LISTEN:`127.0.0.1:${d.slot}`,STARTER_PUBLIC_URL:d.origins.local,STARTER_LOOPBACK_TEST:'1',STARTER_DATABASE_DSN:d.dataset.appDSN,STARTER_OBSERVE_TOKEN:randomBytes(32).toString('hex'),STARTER_PREVIEW_INSTANCE:d.instanceId}
   if(d.tls){delete env.STARTER_LOOPBACK_TEST;env.SSL_CERT_FILE='/tls/ca.crt';if(d.idp){env.STARTER_AUTH_MODE='mixed';env.STARTER_SESSION_KEY=randomBytes(encryptionKeyBytes).toString('base64');env.STARTER_PROVIDER_SECRET_KEY=randomBytes(encryptionKeyBytes).toString('base64');env.STARTER_OIDC_CONFIG='/tls/oidc.json'}}
   await write(file,env)
  }
  if(d.tls)await resumeTLS(this,d)
  const image=await ensureImage(this,d,b)
  d.state='starting';d.privateEnvironmentFile=file;await this.save(d)
  let launchPhase='launch'
  try {
   await launchArtifact(this,d,b,env,image)
   launchPhase='probe'
   for(let n=0;n<120;n++){
    throwIfCancelled()
    if(!await artifactAlive(d))fail('owned starterd container exited; private runtime log retained')
    try{await this.probe(d,b);if(d.idp&&!d.idp.providerId){const personas=await json(datasetPrivate(d.dataset,'personas.json'));await configureOwnedProvider(d,{username:personas.usernames.operator,password:personas.password})}d.activeBuildId=b.buildId;d.state='ready';d.readiness.local='ready';d.source={commit:b.source.commit,sourceHash:b.source.sourceHash,dirty:b.source.dirty};await this.save(d);return}catch(e){if(n===119)throw e}
    await new Promise(r=>setTimeout(r,250))
   }
  }catch(e){await withCleanup(async()=>{try{await recordRuntimeFailure(this,d,b,{phase:launchPhase,error:e})}finally{await retireArtifact(this,d)}});throw e}
 }
 async probe(d,b=d.build){if(d.targetKind==='readme-dev')return probeDocumented(d);return d.tls?probeTLS(d,b):probe(d.origins.local,d,b)}
 async recover(id,buildId,expectedOperation){return this.operation(id,async d=>{
  await retirementGuard(d)
  if(d.cleanupJournal)fail('cleanup is pending; finish exact destroy, never rebootstrap')
  if(d.resetJournal&&['stopping','creating','starting'].includes(d.resetJournal.stage))fail('interrupted reset requires reset-recover with exact original plan SHA; no implicit Dataset selection')
  if(d.targetKind==='tunnel-topology'){await recoverTunnel(this,d,buildId,expectedOperation);await probeTunnel(this,d);d.readiness.local='ready';await this.save(d);return d}
  if(d.targetKind!=='artifact'||d.state==='destroyed')fail('recover requires an owned artifact allocation')
  if(await artifactAlive(d))fail('live owned artifact requires explicit stop before recovery')
  if(d.artifactContainer)await retireArtifact(this,d)
  d.process=null
  try {
   if(d.build&&(!buildId||buildId===d.build.buildId))d.build={...d.build,...await loadArtifact(releasePath(d.build,'manifest.json'),{allowDirty:true})}
   else {if(!buildId)fail('interrupted build requires explicit build UUID');d.build=await resumeBuild(this.root,join(d.root,'builds',buildId),buildId)}
   if(d.dataset){await reconcileDataset(d.dataset);const file=join(d.root,'private/runtime-env.json');if(await exists(file)){const runtime=await json(file);runtime.STARTER_DATABASE_DSN=d.dataset.appDSN;await write(file,runtime)}}
   else d.dataset=await createDataset(d,d.build,d.fixture)
   await checkDataset(d.dataset,d.build);await this.start(d,d.build);return d
  }catch(e){d.state='recovery-required';d.error=e.message;await this.save(d);throw e}
 })}
 async prepareReplica(id,worktree){return this.operation(id,async owner=>{
  await retirementGuard(owner)
  if(owner.tls)fail('replica control is the finite local-session delivery test; TLS identities are not shared')
  if(owner.mode!=='test'||owner.datasetOwner||owner.state!=='ready'||!owner.runId)fail('replica requires a live primary in an explicit isolated test run')
  await checkDataset(owner.dataset,owner.build);const runtime=await json(owner.privateEnvironmentFile)
  const replica=await this.up({worktree,mode:'test',runId:owner.runId,fixture:owner.fixture,build:owner.build,reuseDataset:owner.dataset,datasetOwner:{instanceId:owner.instanceId,allocationId:owner.allocationId,datasetId:owner.dataset.datasetId},replicaProof:true,replicaEnvironment:runtime,prepareOnly:true})
  const environment=await json(join(replica.root,'private/runtime-env.json'));environment.STARTER_LISTEN='127.0.0.1:'+replica.slot;environment.STARTER_PREVIEW_INSTANCE=replica.instanceId;await write(join(replica.root,'private/runtime-env.json'),environment)
  return this.recover(replica.instanceId)
 })}
 async noDatasetLeases(d){
  if(d.datasetOwner)fail('offline Dataset action requires its primary allocation')
  for(const entry of (await this.registry()).instances.filter(item=>!item.destroyed&&item.instanceId!==d.instanceId)){const other=await this.select(entry.instanceId);if(other.datasetOwner?.instanceId===d.instanceId&&other.datasetOwner.allocationId===d.allocationId)fail('close test replica leases before an offline Dataset action')}
 }
 async fixturePlan(id){return this.operation(id,async d=>{const {plan,planSHA256}=await fixturePlan(d);return {plan,planSHA256}})}
 async acceptFixture(id,expected){return this.operation(id,async d=>{
  await retirementGuard(d)
  if(d.cleanupJournal)fail('cleanup in progress')
  await this.noDatasetLeases(d)
  const {plan,planSHA256}=await fixturePlan(d);if(expected!==planSHA256)fail('fixture compatibility requires exact reviewed plan SHA256')
  d.dataset.compatibleFixtureHashes=[...new Set([d.dataset.fixtureCodeSHA256,...(d.dataset.compatibleFixtureHashes||[]),plan.toCodeSHA256])];d.dataset.fixtureCompatibilityPlanSHA256=planSHA256
  await saveDataset(d.dataset);await this.save(d);return d
 })}
 async resetPlan(id,fixture,buildId){return this.operation(id,async d=>{if(d.targetKind==='tunnel-topology')fail('tunnel identity reset requires a new allocation');await this.noDatasetLeases(d);const {plan,planSHA256}=await resetPlan(d,fixture,buildId);return {plan,planSHA256}})}
 async reset(id,fixture,expected,buildId){return this.operation(id,async d=>{
  await retirementGuard(d)
  if(d.targetKind==='tunnel-topology')fail('tunnel identity reset requires a new allocation')
  await this.noDatasetLeases(d)
  const {plan,planSHA256,candidate}=await resetPlan(d,fixture,buildId);if(expected!==planSHA256)fail('reset requires exact reviewed plan SHA256')
  await ensureImage(this,d,candidate)
  const old=d.dataset,oldBuild=d.build,oldFixture=d.fixture,oldIdp=d.idp,oldEnv=await json(d.privateEnvironmentFile)
  await write(join(d.root,'private','reset-old-runtime.json'),oldEnv)
  d.retiredDatasets=[{...old,...(oldIdp?{idp:oldIdp}:{}),retiredAt:new Date().toISOString()}];d.resetJournal={plan,planSHA256,stage:'stopping',oldBuild,oldFixture};await this.save(d)
  try{
   await retireArtifact(this,d);if(d.tls)await stopTLS(this,d)
   d.resetJournal.stage='creating';d.fixture=fixture;d.build=candidate;if(d.tls)d.idp=null;d.activeBuildId=null;d.state='preparing';await this.save(d)
   d.dataset=await createDataset(d,candidate,fixture);if(d.tls){await configureDatasetTLS(this,d);await provisionTLSIdentity(this,d)}await checkDataset(d.dataset,candidate)
   await fs.rm(d.privateEnvironmentFile,{force:true});d.resetJournal.stage='starting';await this.save(d)
   await this.start(d,candidate);d.resetJournal.stage='complete';d.resetJournal.newDatasetId=d.dataset.datasetId
   await fs.rm(join(d.root,'private/reset-old-runtime.json'),{force:true});await this.save(d);return d
  }catch(e){
   await withCleanup(async()=>{
    const failed=d.dataset?.datasetId!==old.datasetId?{...d.dataset,...(d.idp?{idp:d.idp}:{})}:null
    try{if(d.artifactContainer)await retireArtifact(this,d);if(d.idp&&d.idp!==oldIdp)await stopIdP(d.idp)}catch(error){d.resetJournal.cleanupError=error.message}
    d.dataset=old;d.fixture=oldFixture;d.build=oldBuild;d.idp=oldIdp;d.retiredDatasets=failed?[{...failed,retiredAt:new Date().toISOString(),resetFailed:true}]:[]
    await write(d.privateEnvironmentFile,oldEnv);if(d.tls)await writeTLSIdentity(d)
    try{await reconcileDataset(old);await checkDataset(old,oldBuild);await this.start(d,oldBuild);d.resetJournal.stage='failed-old-restored'}catch(rollback){d.state='recovery-required';d.resetJournal.stage='failed-recovery-required';d.resetJournal.rollbackError=rollback.message}
    d.resetJournal.error=e.message;await this.save(d)
   });throw e
  }
 })}
 async recoverReset(id,expected){return this.operation(id,async d=>{
  await retirementGuard(d)
  if(d.targetKind==='tunnel-topology')fail('tunnel identity reset requires a new allocation')
  const journal=d.resetJournal
  if(!journal||!['stopping','creating','starting','failed-recovery-required'].includes(journal.stage)||journal.planSHA256!==expected)fail('reset-recover requires exact pending reset plan SHA256')
  const oldRecord=[...(d.retiredDatasets||[]),{...d.dataset,...(d.idp?{idp:d.idp}:{})}].find(item=>item.datasetId===journal.plan.fromDatasetId)
  if(!oldRecord)fail('original reset Dataset identity missing; manual diagnosis required')
  const {idp:oldIdp,...old}=oldRecord
  if(d.artifactContainer)await retireArtifact(this,d)
  if(d.idp&&d.idp.resource?.id!==oldIdp?.resource?.id)await stopIdP(d.idp)
  await reconcileDataset(old);await checkDataset(old,journal.oldBuild)
  const runtime=await json(join(d.root,'private/reset-old-runtime.json'));runtime.STARTER_DATABASE_DSN=old.appDSN
  const interrupted=d.dataset?.datasetId!==old.datasetId?{...d.dataset,...(d.idp?{idp:d.idp}:{})}:null
  d.dataset=old;d.idp=oldIdp;d.build=journal.oldBuild;d.fixture=journal.oldFixture;d.retiredDatasets=interrupted?[{...interrupted,retiredAt:new Date().toISOString(),resetInterrupted:true}]:[]
  if(d.tls)await writeTLSIdentity(d)
  await write(join(d.root,'private/runtime-env.json'),runtime);await this.save(d)
  await this.start(d,d.build);journal.stage='recovered-old';await this.save(d);return d
 })}
 async ownedDataset(d,dataset){
  if(dataset.path!==join(d.root,'datasets',dataset.datasetId)||dataset.managerId!==d.managerId||dataset.allocationId!==d.allocationId||dataset.privatePath&&dataset.privatePath!==join(dataset.path,'private'))fail('Dataset directory/allocation identity mismatch')
  if(await fs.realpath(dataset.path)!==dataset.path)fail('Dataset directory symlink refused');await privateRoot(dataset.path)
  if(dataset.privatePath&&await fs.lstat(dataset.privatePath).then(()=>true,()=>false))await privateRoot(dataset.privatePath)
 }
 async purgeDataset(id,datasetId,allocation){return this.operation(id,async d=>{
  await retirementGuard(d)
  if(d.allocationId!==allocation||datasetId===d.dataset?.datasetId)fail('purge requires exact allocation and a retired Dataset')
  const retired=(d.retiredDatasets||[]).find(item=>item.datasetId===datasetId);if(!retired)fail('retired Dataset not found')
  await this.ownedDataset(d,retired);if(retired.idp)await destroyDevIdP(retired.idp);await destroyDataset(retired);await write(join(retired.path,'dataset.json'),datasetBrief(retired));if(retired.privatePath)await fs.rm(retired.privatePath,{recursive:true,force:true});else await fs.rm(datasetPrivate(retired,'personas.json'),{force:true})
  d.retiredDatasets=d.retiredDatasets.filter(item=>item.datasetId!==datasetId);await this.save(d);return {datasetId,cleanup:'success'}
 })}
 async migrationPlan(id,buildId){return this.operation(id,async d=>{if(d.targetKind==='tunnel-topology')fail('tunnel migration needs explicit three-Dataset offline plan');await this.noDatasetLeases(d);const {plan,planSHA256}=await migrationPlan(d,buildId);return {plan,planSHA256}})}
 async migrate(id,expectedPlan,buildId){return this.operation(id,async d=>{
  await retirementGuard(d)
  if(d.targetKind==='tunnel-topology')fail('tunnel migration needs explicit three-Dataset offline plan')
  await this.noDatasetLeases(d)
  const {plan,planSHA256,candidate}=await migrationPlan(d,buildId)
  if(expectedPlan!==planSHA256)fail('offline migration requires exact reviewed plan SHA256')
  if(d.artifactContainer)await retireArtifact(this,d)
  if(d.process&&await alive(d.process))await stopProcess(d.process)
  d.process=null;d.state='recovery-required';d.readiness.local='not-ready';d.migrationJournal={planSHA256,plan,state:'applying'};await this.save(d)
  try{await migrateDataset(d,candidate,planSHA256);d.migrationJournal.state='applied';await this.save(d);await this.start(d,candidate);d.previousBuild=d.build;d.build=candidate;d.pendingBuild=null;await this.save(d);return d}
  catch(e){d.state='recovery-required';d.error=e.message;d.migrationJournal.state='failed';await this.save(d);throw e}
 })}
 async refresh(id,request={}){
  if(request&&Object.hasOwn(request,'certificateValidityHours'))fail('certificate validity is creation-only; refresh cannot change CA or expiry')
  return this.operation(id,async d=>{
   await retirementGuard(d)
   if(d.cleanupJournal)fail('cleanup in progress')
   if(!['ready','stopped'].includes(d.state))fail('refresh requires ready or stopped owned environment')
   if(d.targetKind==='tunnel-topology'){await stateBudget(this.root);await fs.mkdir(join(d.root,'builds'),{recursive:true,mode:0o700});const candidate=request.build?await loadArtifact(releasePath(request.build,'manifest.json')):request.buildId?await candidateBuild(d,request.buildId):await build(this.root,d.worktree,join(d.root,'builds'),request);return refreshTunnel(this,d,candidate)}
   const old=d.build
   d.pendingBuild={state:'building'};await this.save(d)
   try{
    await fs.mkdir(join(d.root,'builds'),{recursive:true,mode:0o700})
    const built=(!request.build&&!request.buildId)?await build(this.root,d.worktree,join(d.root,'builds'),request):null
    const candidate=await this.registryLock(async()=>{const selected=request.build?await loadArtifact(releasePath(request.build,'manifest.json'),{allowDirty:false}):request.buildId?await candidateBuild(d,request.buildId):built;d.pendingBuild={buildId:selected.buildId,directory:selected.directory,releaseDirectory:selected.releaseDirectory,artifactSHA256:selected.artifactSHA256,state:'checking'};await this.save(d);return selected})
    d.pendingBuild={buildId:candidate.buildId,directory:candidate.directory,releaseDirectory:candidate.releaseDirectory,artifactSHA256:candidate.artifactSHA256,state:'checking'};await this.save(d)
    await checkDataset(d.dataset,candidate)
    await ensureImage(this,d,candidate)
    if(d.artifactContainer)await retireArtifact(this,d)
    if(await alive(d.process))await stopProcess(d.process)
    d.process=null
    try{await this.start(d,candidate);d.previousBuild=old;d.build=candidate;d.pendingBuild=null;await this.save(d)}
    catch(e){try{await checkDataset(d.dataset,old);await this.start(d,old)}catch(rollback){d.state='recovery-required';d.readiness.local='failed';d.error='old build cannot safely resume against current ledger';await this.save(d);throw rollback}throw e}
    return d
   }catch(e){d.pendingBuild={...d.pendingBuild,state:'failed',error:e.message};await this.save(d);throw e}
  })
 }
 async tunnelStatus(d){
  const journal=await readRetirementJournal(d,{optional:true})
  if(journal){
   const summary=retirementSummary(journal)
   // Read-only journal projection for status/routes consumers; never save the
   // descriptor and never fabricate process/static/smoke proof from stale state.
   d.state=summary.state
   d.observedState=summary.state
   d.readiness={...d.readiness,local:'not-ready'}
   d.tunnel={...d.tunnel,retirement:summary,readiness:{...d.tunnel.readiness,url:'configured',processes:journal.state==='completed'?'stopped':journal.state==='blocked'?'blocked':'stopping',static:'not-checked',smoke:'not-run'}}
   return d
  }
  if(['retiring','retirement-blocked','retired-stopped'].includes(d.state)||d.tunnel?.retirement){d.observedState='blocked';d.observedError='retirement-journal-missing';d.readiness.local='failed';return d}
  try{
   if(d.state==='ready')await probeTunnel(this,d)
   else if(d.state==='stopped'){const {actuals}=await retainedTunnel(this,d,{allowStopped:true});if(Object.values(actuals).some(actual=>actual.State.Running))fail('stopped descriptor contains a running component')}
   d.observedState=['ready','stopped'].includes(d.state)?d.state:'pending-or-recovery-required'
  }catch{d.observedState='blocked';d.observedError='tunnel-identity-or-readiness-unconfirmed';d.readiness.local='failed';d.tunnel.readiness={url:'configured',processes:'unknown',static:'unknown',smoke:'not-run'}}
  return d
 }
 async routes(id){return this.operation(id,async d=>d.targetKind==='tunnel-topology'?{...tunnelRoutes(await this.tunnelStatus(d)),observedState:d.observedState}:{origins:d.origins,readiness:d.readiness})}
 async smoke(id){return this.operation(id,async d=>{await retirementGuard(d);if(d.targetKind!=='tunnel-topology')fail('explicit tunnel smoke requires tunnel topology');await probeTunnel(this,d);return smokeTunnel(this,d)})}
 async status(id){
  await this.init();const r=await this.registry(),out=[]
  for(const entry of r.instances.filter(e=>id?e.instanceId===id:!e.destroyed)){
   const d=await this.select(entry.instanceId)
   if(d.targetKind==='tunnel-topology'){out.push(await this.operation(entry.instanceId,current=>this.tunnelStatus(current)));continue}
   if(d.state==='ready'){
    try{if(d.targetKind==='readme-dev')await probeDocumented(d);else if(d.targetKind==='dev-fixture')await probeDev(d);else {if(!await artifactAlive(d))fail('artifact container identity lost');await this.probe(d,d.build)}}catch(e){d.observedState='orphaned-or-unready';d.readiness.local='failed';d.observedError=e.message}
   }
   if(d.source){if(await exists(d.worktree)){try{d.sourceChanged=(await fingerprint(d.worktree)).sourceHash!==d.source.sourceHash;d.sourceState='readable'}catch{d.sourceChanged=true;d.sourceState='invalid-or-unreadable'}}else{d.sourceChanged=null;d.sourceState='worktree-missing'}}
   out.push(d)
  }
  return out
 }
 runtimeProcesses(d){const unique=new Map();for(const process of [...(d.processes||[]),...(d.listenerProofs||[]).map(item=>item.process)])unique.set([process.pid,process.boot,process.start].join(':'),process);return [...unique.values()]}
 async runtimePortsFree(d){for(const port of [d.slot,...(['dev-fixture','readme-dev'].includes(d.targetKind)?[d.backendPort]:[]),...(d.tls?[d.tls.port]:[])]){for(let n=0;n<50;n++){try{await portFree(port);break}catch(error){if(n===49)throw error;await new Promise(r=>setTimeout(r,100))}}}}
 async stop(id){return this.cleanupOperation(id,async d=>{await retirementGuard(d);if(d.state==='destroyed'||d.cleanupJournal)return d;if(d.targetKind==='tunnel-topology'){await stopTunnel(this,d);return d}if(d.artifactContainer)await retireArtifact(this,d);if(d.tls)await stopTLS(this,d);for(const p of this.runtimeProcesses(d).toReversed())if(await alive(p))await stopProcess(p);if(d.process&&await alive(d.process))await stopProcess(d.process);await this.runtimePortsFree(d);d.process=null;d.state='stopped';d.readiness.local='not-ready';await this.save(d);return d})}
 async destroy(id,allocation,stoppedBefore){return this.cleanupOperation(id,async d=>{
  await retirementGuard(d)
  if(!allocation||d.allocationId!==allocation)fail('destroy requires exact expected allocation')
  if(stoppedBefore){if(d.state!=='stopped'||Date.parse(d.updatedAt)>stoppedBefore)fail('GC candidate changed; cleanup refused');await this.assertNoLiveRuntime(d)}
  if(d.state!=='destroyed'&&d.cleanupJournal?.stage!=='resources-removed'){
   d.cleanupJournal||={stage:'stopping',allocationId:allocation};if(d.cleanupJournal.allocationId!==allocation)fail('cleanup journal allocation mismatch');d.readiness.local='not-ready';await this.save(d)
   if(d.targetKind==='tunnel-topology')await destroyTunnel(this,d)
   if(d.artifactContainer)await retireArtifact(this,d)
   if(d.tls)await stopTLS(this,d)
   if(d.process&&await alive(d.process))await stopProcess(d.process)
   for(const p of this.runtimeProcesses(d).toReversed())if(await alive(p))await stopProcess(p)
   await this.runtimePortsFree(d)
   if(d.targetKind==='dev-fixture'&&d.dataset){
    for(const name of ['access.json','provisioning.json']){
     const file=join(d.dataset.path,name);if(!await exists(file))continue
     const fixture=await json(file)
     if(typeof fixture.dsn!=='string'||!fixture.dsn.startsWith(d.dataset.path+'/')||await fs.realpath(fixture.dsn)!==fixture.dsn)fail('dev Dataset path ownership mismatch')
     d.dataset.dataSHA256=hash(await fs.readFile(fixture.dsn));break
    }
   }
   for(const item of d.testResources||[]){const container=await inspectOwned(item.resource,{allowAbsent:true});if(!container)continue;const raw=await run('docker',['logs',item.resource.id],{combined:true}),file=join(d.root,'runtime',item.kind+'-'+uuid()+'.log');await fs.mkdir(join(d.root,'runtime'),{recursive:true,mode:0o700});await fs.writeFile(file,raw,{mode:0o600,flag:'wx'});(d.runtimeLogEvidence||=[]).push({file,sha256:hash(raw),containerId:item.resource.id});await removeOwned(item.resource);await this.save(d)}
   if(d.targetKind==='readme-dev'&&d.dataset){
    await this.ownedDataset(d,d.dataset)
    if(d.dataset.sqlitePath!==join(d.dataset.dataRoot,'starter.sqlite')||!d.dataset.dataRoot.startsWith(d.dataset.privatePath+'/starter-dev.')||await fs.realpath(d.dataset.dataRoot)!==d.dataset.dataRoot)fail('README Dataset identity mismatch')
    d.dataset.dataSHA256=hash(await fs.readFile(d.dataset.sqlitePath));await fs.rm(d.dataset.privatePath,{recursive:true});await write(join(d.dataset.path,'dataset.json'),datasetBrief(d.dataset))
   }
   if(d.idp)await destroyDevIdP(d.idp)
   if(d.dataset&&d.targetKind==='artifact'&&!d.datasetOwner){
    for(const entry of (await this.registry()).instances.filter(item=>!item.destroyed&&item.instanceId!==d.instanceId)){const other=await this.select(entry.instanceId);if(other.datasetOwner?.instanceId===d.instanceId&&other.datasetOwner.allocationId===d.allocationId)fail('Dataset still leased by an owned test replica; close replica first')}
    d.cleanupJournal.datasetsRemoved||=[]
    for(const dataset of [d.dataset,...(d.retiredDatasets||[])]){
     if(d.cleanupJournal.datasetsRemoved.includes(dataset.datasetId))continue
     await this.ownedDataset(d,dataset)
     if(dataset.idp)await destroyDevIdP(dataset.idp)
     const present=await prepareDatasetDestruction(dataset)
     if(present&&d.mode==='test'&&dataset.schemaReady){dataset.rowHashes=await rowSnapshot(dataset);dataset.dataSHA256=hash(JSON.stringify(dataset.rowHashes))}
     await destroyDataset(dataset)
     await write(join(dataset.path,'dataset.json'),datasetBrief(dataset));if(dataset.privatePath)await fs.rm(dataset.privatePath,{recursive:true,force:true});else await fs.rm(datasetPrivate(dataset,'personas.json'),{force:true})
     d.cleanupJournal.datasetsRemoved.push(dataset.datasetId);await this.save(d)
    }
   }
   if(d.devDirectory&&!d.devSourceReusable){
    if(d.devDirectory!==join(d.devScratchRoot,d.devSourceId)||await fs.realpath(d.devScratchRoot)!==d.devScratchRoot)fail('dev scratch ownership mismatch')
    if(await exists(d.devDirectory)){const stat=await fs.lstat(d.devDirectory);if(!stat.isDirectory()||stat.isSymbolicLink()||stat.uid!==process.getuid())fail('dev scratch identity mismatch')
    await fs.rm(d.devDirectory,{recursive:true})}
   }
   d.cleanupJournal.stage='resources-removed';d.state='recovery-required';d.process=null;await this.save(d)
  }
  // The public retirement journal allows a crash after secret deletion to finish safely.
  await fs.rm(join(d.root,'private'),{recursive:true,force:true})
  d.state='destroyed';d.destroyed||=new Date().toISOString();await this.save(d)
  await this.registryLock(async()=>{const r=await this.registry();r.instances.find(e=>e.instanceId===id).destroyed=d.destroyed;await write(join(this.root,'registry.json'),r)})
  return {instanceId:id,cleanup:'success',retainedEvidenceRoot:d.root}
 })}
 async assertNoLiveRuntime(d){
  if(d.targetKind==='tunnel-topology'){const {TunnelResources}=await import('./tunnel-resources.mjs'),resources=new TunnelResources(this,d);for(const ref of d.tunnel.containers)if((await resources.inspectContainer(ref,{allowAbsent:true}))?.State.Running)fail('GC refuses a live tunnel component')}
  if(await artifactAlive(d)||await alive(d.process))fail('GC refuses a live runtime regardless of stopped metadata or TTL')
  for(const process of d.processes||[])if(await alive(process))fail('GC refuses a live runtime process')
  // An unknown listener also blocks collection; never signal or reuse it.
  await portFree(d.slot)
  if(d.tls){if(await alive(d.tls.gatewayProcess))fail('GC refuses a live TLS gateway');await portFree(d.tls.port)}
 }
 async gc({dryRun=true}={}){
  await this.init()
  const cutoff=Date.now()-7*86400000,candidates=[],builds=[]
  // Retired allocations still own build payloads. They must not disappear from GC
  // merely because status hides tombstones; unknown/incomplete retirement stays intact.
  const registry=await this.registry()
  for(const entry of registry.instances){
   const item={instanceId:entry.instanceId}
   await this.operation(item.instanceId,async d=>this.registryLock(async()=>{if(entry.destroyed&&(d.state!=='destroyed'||d.cleanupJournal?.stage!=='resources-removed'))return;const descriptors=await Promise.all((await this.registry()).instances.filter(e=>!e.destroyed).map(e=>this.select(e.instanceId)));const projected=await Promise.all(descriptors.map(async x=>{const j=await readRetirementJournal(x,{optional:true});return j?{...x,retirement:{...(x.retirement||{}),operationId:j.operationId,state:j.state,referencedBuildIds:j.referencedBuildIds}}:x}));builds.push(...await collectBuilds(this,d,projected,{dryRun}))}))
  }
  for(const item of await this.status()){
   if(item.state==='stopped'&&Date.parse(item.updatedAt)<cutoff){try{await this.assertNoLiveRuntime(item);candidates.push(item)}catch{}}
  }
  const instances=dryRun?candidates.map(d=>({kind:'stopped-instance',instanceId:d.instanceId,allocationId:d.allocationId,updatedAt:d.updatedAt})):await Promise.all(candidates.map(d=>this.destroy(d.instanceId,d.allocationId,cutoff)))
  return [...builds,...instances]
 }
 async releaseDevSource(ref,runId){return withCleanup(async()=>{
  if(ref.managerId!==(await this.registry()).managerId||ref.runId!==runId||ref.directory!==join(buildHome(),ref.id))fail('dev source release identity mismatch')
  for(const entry of (await this.registry()).instances.filter(d=>!d.destroyed)){const active=await this.select(entry.instanceId);if(active.devSourceRef?.id===ref.id)fail('dev source still referenced by a live allocation')}
  const stored=await json(join(ref.directory,'dev-source.json'));if(JSON.stringify(stored)!==JSON.stringify(ref))fail('dev source registration changed')
  await privateRoot(ref.directory);await fs.rm(ref.directory,{recursive:true})
 })}
 async prepareRun(target,fixture,options={}){if(!options.clean)fail('test runs require clean pinned source');const expected=typeof target==='string'?target:target.source.commit;if(!/^[a-f0-9]{40}$/.test(expected)||(await run('git',['rev-parse','HEAD'],{cwd:options.worktree})).toString().trim()!==expected)fail('test source pin mismatch');if(options.build&&((await run('git',['status','--porcelain','--untracked-files=normal'],{cwd:options.worktree})).length||(await fingerprint(options.worktree)).sourceHash!==options.build.source.sourceHash))fail('test worktree must match exact clean artifact source');if(options.devSourceRef&&options.devSourceRef.source.commit!==expected)fail('dev source pin mismatch');return this.up({...options,fixture,mode:'test'})}
 async closeRun(id,allocation){const d=await this.select(id);if(d.mode!=='test')fail('human preview cannot be closed as test run');return this.destroy(id,allocation)}
}
// Public descriptors never serialize Dataset owner credentials or host-private plans.
export function describe(d){const {dataset,build,previousBuild,root,idp,devSourceRef,...safe}=d;return {...publicState(safe),idp:idp?{issuer:idp.issuer,realmId:idp.realmId,clientId:idp.clientId,clientUUID:idp.clientUUID}:null,dataset:dataset?{datasetId:dataset.datasetId,fixtureVersion:dataset.fixtureVersion}:null,build:build?{buildId:build.buildId,artifactSHA256:build.artifactSHA256,manifestPath:releasePath(build,'manifest.json')}:null}}
