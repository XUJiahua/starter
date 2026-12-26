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

// AC65 uses the control persona's own business objects, not projects.* on the
// independent edge applications. This finite snapshot deliberately excludes
// connection/admission state, mutable observations, versions and timestamps.
export async function readTunnelBusiness(h,sites){
 const siteFields=['id','tenantId','ownerId','title','enabled'],appFields=[...siteFields,'siteId','publicHost','targetURL'],snapshot=[],seen=new Set()
 const fields=(row,names)=>{
  assert.ok(row&&typeof row==='object'&&!Array.isArray(row),'retained business object required')
  for(const name of names)assert.ok(Object.hasOwn(row,name)&&(name==='enabled'?typeof row[name]==='boolean':typeof row[name]==='string'&&row[name].length>0),'retained business field required: '+name)
  return Object.fromEntries(names.map(name=>[name,row[name]]))
 }
 const read=async(resource,expected,names)=>{
  assert.match(expected.id,/^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$/)
  assert.ok(!seen.has(expected.id),'distinct seeded business IDs required');seen.add(expected.id)
  const response=await humanRequest(h.page,'/api/starter/tenants/alpha/tunnel/'+resource+'/'+expected.id)
  assert.equal(response.status,200);assert.equal(response.body.code,0)
  const actual=fields(response.body.data,names);assert.deepEqual(actual,expected);return actual
 }
 assert.deepEqual(Object.keys(sites).sort(),['a','b'])
 for(const key of ['a','b']){
  const f=sites[key],expectedSite=fields(f.site,siteFields)
  assert.equal(expectedSite.tenantId,'alpha');assert.equal(expectedSite.ownerId,h.c.subjects.control.alice)
  const site=await read('sites',expectedSite,siteFields),applications=[]
  assert.ok(Array.isArray(f.applications)&&f.applications.length===2,'two seeded applications required')
  for(const row of f.applications){
   const expected=fields(row,appFields)
   assert.equal(expected.siteId,site.id);assert.equal(expected.tenantId,site.tenantId);assert.equal(expected.ownerId,site.ownerId)
   applications.push(await read('applications',expected,appFields))
  }
  snapshot.push({site,applications})
 }
 return snapshot
}

// Capture only finite browser outcomes. The first provider request mounts the
// form. The separate post-login API check must not replace that observation.
export async function verifyLifecycleLogin(h,records){
 const {page}=h,origin=h.c.origins.control,buildId=h.d.build.buildId
 const row={buildId,fresh:false,document:null,provider:null,scriptFailed:false,buildMatches:false,passed:false}
 records.push(row)
 const observe=(request,status)=>{
  const url=new URL(request.url())
  if(url.origin!==origin||request.method()!=='GET')return
  const type=request.resourceType()
  if(type==='document'&&url.pathname==='/')row.document??=status
  if(url.pathname==='/api/starter/auth/providers')row.provider??=status
  if(type==='script'&&(status===0||status>=400))row.scriptFailed=true
 }
 const response=r=>observe(r.request(),r.status()),failed=request=>observe(request,0)
 page.on('response',response)
 page.on('requestfailed',failed)
 try{
  row.fresh=page.url()==='about:blank'&&(await h.context.cookies()).length===0
  assert.ok(row.fresh,'new browser login context required')
  await h.login()
  row.buildMatches=await page.evaluate(({origin,buildId})=>location.origin===origin&&document.querySelector('meta[name="starter-build"]')?.content===buildId,{origin,buildId})
  assert.equal(row.document,200)
  assert.equal(row.provider,200)
  assert.equal(row.scriptFailed,false)
  assert.equal(row.buildMatches,true)
  row.passed=true
 }finally{
  page.off('response',response)
  page.off('requestfailed',failed)
 }
}

export async function verifyTunnelLifecycle(artifact,candidateArtifact,originsFile){
 if(!artifact||!candidateArtifact)fail('tunnel integration requires two complete immutable artifacts')
 const build=await loadArtifact(artifact),candidate=await loadArtifact(candidateArtifact)
 assert.notEqual(build.buildId,candidate.buildId,'independent actual Build identities required')
 const fixture='tunnel-local/v1'
 assertTunnelCandidate({fixture,build,tunnel:{fixtureBuild:build}},candidate)
 const manager=new Environment();await manager.init()
 const runId=uuid(),root=join(manager.root,'integration',runId),worktree=join(root,'tunnel-source'),checks=[]
 await fs.mkdir(root,{recursive:true,mode:0o700})
 let d,source,h,primary,started=false
 const result={format:'starter-preview-integration/v1',profile:'tunnel',runId,source:build.source.commit,sourceHash:build.source.sourceHash,buildId:build.buildId,candidate:{buildId:candidate.buildId,sourceHash:candidate.source.sourceHash},publicOriginsConfigured:Boolean(originsFile),status:'failed',checks,logins:[]}
 try{
  await checkoutSource(process.cwd(),worktree,build.source.commit,build.source);started=true
  d=await manager.prepareRun(build,fixture,{worktree,clean:true,build,suite:'tunnel',targetKind:'tunnel-topology',runId,...(originsFile?{originsFile}:{})})
  const first=await manager.select(d.instanceId)
  assert.equal(first.tunnel.readiness.static,'ready');assert.equal(first.tunnel.readiness.smoke,'not-run');assert.equal((await manager.routes(d.instanceId)).public.status,originsFile?'configured':'not-configured');if(originsFile)assert.equal((await manager.routes(d.instanceId)).public.url,first.tunnel.origins.control)
  source=await prepareBrowserSource(manager,worktree,build.source,runId)
  const {chromium}=createRequire(join(source.directory,'source/web/package.json'))('@playwright/test')
  const connect=async()=>{const dir=join(root,'browser-'+uuid());await fs.mkdir(dir,{mode:0o700});return TunnelBrowser.connect(await manager.select(d.instanceId),chromium,dir,{isolated:true})}
  h=await connect();await verifyLifecycleLogin(h,result.logins);await h.seedEdges()
  const sites=h.sites
  const business=await readTunnelBusiness(h,sites);await write(join(root,'business-snapshot.json'),business)
  await h.close();h=null
  const original=await readTunnelContinuity(manager,await manager.select(d.instanceId))
  checks.push({id:'D01-up',status:'passed',instanceId:d.instanceId,allocationId:d.allocationId,datasetId:d.dataset.datasetId,sourceHash:build.source.sourceHash,buildId:build.buildId,classification:'URL/process/static checked; explicit human login/enrollment/verify performed by test only'})
  for(let cycle=0;cycle<2;cycle++){
   await manager.stop(d.instanceId);await manager.stop(d.instanceId)
   const [stopped]=await manager.status(d.instanceId);assert.equal(stopped.state,'stopped');assert.equal(stopped.readiness.local,'not-ready')
   await manager.recover(d.instanceId)
   assert.deepEqual(await readTunnelContinuity(manager,await manager.select(d.instanceId)),original)
   const smoke=await manager.smoke(d.instanceId);assert.equal(smoke.status,'passed')
   h=await connect();await verifyLifecycleLogin(h,result.logins);assert.deepEqual(await readTunnelBusiness(h,sites),business);await h.close();h=null
   checks.push({id:'D02-03-cycle-'+(cycle+1),status:'passed',classification:'same DB identities/account IDs/credential bytes/CA/ports and exact authorized site/application values; no reseed or rotation'})
  }
  // The second refresh deliberately returns to the original valid Build. The
  // immutable fixture anchor must remain referenced throughout both refreshes.
  for(const next of [candidate,build]){
   await manager.refresh(d.instanceId,{build:next})
   const active=await manager.select(d.instanceId)
   assert.equal(active.build.buildId,next.buildId);assert.equal(active.tunnel.fixtureBuild.buildId,build.buildId)
   for(const component of ['front','browser','pg-control','pg-a','pg-b'])assert.equal(active.tunnel.componentBuilds[component].buildId,build.buildId)
   assert.deepEqual(await readTunnelContinuity(manager,active),original)
   h=await connect();h.sites=sites;await verifyLifecycleLogin(h,result.logins)
   assert.deepEqual(await readTunnelBusiness(h,sites),business)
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
