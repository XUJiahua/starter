// Acceptance only: real live authority changes on one fresh owned Dataset.
import assert from 'node:assert/strict'
import {TunnelBrowser} from './tunnel-browser.mjs'
import {configureTunnelPresentation} from './tunnel-login.mjs'
import {changeTunnelRole} from './tunnel-governance.mjs'
import {run} from './core.mjs'

const modes=Object.freeze({role:403,membership:403,account:401,logout:401,expiry:401,database:503,provider:503})
const status=page=>page.evaluate(async()=>{try{const r=await fetch('/?revocation-proof',{cache:'no-store'});await r.body.cancel();return r.status}catch{return null}})

export async function administrator(h,name='governor'){
 const context=await h.browser.newContext({locale:'zh-CN'})
 let transferred=false
 try{
  context.setDefaultTimeout(10000);await configureTunnelPresentation(context,h.c.origins)
  const admin=Object.assign(new TunnelBrowser(),h,{context,page:await context.newPage(),owned:[]})
  await admin.login(name);transferred=true;return admin
 }finally{if(!transferred)await context.close()}
}
const role=(admin,remove)=>changeTunnelRole(admin,'tunnel.applications.connect',remove)
async function membership(admin,subject){
 return admin.page.evaluate(async subject=>{
  const root='/api/starter/tenants/alpha/members',listed=await fetch(root+'?limit=100&offset=0',{headers:{'x-token':localStorage.getItem('token')||''}});if(listed.status!==200)return {stage:'list',status:listed.status}
  const body=await listed.json(),row=body.data.find(r=>r.accountId===subject.slice(4));if(!row)return {stage:'member missing',status:0}
  const changed=await fetch(root+'/'+row.id,{method:'DELETE',headers:{'Content-Type':'application/json','x-token':localStorage.getItem('token')||''},body:JSON.stringify({version:row.version,assignmentVersion:row.assignmentVersion,enabled:false,reason:'Explicit live tunnel membership withdrawal'})});return {stage:'apply',status:changed.status}
 },subject)
}
async function expire(h){
 const subject=h.c.subjects.control.alice;assert.match(subject,/^gva:[a-f0-9-]{36}$/)
 const applications=h.streams.map(({key})=>h.sites[key].applications.find(app=>app.transport)?.id)
 assert.equal(applications.length,2);assert.equal(new Set(applications).size,2)
 for(const id of applications)assert.match(id,/^[a-f0-9-]{36}$/)
 const pg=h.d.tunnel.containers.find(r=>r.key==='pg-control')
 const n=Number((await h.resources.exec(pg,['psql','-X','-U','operator','-d','business','-At','-v','ON_ERROR_STOP=1'],{input:`WITH changed AS (UPDATE starter_tunnel_sessions SET expires_at=clock_timestamp()-interval '1 second' WHERE tenant_id='alpha' AND owner_id='${subject}' AND application_id IN (${applications.map(id=>"'"+id+"'").join(',')}) AND expires_at>clock_timestamp() RETURNING 1) SELECT count(*) FROM changed;`})).toString().trim())
 assert.equal(n,2)
}
export async function disableAccount(h,admin){
 const accountId=h.c.subjects.control.alice.slice(4)
 const result=await admin.page.evaluate(async accountId=>{
  const path='/api/starter/platform/accounts/'+accountId,r=await fetch(path,{headers:{'x-token':localStorage.getItem('token')||''}});if(r.status!==200)return {stage:'read',status:r.status}
  const body=await r.json(),changed=await fetch(path,{method:'PATCH',headers:{'Content-Type':'application/json','x-token':localStorage.getItem('token')||''},body:JSON.stringify({enabled:false,version:body.data.version,reason:'Explicit local account revocation acceptance'})});return {stage:'apply',status:changed.status}
 },accountId)
 assert.deepEqual(result,{stage:'apply',status:200})
}

// Record both streams before asserting, including on a pre-intervention
// failure. Only finite counters and timestamps may reach the public report.
export async function requireContinuousStreams(h,mode){
 assert.deepEqual(h.streams.map(s=>s.key),['a','b'])
 const observations=await Promise.all(h.streams.map(async({key,page})=>{
  const raw=await page.evaluate(()=>{
   const s=window.tunnelStreams
   return {milliseconds:performance.now()-s.start,wsCount:s.wsCount,sseCount:s.sseCount,wsClosed:s.wsClosed,sseErrors:s.sseErrors,wsClosedAt:s.wsClosedAt,sseClosedAt:s.sseClosedAt}
  })
  const count=value=>Number.isSafeInteger(value)&&value>=0?value:null
  const metrics={milliseconds:Number.isFinite(raw.milliseconds)?raw.milliseconds:null,wsCount:count(raw.wsCount),sseCount:count(raw.sseCount),
   wsClosed:typeof raw.wsClosed==='boolean'?raw.wsClosed:null,sseErrors:count(raw.sseErrors),wsClosedAt:count(raw.wsClosedAt),sseClosedAt:count(raw.sseClosedAt)}
  const passed=metrics.milliseconds>=35000&&metrics.wsClosed===false&&metrics.sseErrors===0&&metrics.wsCount>50&&metrics.sseCount>50&&metrics.wsClosedAt===null&&metrics.sseClosedAt===null
  return {step:'both original streams live35s before '+mode+' '+key,passed,metrics}
 }))
 h.steps.push(...observations)
 assert.ok(observations.every(row=>row.passed),'both original WS/SSE streams must remain live for 35s before revocation')
}

export async function liveRevocation(h,mode){
 assert.ok(Object.hasOwn(modes,mode))
 let admin,restore
 try{
  if(['role','membership','account'].includes(mode))admin=await administrator(h,mode==='account'?'operator':'governor')
  await h.startStreams()
  for(const {page}of h.streams){
   await page.evaluate(()=>{const s=window.tunnelStreams;s.ws.addEventListener('close',()=>{s.wsClosedAt=Date.now()},{once:true});const previous=s.sse.onerror;s.sse.onerror=()=>{previous();if(!s.sseClosedAt){s.sseClosedAt=Date.now();s.sse.close()}}})
   assert.equal(await status(page),200)
  }
  const elapsed=Math.min(...await Promise.all(h.streams.map(({page})=>page.evaluate(()=>performance.now()-window.tunnelStreams.start))))
  if(elapsed<35500)await h.page.waitForTimeout(35500-elapsed)
  await requireContinuousStreams(h,mode)
  await h.checkpoint('before live revocation '+mode)
  const started=Date.now()
  switch(mode){
   case 'role':assert.deepEqual(await role(admin,true),{stage:'apply',status:200});restore=async()=>assert.deepEqual(await role(admin,false),{stage:'apply',status:200});break
   case 'membership':assert.deepEqual(await membership(admin,h.c.subjects.control.alice),{stage:'apply',status:200});break
   case 'account':await disableAccount(h,admin);break
   case 'logout':assert.equal(await h.page.evaluate(async()=>{const r=await fetch('/api/starter/auth/logout',{method:'POST',headers:{'x-token':localStorage.getItem('token')||''}});return r.status}),200);break
   case 'expiry':await expire(h);break
   case 'database':{
    const pg=h.d.tunnel.containers.find(r=>r.key==='pg-control'),sql=statement=>h.resources.exec(pg,['psql','-X','-U','operator','-d','business','-At','-v','ON_ERROR_STOP=1'],{input:statement})
    restore=()=>sql('GRANT SELECT ON starter_tunnel_sessions TO app;')
    await sql('REVOKE SELECT ON starter_tunnel_sessions FROM app;');break
   }
   case 'provider':{
    const ref=h.d.tunnel.containers.find(r=>r.key==='idp'),before=await h.resources.inspectContainer(ref);assert.equal(before.State.Running,true);assert.equal(before.State.Paused,false)
    restore=async()=>{const paused=await h.resources.inspectContainer(ref);if(paused.State.Paused)await run('docker',['unpause',ref.id]);const after=await h.resources.inspectContainer(ref);assert.equal(after.State.Paused,false);assert.equal(after.State.StartedAt,before.State.StartedAt)}
    await run('docker',['pause',ref.id]);assert.equal((await h.resources.inspectContainer(ref)).State.Paused,true);break
   }
  }
  // One absolute intervention deadline; waiting for one edge cannot extend another.
  const deadline=started+10000
  await Promise.all(h.streams.map(async({page})=>page.waitForFunction(()=>{const s=window.tunnelStreams;return !!s.wsClosedAt&&!!s.sseClosedAt},null,{timeout:Math.max(1,deadline-Date.now())})))
  const stopped=[]
  for(const {key,page}of h.streams){const times=await page.evaluate(()=>{const s=window.tunnelStreams;return {wsClosedAt:s.wsClosedAt,sseClosedAt:s.sseClosedAt,wsCount:s.wsCount,sseCount:s.sseCount}});assert.ok(times.wsClosedAt>=started&&times.wsClosedAt<=deadline&&times.sseClosedAt>=started&&times.sseClosedAt<=deadline);stopped.push({key,...times,wsMilliseconds:times.wsClosedAt-started,sseMilliseconds:times.sseClosedAt-started});assert.equal(await status(page),modes[mode])}
  h.steps.push({step:'real '+mode+' denies new requests and stops both original edge WS/SSE within10s',passed:true,started,stopped,newRequestStatus:modes[mode]})
  if(restore){await restore();restore=null
   // Wait beyond a renewal period: original connections and their counters stay ended.
   await h.page.waitForTimeout(2100)
   for(const {key,page}of h.streams){const prior=stopped.find(r=>r.key===key),after=await page.evaluate(()=>{const s=window.tunnelStreams;return {wsClosedAt:s.wsClosedAt,sseClosedAt:s.sseClosedAt,wsCount:s.wsCount,sseCount:s.sseCount,readyState:s.sse.readyState}});assert.deepEqual(after,{wsClosedAt:prior.wsClosedAt,sseClosedAt:prior.sseClosedAt,wsCount:prior.wsCount,sseCount:prior.sseCount,readyState:2});assert.equal(await status(page),200)}
   h.steps.push({step:'restored '+mode+' permits new live request without reviving terminated leases',passed:true})
  }
 }finally{
  try{if(restore)await restore()}finally{if(admin)await admin.context.close()}
 }
}
