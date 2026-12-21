import test from 'node:test'
import assert from 'node:assert/strict'
import {EventEmitter} from 'node:events'
import {callbackBarrier} from './runtime-env/tunnel-shared-callback-barrier.mjs'

async function harness({abortError}={}){
 const timers=new Set(),requests=new Map(),session=new EventEmitter(),page={};let detached=false,count=0
 session.send=async(method,data)=>{
  if(method==='Fetch.enable'){assert.deepEqual(data.patterns,[{urlPattern:'https://shared.test/_starter/oidc/callback/*',requestStage:'Request'}]);return}
  if(method==='Fetch.disable')return
  const request=requests.get(data.requestId);assert.ok(request)
  if(method==='Fetch.continueRequest')request.continued=true
  else{assert.equal(method,'Fetch.failRequest');assert.equal(data.errorReason,'Aborted');if(abortError)throw abortError;request.aborted=true}
 }
 session.detach=async()=>{detached=true}
 const context={async newCDPSession(actual){assert.equal(actual,page);return session}}
 const barrier=await callbackBarrier(context,'https://shared.test',{pages:[page],setTimer(work,ms){assert.equal(ms,10000);timers.add(work);return work},clearTimer(work){timers.delete(work)}})
 const request=()=>({id:'owned-request-'+(++count),continued:false,aborted:false})
 return {barrier,timers,request,deliver:async route=>{requests.set(route.id,route);session.emit('Fetch.requestPaused',{requestId:route.id,resourceType:'Document',request:{url:'https://shared.test/_starter/oidc/callback/site-a?state=private-canary',method:'GET'}})},unrouted:()=>detached}
}

test('callback registration stays held through MFA; only the actual wait owns its budget',async()=>{
 const h=await harness(),pending=h.barrier.next('site-a')
 try{
  // B can perform its bounded native actions/OTP rollover here. Registration
  // must not time out and silently forward A while B is still completing.
  assert.equal(h.timers.size,0,'registration incorrectly spends the callback wait before B completes')
  const route=h.request();await h.deliver(route)
  assert.equal(route.continued,false)
  const captured=await h.barrier.wait(pending)
  assert.equal(h.timers.size,0)
  await h.barrier.release(captured);assert.equal(route.continued,true)
 }finally{await h.barrier.close()}
 assert.equal(h.unrouted(),true)
})

test('timeout stays a failure and late callback remains held until cleanup',async()=>{
 const h=await harness(),pending=h.barrier.next('site-a'),waiting=h.barrier.wait(pending)
 const failure=assert.rejects(waiting,/native callback barrier not reached/)
 for(const fire of h.timers)fire()
 await failure
 const route=h.request();await h.deliver(route)
 assert.equal(route.continued,false)
 await h.barrier.close();assert.equal(route.aborted,true)
 assert.equal(h.timers.size,0)
})

test('only the exact discarded-interception error reconciles an already cancelled navigation',async()=>{
 for(const expected of [true,false]){
  const error=Error(expected?'cdpSession.send: Protocol error (Fetch.failRequest): Invalid InterceptionId.':'unexpected private-canary protocol failure')
  const h=await harness({abortError:error}),pending=h.barrier.next('site-a'),route=h.request();await h.deliver(route)
  const paused=await h.barrier.wait(pending)
  if(expected){assert.equal(await h.barrier.abort(paused),'already-ended');await h.barrier.close()}
  else{await assert.rejects(h.barrier.abort(paused),e=>e===error);await assert.rejects(h.barrier.close(),/native callback abort failed/)}
  assert.equal(h.unrouted(),true)
 }
})

test('second page initialization failure cleans every session already created',async()=>{
 const pages=[{},{}],sessions=pages.map(()=>new EventEmitter()),calls=[]
 const original=Error('second page initialization failed')
 for(const [i,session]of sessions.entries()){
  session.send=async method=>{calls.push([i,method]);if(i===1&&method==='Fetch.enable')throw original}
  session.detach=async()=>calls.push([i,'detach'])
 }
 await assert.rejects(callbackBarrier({async newCDPSession(page){return sessions[pages.indexOf(page)]}},'https://shared.test',{pages}),e=>e===original)
 for(const i of [0,1]){assert.ok(calls.some(row=>row[0]===i&&row[1]==='Fetch.disable'));assert.ok(calls.some(row=>row[0]===i&&row[1]==='detach'))}
})

test('one detach failure never skips cleanup of later owned sessions',async()=>{
 const pages=[{},{}],sessions=pages.map(()=>new EventEmitter()),calls=[]
 for(const [i,session]of sessions.entries()){
  session.send=async method=>{calls.push([i,method])}
  session.detach=async()=>{calls.push([i,'detach']);if(i===0)throw Error('first detach failed')}
 }
 const barrier=await callbackBarrier({async newCDPSession(page){return sessions[pages.indexOf(page)]}},'https://shared.test',{pages})
 await assert.rejects(barrier.close())
 assert.ok(calls.some(row=>row[0]===1&&row[1]==='Fetch.disable'))
 assert.ok(calls.some(row=>row[0]===1&&row[1]==='detach'))
})
