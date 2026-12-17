import test from 'node:test'
import assert from 'node:assert/strict'
import vm from 'node:vm'
import {grantFixtureHealth,healthOwnKeys,requireHealthSequence} from './runtime-env/tunnel-health.mjs'

const ids=Array.from({length:10},(_,i)=>`00000000-0000-4000-8000-${String(i+1).padStart(12,'0')}`)
const app={id:ids[0],routingRevision:2},profile={version:3}
const samples=()=>Array.from({length:4},(_,i)=>({id:ids[i+1],requestId:ids[i+5],applicationId:app.id,profileVersion:3,routingRevision:2,state:'complete',online:true,reachable:true,healthy:i===3,httpStatus:i===3?200:503,historyStored:true,observedAt:new Date(1700000000000+i).toISOString()}))
test('health proof consumes four actual complete persisted same-profile observations and rejects inferred successes',()=>{
 requireHealthSequence(samples(),profile,app)
 const changes=[r=>{r.pop()},r=>{r[3].healthy=false},r=>{r[0].httpStatus=401},r=>{r[1].state='deferred'},r=>{r[2].healthy=null},r=>{r[0].historyStored=false},r=>{r[0].profileVersion++},r=>{r[0].routingRevision++},r=>{r[0].applicationId=ids[9]},r=>{r[1].id=r[0].id},r=>{r[1].requestId=r[0].requestId},r=>{r[0].observedAt=null},r=>{r[0].online=false},r=>{r[0].reachable=false}]
 for(const change of changes){const rows=samples();change(rows);assert.throws(()=>requireHealthSequence(rows,profile,app))}
})
test('fixture governor uses original online preview/apply DTO, preserves tunnel grants and adds exactly four own health keys',async()=>{
 const original={'tunnel.sites.read':'own','tunnel.agents.verify':'own','tunnel.applications.connect':'own'}
 let row={id:ids[0],version:1,name:'Business alice',description:'fixture',enabled:true,permissions:{...original}}
 const calls=[]
 const admin={page:{evaluate:async(fn,input)=>structuredClone(await vm.runInNewContext('('+fn.toString()+')(input)',{input,localStorage:{getItem:()=> 'fixture-session'},JSON,fetch:async(path,options)=>{
  calls.push({path,method:options.method,body:options.body&&JSON.parse(options.body)})
  assert.equal(options.headers['x-token'],'fixture-session')
  if(path.endsWith('/roles')&&options.method==='GET')return {status:200,json:async()=>({data:[structuredClone(row)]})}
  const body=JSON.parse(options.body);assert.equal(body.version,row.version)
  assert.deepEqual(Object.fromEntries(Object.keys(original).map(k=>[k,body.permissions[k]])),original)
  const added=Object.keys(body.permissions).filter(k=>!Object.hasOwn(row.permissions,k));assert.equal(added.length,1);assert.ok(healthOwnKeys.includes(added[0]));assert.equal(body.permissions[added[0]],'own')
  if(options.method==='PATCH')row={...row,...body,version:row.version+1}
  else assert.ok(path.endsWith('/role-preview')&&options.method==='POST')
  return {status:200,json:async()=>({data:{}})}
 }}) )}}
 await grantFixtureHealth(admin)
 assert.deepEqual(row.permissions,{...original,...Object.fromEntries(healthOwnKeys.map(k=>[k,'own']))})
 assert.equal(calls.filter(x=>x.method==='PATCH').length,4);assert.equal(calls.filter(x=>x.path.endsWith('/role-preview')).length,4)
})
test('fixture health grant stops on original role API failure without hidden grants or writes',async()=>{
 const primary=new Error('private original');let calls=0
 await assert.rejects(grantFixtureHealth({page:{evaluate:()=>{calls++;throw primary}}}),error=>error===primary)
 assert.equal(calls,1)
})
