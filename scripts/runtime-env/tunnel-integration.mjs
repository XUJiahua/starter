// Optional finite branch of the ORIGINAL preview.integration entry point.
// This is test code: only a new owned test allocation, never an existing preview.
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {createRequire} from 'node:module'
import {Environment} from './environment.mjs'
import {loadArtifact} from './artifact.mjs'
import {prepareBrowserSource,releaseBrowserSource} from './browser.mjs'
import {TunnelBrowser} from './tunnel-browser.mjs'
import {humanRequest} from './tunnel-local.mjs'
import {assertTunnelCandidate,readTunnelContinuity} from './tunnel-lifecycle.mjs'
import {checkoutSource} from './source.mjs'
import {write,uuid,run,withCleanup,fail} from './core.mjs'

export async function verifyRefreshedAgents(h,sites){
 for(const f of Object.values(sites)){
  const request=()=>humanRequest(h.page,'/api/starter/tenants/alpha/tunnel/agents/'+f.agent.id+'/status')
  let status
  for(let n=0;;n++){const state=await request();assert.equal(state.status,200);if(state.body.data.online===true){status=state.body.data;break}if(n===29)fail('new actual Agent not online');await h.page.waitForTimeout(100)}
  const {agentVersion,approvalVersion}=status
  if(!Number.isSafeInteger(agentVersion)||agentVersion<1||!Number.isSafeInteger(approvalVersion)||approvalVersion<0)fail('actual online status versions required; no inferred verification input')
  const verified=await humanRequest(h.page,'/api/starter/tenants/alpha/tunnel/agents/'+f.agent.id+'/verify','POST',{agentVersion,approvalVersion})
  assert.equal(verified.status,200);assert.equal(verified.body.data.state,'admitted')
 }
}

export async function verifyTunnelLifecycle(artifact,candidateArtifact){
 if(!artifact||!candidateArtifact)fail('tunnel integration requires two complete immutable artifacts')
 const build=await loadArtifact(artifact),candidate=await loadArtifact(candidateArtifact)
 assert.notEqual(build.buildId,candidate.buildId,'independent actual Build identities required')
 assertTunnelCandidate({build,tunnel:{fixtureBuild:build}},candidate)
 const manager=new Environment();await manager.init()
 const runId=uuid(),root=join(manager.root,'integration',runId),worktree=join(root,'tunnel-source'),checks=[]
 await fs.mkdir(root,{recursive:true,mode:0o700})
 let d,source,h,primary,started=false
 const result={format:'starter-preview-integration/v1',profile:'tunnel',runId,source:build.source.commit,sourceHash:build.source.sourceHash,buildId:build.buildId,candidate:{buildId:candidate.buildId,sourceHash:candidate.source.sourceHash},status:'failed',checks}
 try{
  await checkoutSource(process.cwd(),worktree,build.source.commit,build.source);started=true
  d=await manager.prepareRun(build,'tunnel-local/v1',{worktree,clean:true,build,suite:'tunnel',targetKind:'tunnel-topology',runId})
  const first=await manager.select(d.instanceId)
  assert.equal(first.tunnel.readiness.static,'ready');assert.equal(first.tunnel.readiness.smoke,'not-run');assert.equal((await manager.routes(d.instanceId)).public.status,'not-configured')
  source=await prepareBrowserSource(manager,worktree,build.source,runId)
  const {chromium}=createRequire(join(source.directory,'source/web/package.json'))('@playwright/test')
  const connect=async()=>{const dir=join(root,'browser-'+uuid());await fs.mkdir(dir,{mode:0o700});return TunnelBrowser.connect(await manager.select(d.instanceId),chromium,dir)}
  h=await connect();await h.login();await h.seedEdges()
  const sites=h.sites
  const created=await humanRequest(h.page,'/api/starter/tenants/alpha/projects','POST',{title:'Retained lifecycle '+runId});assert.equal(created.status,200)
  const projectId=created.body.data.id
  await h.close();h=null
  const original=await readTunnelContinuity(manager,await manager.select(d.instanceId))
  checks.push({id:'D01-up',status:'passed',instanceId:d.instanceId,allocationId:d.allocationId,datasetId:d.dataset.datasetId,sourceHash:build.source.sourceHash,buildId:build.buildId,classification:'URL/process/static checked; explicit human login/enrollment/verify performed by test only'})
  for(let cycle=0;cycle<2;cycle++){
   await manager.stop(d.instanceId);await manager.stop(d.instanceId)
   const [stopped]=await manager.status(d.instanceId);assert.equal(stopped.state,'stopped');assert.equal(stopped.readiness.local,'not-ready')
   await manager.recover(d.instanceId)
   assert.deepEqual(await readTunnelContinuity(manager,await manager.select(d.instanceId)),original)
   const smoke=await manager.smoke(d.instanceId);assert.equal(smoke.status,'passed')
   checks.push({id:'D02-03-cycle-'+(cycle+1),status:'passed',classification:'same DB identities/account IDs/credential bytes/CA/ports; no reseed or rotation'})
  }
  // The second refresh deliberately returns to the original valid Build. The
  // immutable fixture anchor must remain referenced throughout both refreshes.
  for(const next of [candidate,build]){
   await manager.refresh(d.instanceId,{build:next})
   const active=await manager.select(d.instanceId)
   assert.equal(active.build.buildId,next.buildId);assert.equal(active.tunnel.fixtureBuild.buildId,build.buildId)
   for(const component of ['front','browser','pg-control','pg-a','pg-b'])assert.equal(active.tunnel.componentBuilds[component].buildId,build.buildId)
   assert.deepEqual(await readTunnelContinuity(manager,active),original)
   h=await connect();h.sites=sites;await h.login()
   assert.equal((await humanRequest(h.page,'/api/starter/tenants/alpha/projects/'+projectId)).status,200)
   // Refresh does not admit devices. Only this explicit authenticated test
   // operation requests fresh production verification of the new connections.
   await verifyRefreshedAgents(h,sites)
   const target=await h.launch('a',true);await target.waitForFunction(()=>{try{return JSON.parse(document.body.textContent).method==='GET'}catch{return false}},null,{timeout:10000})
   await h.close();h=null
   checks.push({id:'D04-05-refresh-'+next.buildId,status:'passed',buildId:next.buildId,sourceHash:next.source.sourceHash,classification:'five actual execution sources/static checked; independent explicit verify and target access; no automatic admission'})
  }
  const before=await manager.select(d.instanceId),ids=before.tunnel.containers.map(r=>r.id)
  await assert.rejects(manager.refresh(d.instanceId,{build:{...candidate,releaseDirectory:join(root,'nonexistent-rejected-build')}}))
  const [after]=await manager.status(d.instanceId);assert.equal(after.state,'ready');assert.deepEqual(after.tunnel.containers.map(r=>r.id),ids)
  assert.deepEqual(await readTunnelContinuity(manager,after),original)
  checks.push({id:'D04-invalid-build',status:'passed',classification:'artifact rejected before any existing component is stopped'})
  result.status='passed'
 }catch(error){primary=error;await fs.writeFile(join(root,'failure.log'),String(error.stack||error),{mode:0o600});throw error}
 finally{
  const errors=[]
  if(h)try{await h.close()}catch{errors.push('browser-close')}
  // An up failure may expose only its exact newly allocated IDs.
  if(!d&&primary?.instanceId&&primary?.allocationId)d={instanceId:primary.instanceId,allocationId:primary.allocationId}
  if(d)try{await withCleanup(()=>manager.closeRun(d.instanceId,d.allocationId));const gone=await manager.select(d.instanceId);assert.equal(gone.state,'destroyed');assert.equal(gone.cleanupJournal.stage,'resources-removed')}catch{errors.push('exact-allocation-destroy')}
  if(source)try{await withCleanup(()=>releaseBrowserSource(manager,source))}catch{errors.push('browser-source')}
  if(started)try{await run('git',['worktree','remove',worktree])}catch{errors.push('source-worktree')}
  result.cleanup={status:errors.length?'failed':'success',errors};if(errors.length)result.status='failed'
  await write(join(root,'result.json'),result)
  console.log(JSON.stringify({status:result.status,cleanup:result.cleanup.status,evidence:root}))
  if(errors.length&&!primary)fail('tunnel lifecycle exact cleanup failed')
 }
 return result
}
