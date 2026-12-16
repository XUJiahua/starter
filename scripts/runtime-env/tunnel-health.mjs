// AC40 proof inside the original core UI case, on its own disposable fixture.
// No SQL grants, fake samples, schedule acceleration or replacement API.
import assert from 'node:assert/strict'
import {TunnelBrowser} from './tunnel-browser.mjs'
import {configureTunnelPresentation} from './tunnel-login.mjs'
import {changeTunnelRole} from './tunnel-governance.mjs'
import {humanRequest} from './tunnel-local.mjs'
import {hash,run} from './core.mjs'

export const healthOwnKeys=Object.freeze(['configure','check','history','schedule'].map(action=>'tunnel.applications.health.'+action))
export async function grantFixtureHealth(admin){
 for(const key of healthOwnKeys)assert.deepEqual(await changeTunnelRole(admin,key,false,'own'),{stage:'apply',status:200})
}
// Shared by the actual browser caller and metadata negative tests. Never fills
// missing facts or counts deferred/unknown/unwritten results as failed samples.
export function requireHealthSequence(rows,profile,application){
 assert.ok(Array.isArray(rows));assert.equal(rows.length,4)
 assert.ok(Number.isSafeInteger(profile.version)&&profile.version>0);assert.ok(Number.isSafeInteger(application.routingRevision)&&application.routingRevision>0)
 const ids=new Set(),requests=new Set()
 for(const [index,row] of rows.entries()){
  assert.equal(row.applicationId,application.id);assert.equal(row.profileVersion,profile.version);assert.equal(row.routingRevision,application.routingRevision)
  assert.equal(typeof row.observedAt,'string')
  assert.equal(row.state,'complete');assert.equal(row.online,true);assert.equal(row.reachable,true)
  assert.equal(row.healthy,index===3);assert.equal(row.httpStatus,index===3?200:503);assert.equal(row.historyStored,true)
  for(const [value,seen] of [[row.id,ids],[row.requestId,requests]]){assert.match(value,/^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$/);assert.ok(!seen.has(value));seen.add(value)}
  assert.ok(Number.isFinite(Date.parse(row.observedAt)))
 }
}
// The existing Agent already emits finite connected/disconnected events.
// Pin that bounded event stream plus its owned physical process across checks;
// no new nonce endpoint, signal, telemetry worker or request is introduced.
async function connectionEvidence(h){
 const ref=h.d.tunnel.containers.find(ref=>ref.key==='agent-a');assert.ok(ref)
 const before=await h.resources.inspectContainer(ref);assert.equal(before.State.Running,true)
 const raw=await run('docker',['logs','--tail','64',ref.id],{combined:true});assert.ok(raw.length>0&&raw.length<=16384)
 const events=raw.toString().trim().split('\n').map(line=>JSON.parse(line))
 const last=events.filter(event=>['connected','disconnected'].includes(event.status)).at(-1)
 assert.equal(last?.status,'connected');assert.ok(Number.isSafeInteger(last.attempt)&&last.attempt>=1);assert.ok(Number.isSafeInteger(last.generation)&&last.generation>=1)
 const after=await h.resources.inspectContainer(ref)
 assert.equal(after.State.Pid,before.State.Pid);assert.equal(after.State.StartedAt,before.State.StartedAt)
 return {containerId:ref.id,pid:before.State.Pid,startedAt:before.State.StartedAt,eventSHA256:hash(raw),attempt:last.attempt,generation:last.generation}
}
export async function healthSequence(h,expect,saved){
 const adminContext=await h.browser.newContext({locale:'zh-CN'});let first
 try{
  await configureTunnelPresentation(adminContext,h.c.origins);adminContext.setDefaultTimeout(10000)
  const admin=Object.assign(new TunnelBrowser(),h,{context:adminContext,page:await adminContext.newPage(),owned:[]})
  await admin.login('governor');await grantFixtureHealth(admin)
 }catch(error){first=error}
 let closeError
 try{await adminContext.close()}catch(error){closeError=error}
 if(first){
  if(closeError)try{h.captureCaseFailure(closeError,'control','health-governor-close')}catch{ /* Reporting failure cannot replace the original failed case. */ }
  throw first
 }
 if(closeError)throw closeError
 // A new real login adopts the audited role fingerprint, never a fabricated
 // token or permission added to production seed. Original tunnel keys survive.
 await h.login();const page=h.page,root='/api/starter/tenants/alpha/tunnel',app=saved.application,agent=saved.agent
 await page.goto(h.c.origins.control+'/#/starter/tunnel/onboarding?tenant=alpha&setup='+saved.setup.id)
 const status=async()=>{const r=await humanRequest(page,root+'/agents/'+agent.id+'/status');assert.equal(r.status,200);assert.equal(r.body.data.online,true);assert.equal(r.body.data.state,'admitted');return r.body.data}
 const before=await status()
 await page.getByRole('button',{name:'维护接入',exact:true}).click()
 await page.getByRole('button',{name:'业务健康与历史',exact:true}).click()
 const panel=page.locator('.tunnel-health');await panel.getByRole('heading',{name:'业务健康',exact:true}).waitFor()
 await panel.getByRole('button',{name:'配置健康检查',exact:true}).click()
 await panel.getByRole('checkbox',{name:'启用此健康检查配置（不会自动启用后台监测）',exact:true}).check()
 await panel.getByRole('radio',{name:'HEAD（只取响应头）',exact:true}).check()
 await panel.getByRole('textbox',{name:'健康检查路径（必填）',exact:true}).fill('/health-sequence')
 const path=root+'/applications/'+app.id
 const savedHistory=page.waitForResponse(r=>new URL(r.url()).pathname===path+'/health-history'&&r.request().method()==='GET')
 const save=page.waitForResponse(r=>new URL(r.url()).pathname===path+'/health-profile'&&r.request().method()==='PATCH')
 await panel.getByRole('button',{name:'保存健康配置',exact:true}).click()
 const response=await save;assert.equal(response.status(),200);const profile=(await response.json()).data
 assert.equal(profile.path,'/health-sequence');assert.equal(profile.method,'HEAD');assert.equal(profile.expectedStatus,0);assert.equal(profile.enabled,true)
 const initialHistory=await savedHistory;assert.equal(initialHistory.status(),200);assert.deepEqual((await initialHistory.json()).data,[])
 await expect(panel.getByText('正在读取历史…',{exact:true})).toBeHidden()
 const connection=await connectionEvidence(h),rows=[]
 for(let index=0;index<4;index++){
  const check=page.waitForResponse(r=>new URL(r.url()).pathname===path+'/health-check'&&r.request().method()==='POST')
  const history=page.waitForResponse(r=>new URL(r.url()).pathname===path+'/health-history'&&r.request().method()==='GET')
  await panel.getByRole('button',{name:'检查一次',exact:true}).click()
  const actual=await check;assert.equal(actual.status(),200);rows.push((await actual.json()).data)
  const persisted=await history;assert.equal(persisted.status(),200);const samples=(await persisted.json()).data
  assert.equal(samples.length,index+1);assert.deepEqual(samples.map(row=>row.id),rows.map(row=>row.id).toReversed())
  await expect(panel.getByText('正在读取历史…',{exact:true})).toBeHidden()
  await expect(panel.getByText(index===3?'本次检查符合预期':'本次检查不符合预期',{exact:true})).toBeVisible()
  if(index===2)await expect(panel.getByText(/最近连续 3 次实际观测不符合预期/)).toBeVisible()
  if(index===3)await expect(panel.getByText(/最近一次实际观测已恢复符合预期/)).toBeVisible()
 }
 requireHealthSequence(rows,profile,app)
 assert.deepEqual(await connectionEvidence(h),connection)
 for(const [label,window] of [['1 小时','1h'],['7 天','7d'],['24 小时','24h']]){
  const history=page.waitForResponse(r=>new URL(r.url()).pathname===path+'/health-history'&&new URL(r.url()).searchParams.get('window')===window)
  await panel.getByRole('button',{name:label,exact:true}).click()
  const response=await history;assert.equal(response.status(),200);assert.deepEqual((await response.json()).data.map(row=>row.id),rows.map(row=>row.id).toReversed())
  await expect(panel.getByText(/最近一次实际观测已恢复符合预期/)).toBeVisible()
 }
 const schedule=await humanRequest(page,path+'/health-schedule');assert.equal(schedule.status,200);assert.equal(schedule.body.data.state,'not-configured')
 const after=await status();for(const key of ['agentVersion','approvalVersion'])assert.equal(after[key],before[key])
 await panel.getByRole('button',{name:'返回维护接入',exact:true}).click()
 h.steps.push({step:'AC40 actual same-profile manual health: three reachable503 unhealthy observations then200 recovery, persisted history and UI trend in1h24h7d; explicit governor grants only four own health keys; no schedule',passed:true,connection,profileVersion:profile.version,routingRevision:app.routingRevision,checks:rows.map(row=>({id:row.id,requestId:row.requestId,httpStatus:row.httpStatus,healthy:row.healthy,historyStored:row.historyStored}))})
}
