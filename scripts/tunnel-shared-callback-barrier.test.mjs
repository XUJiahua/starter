import test from 'node:test'
import assert from 'node:assert/strict'
import {callbackBarrier} from './runtime-env/tunnel-shared-callback-barrier.mjs'

async function harness(){
 const timers=new Set();let handler,unrouted=false
 const context={async route(pattern,work){assert.equal(pattern,'https://shared.test/_starter/oidc/callback/**');handler=work},async unroute(pattern,work){assert.equal(work,handler);unrouted=true}}
 const barrier=await callbackBarrier(context,'https://shared.test',{setTimer(work,ms){assert.equal(ms,10000);timers.add(work);return work},clearTimer(work){timers.delete(work)}})
 const request=()=>({continued:false,aborted:false,request(){return {url:()=> 'https://shared.test/_starter/oidc/callback/site-a?state=private-canary',isNavigationRequest:()=>true}},async continue(){this.continued=true},async abort(){this.aborted=true}})
 return {barrier,timers,request,deliver:route=>handler(route),unrouted:()=>unrouted}
}

test('callback registration stays held through MFA; only the actual wait owns its budget',async()=>{
 const h=await harness(),pending=h.barrier.next('site-a')
 try{
  // B can perform its bounded native actions/OTP rollover here. Registration
  // must not time out and silently forward A while B is still completing.
  assert.equal(h.timers.size,0,'registration incorrectly spends the callback wait before B completes')
  const route=h.request();await h.deliver(route)
  assert.equal(route.continued,false)
  assert.equal(await h.barrier.wait(pending),route)
  assert.equal(h.timers.size,0)
  await h.barrier.release(route);assert.equal(route.continued,true)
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
