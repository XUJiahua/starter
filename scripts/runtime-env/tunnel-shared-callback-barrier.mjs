import assert from 'node:assert/strict'

// Test-only callback barriers exercise ordering without changing any RP/IdP
// policy or production deadline. The ordinary SSO case never installs routes.
export async function callbackBarrier(context,sharedOrigin,{setTimer=setTimeout,clearTimer=clearTimeout}={}){
 const held=new Set(),waiters=new Map(),pattern=sharedOrigin+'/_starter/oidc/callback/**'
 const handler=route=>{
  const request=route.request(),site=new URL(request.url()).pathname.split('/').at(-1),waiter=waiters.get(site)
  if(request.isNavigationRequest()&&waiter){waiters.delete(site);held.add(route);waiter.resolve(route);return}
  return route.continue()
 }
 await context.route(pattern,handler)
 return {
  next(site){
   const promise=new Promise((resolve,reject)=>{
    assert.ok(!waiters.has(site),'duplicate callback barrier')
    waiters.set(site,{resolve,reject})
   })
   promise.catch(()=>{}) // Preserve rejection for the awaited caller during cleanup.
   return promise
  },
  wait(promise){
   let timer
   return Promise.race([promise,new Promise((_,reject)=>{timer=setTimer(()=>reject(Error('native callback barrier not reached')),10000)})]).finally(()=>clearTimer(timer))
  },
  async release(route){held.delete(route);await route.continue()},
  async abort(route){held.delete(route);await route.abort('aborted')},
  async close(){
   for(const waiter of waiters.values()){waiter.reject(Error('native callback barrier closed'))}
   for(const route of held)await route.abort('aborted').catch(()=>{})
   await context.unroute(pattern,handler)
  }
 }
}
