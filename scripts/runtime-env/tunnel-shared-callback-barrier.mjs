import assert from 'node:assert/strict'

// Test-only scheduling at Chromium's request stage. Playwright route() does
// not intercept a subsequent redirect URL; native IdP callbacks are redirects.
// No header/body/URL is rewritten and the ordinary SSO case never enables it.
export async function callbackBarrier(context,sharedOrigin,{pages=[],setTimer=setTimeout,clearTimer=clearTimeout}={}){
 const held=new Set(),waiters=new Map(),sessions=new Map(),tasks=new Set()
 let closed=false,failure
 const reject=()=>{failure=Error('native callback interception failed');for(const waiter of waiters.values())waiter.reject(failure)}
 async function attach(page){
  if(sessions.has(page))return
  assert.ok(!closed,'native callback barrier closed')
  const session=await context.newCDPSession(page)
  sessions.set(page,session)
  session.on('Fetch.requestPaused',event=>{
   const url=new URL(event.request.url),site=url.pathname.split('/').at(-1),waiter=waiters.get(site)
   const request={request:()=>({url:()=>event.request.url}),continue:()=>session.send('Fetch.continueRequest',{requestId:event.requestId}),abort:()=>session.send('Fetch.failRequest',{requestId:event.requestId,errorReason:'Aborted'})}
   if(!closed&&url.origin===sharedOrigin&&event.resourceType==='Document'&&event.request.method==='GET'&&waiter){waiters.delete(site);held.add(request);waiter.resolve(request);return}
   const task=closed?request.abort():request.continue();tasks.add(task)
   task.then(()=>tasks.delete(task),()=>{tasks.delete(task);if(!closed)reject()})
  })
  await session.send('Fetch.enable',{patterns:[{urlPattern:sharedOrigin+'/_starter/oidc/callback/*',requestStage:'Request'}]})
 }
 async function abortPaused(request){
  try{await request.abort();return 'aborted'}
  catch(error){
   // A native cancel navigation can already have discarded this paused load.
   if(String(error?.message||'').includes('Protocol error (Fetch.failRequest): Invalid InterceptionId.'))return 'already-ended'
   throw error
  }
 }
 for(const page of pages)await attach(page)
 return {
  attach,
  next(site){
   if(failure)throw failure
   assert.ok(!closed&&!waiters.has(site),'duplicate or closed callback barrier')
   const promise=new Promise((resolve,reject)=>waiters.set(site,{resolve,reject}))
   promise.catch(()=>{}) // Preserve rejection for the awaited caller during cleanup.
   return promise
  },
  wait(promise){
   let timer
   return Promise.race([promise,new Promise((_,reject)=>{timer=setTimer(()=>reject(Error('native callback barrier not reached')),10000)})]).finally(()=>clearTimer(timer))
  },
  async release(request){await request.continue();held.delete(request)},
  async abort(request){const result=await abortPaused(request);held.delete(request);return result},
  async close(){
   closed=true
   for(const waiter of waiters.values())waiter.reject(Error('native callback barrier closed'))
   for(const request of held)try{await abortPaused(request)}catch{failure=Error('native callback abort failed')}
   await Promise.allSettled([...tasks])
   for(const session of sessions.values()){
    await session.send('Fetch.disable').catch(()=>{})
    await session.detach()
   }
   if(failure)throw failure
  }
 }
}
