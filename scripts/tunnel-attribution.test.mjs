import {test} from 'node:test'
import assert from 'node:assert/strict'
import {finiteBrowserError,routeClass,observedResult} from './runtime-env/tunnel-attribution.mjs'
import {EventEmitter} from 'node:events'
import {TunnelBrowser} from './runtime-env/tunnel-browser.mjs'
import {prepareEdgePersonas} from './runtime-env/tunnel-personas.mjs'
import {submitFixtureOTP} from './runtime-env/tunnel-keycloak-actions.mjs'
import {withLifecycleCleanup} from './runtime-env/tunnel-oidc-lifecycle.mjs'
import {createTunnelHandlerJobs} from '../web/tests/fixtures/tunnel-handler-jobs.js'

test('attribution excludes raw browser errors and routes while retaining source locations',()=>{
 const error=Error('synthetic-sensitive-value')
 error.stack='TypeError: synthetic-sensitive-value\n at https://host.invalid/?private=value\n at /task/scripts/runtime-env/tunnel-browser.mjs:100:30'
 const safe=finiteBrowserError(error)
 assert.deepEqual(safe,{name:'Error',locations:[{file:'tunnel-browser.mjs',line:100,column:30}],operation:'unknown',browserErrorCode:'unknown'})
 assert.equal(JSON.stringify(safe).includes('synthetic-sensitive-value'),false)
 for(const hash of ['#/starter/tunnel/sites/synthetic-id?secret=synthetic','#/starter/tunnel/sites/other'])assert.equal(routeClass(hash),'tunnel-site')
 assert.equal(routeClass('#/starter/projects?tenant=synthetic'),'projects')
})
test('page and click rejection are immediately handled and preserve both exact errors',async()=>{
 const row={},pageError=Error('synthetic-page'),clickError=Error('synthetic-click')
 const page=observedResult(Promise.reject(pageError),row,'page')
 const click=observedResult(Promise.reject(clickError),row,'click')
 const [p,c]=await Promise.all([page,click])
 assert.equal(p.error,pageError);assert.equal(c.error,clickError)
 assert.equal(row.page.status,'rejected');assert.equal(row.click.status,'rejected')
 assert.equal(Object.hasOwn(row.page.error,'message'),false)
})

// RFC 4226 public test vector, 30-second counters as in the disposable Realm.
// A 600ms form submission at 59.7s crosses the zero-tolerance boundary.
for(const [name,now,previous,expected] of [
 ['registration at rollover',59700,undefined,2],
 ['registration within a step',44000,undefined,1],
 ['challenge immediately after registration',44000,1,2],
 ['challenge at a later rollover',59700,0,2]
]){
 test('fixture TOTP '+name+' submits once in its issuing step',async t=>{
  t.mock.timers.enable({apis:['Date'],now})
  const submitted=[],waits=[]
  let code
  const page={
   waitForTimeout:async ms=>{waits.push(ms);t.mock.timers.tick(ms)},
   locator:selector=>({
    fill:async value=>{if(selector==='#totp'||selector==='#otp')code=value},
    click:async()=>{
     t.mock.timers.tick(600)
     const step=Math.floor(Date.now()/30000)
     submitted.push({selector,step,valid:code===['755224','287082','359152'][step]})
    }
   })
  }
  const issued=await submitFixtureOTP(page,'12345678901234567890',previous)
  assert.deepEqual(submitted,[{selector:previous===undefined?'#saveTOTPBtn':'#kc-login',step:expected,valid:true}])
  assert.equal(issued,expected)
  assert.equal(waits.length,expected===1?0:1)
 })
}

test('fixture TOTP misses its window without submitting or trying a later step',async t=>{
 t.mock.timers.enable({apis:['Date'],now:59700})
 const page={
  waitForTimeout:async ms=>t.mock.timers.tick(ms+30000),
  locator:()=>assert.fail('must not touch the form')
 }
 await assert.rejects(submitFixtureOTP(page,'12345678901234567890'),/fixture TOTP submission window missed/)
})

for(const phase of ['signing-key-retirement','remote-user-restore']){
 for(const [executionFails,cleanupFails] of [[true,true],[false,true],[true,false],[false,false]]){
  const outcome=failed=>failed?'rejected':'fulfilled'
  test(phase+' execution '+outcome(executionFails)+', cleanup '+outcome(cleanupFails),async()=>{
   const h={attribution:[]},calls=[]
   const primary=Object.freeze(new TypeError('synthetic-private-token'))
   const secondary=executionFails?new Error('synthetic-private-body'):new assert.AssertionError({actual:'synthetic-private-body',expected:'synthetic-private-secret'})
   const result=withLifecycleCleanup(h,phase,async()=>{
    await Promise.resolve()
    calls.push('execute')
    if(executionFails)throw primary
   },async()=>{
    await Promise.resolve()
    calls.push('restore')
    if(cleanupFails)throw secondary
   })
   if(executionFails)await assert.rejects(result,error=>error===primary)
   else if(cleanupFails)await assert.rejects(result,error=>error.message===phase+' cleanup failed (AssertionError)')
   else await result
   assert.deepEqual(calls,['execute','restore'])
   assert.equal(h.attribution.length,1)
   const [row]=h.attribution
   assert.equal(row.phase,phase)
   assert.equal(row.execution.status,outcome(executionFails))
   assert.equal(row.cleanup.status,outcome(cleanupFails))
   assert.equal(row.execution.error?.name,executionFails?'TypeError':undefined)
   assert.equal(row.cleanup.error?.name,cleanupFails?secondary.name:undefined)
   assert.doesNotMatch(JSON.stringify(row),/synthetic-private|message|stack|actual|expected/)
  })
 }
}

test('actual launch retains response observer until original destination wait settles and removes listeners',async()=>{
 const destination=Promise.withResolvers(),arrived=Promise.withResolvers(),page=new EventEmitter(),context=new EventEmitter(),edge=new EventEmitter()
 const site={id:'synthetic-site',title:'synthetic-title'},app={id:'synthetic-app',title:'synthetic-app',transport:false}
 const request={method:()=> 'POST',url:()=> 'https://control.boundary.test/api/starter/tenants/alpha/tunnel/applications/synthetic-app/launch'}
 page.evaluate=async()=>({hashRoute:'tunnel-site',committedView:'unknown'})
 page.getByRole=()=>({})
 page.goto=async()=>null
 page.locator=()=>({filter:()=>({getByRole:()=>({click:async()=>{page.emit('request',request);context.emit('page',edge)}})})})
 edge.waitForURL=()=>{arrived.resolve();return destination.promise}
 context.waitForEvent=name=>new Promise(resolve=>context.once(name,resolve))
 const h=Object.assign(new TunnelBrowser(),{page,context,c:{origins:{control:'https://control.boundary.test',a:'https://edge.boundary.test'}},sites:{a:{site,applications:[app]}},owned:[],events:[],responseObservers:[]})
 const launched=h.launch('a',false,{probe:false})
 try{
  await arrived.promise
  page.emit('response',{request:()=>request,status:()=>200})
  assert.equal(h.attribution.at(-1).posts[0].status,200)
 }finally{
  destination.resolve();await launched
  assert.equal(page.listenerCount('request'),0);assert.equal(page.listenerCount('response'),0);assert.equal(context.listenerCount('page'),0)
 }
})

test('focused fixture successful handler leaves zero pending or rejected work',async()=>{
 const jobs=createTunnelHandlerJobs()
 await jobs.track(async()=>undefined)
 assert.equal(jobs.summary().pending,0)
 const result=await jobs.join()
 assert.equal(result.pending,0);assert.equal(result.rejected,0)
})
test('focused fixture retains a rejection settled before cleanup when pending is already zero',async()=>{
 const jobs=createTunnelHandlerJobs(),sentinel=Error('synthetic private response body')
 const job=jobs.track(()=>{throw sentinel})
 await assert.rejects(job,error=>error===sentinel)
 assert.equal(jobs.summary().pending,0)
 assert.equal((await jobs.join()).rejected,1)
 assert.equal((await jobs.join()).rejected,1)
 assert.equal(JSON.stringify(jobs.summary()).includes(sentinel.message),false)
})
test('focused fixture joins in-progress cleanup rejection once and retains it across later joins',async()=>{
 const jobs=createTunnelHandlerJobs(),gate=Promise.withResolvers(),sentinel=TypeError('synthetic request payload')
 const job=jobs.track(()=>gate.promise),joined=jobs.join()
 assert.equal(jobs.summary().pending,1)
 gate.reject(sentinel)
 await assert.rejects(job,error=>error===sentinel)
 const result=await joined
 assert.equal(result.pending,0);assert.equal(result.rejected,1)
 assert.equal((await jobs.join()).rejected,1)
})

function loginPhaseHarness(failure) {
 const id='00000000-0000-4000-8000-000000000003'
 let closed=false
 const page={setViewportSize:async()=>{},goto:async()=>{},getByRole:()=>({click:async()=>{}}),locator:selector=>({fill:async()=>{if(selector==='#username'&&failure)throw failure},click:async()=>{}}),evaluate:async()=>({status:200,body:{data:{account:{id},tenantRoles:[]}}})}
 const context={clearCookies:async()=>{},addInitScript:async()=>{},setDefaultTimeout:()=>{},newPage:async()=>page,close:async()=>{closed=true}}
 const h=Object.assign(new TunnelBrowser(),{context,page,steps:[],caseKey:'memory-only',phase:'caller-phase',c:{people:{alice:{username:'synthetic-private-user',password:'synthetic-private-password'}},subjects:{control:{alice:'gva:'+id}},origins:{control:'https://control.fixture.test',a:'https://a.fixture.test',b:'https://b.fixture.test'}},browser:{newContext:async()=>context}})
 h.controlCallback=async()=>{}
 return {h,closed:()=>closed}
}
test('actual controller login failure preserves error and exposes only finite phase',async()=>{
 const sentinel=Error('synthetic-private-failure https://private.invalid/?credential=hidden');sentinel.name='TimeoutError'
 const {h}=loginPhaseHarness(sentinel)
 await assert.rejects(h.login(),error=>error===sentinel)
 assert.equal(h.phase,'controller-login-username')
 assert.equal(h.attribution.at(-1).phase,'controller-login-username')
 assert.equal(h.attribution.at(-1).error.name,'TimeoutError')
 assert.equal(JSON.stringify(h.attribution).includes('synthetic-private'),false)
 assert.equal(JSON.stringify(h.attribution).includes('private.invalid'),false)
 assert.equal(h.privateFailures[0].stack.includes(sentinel.message),true)
})
test('owned persona failure propagates finite attribution and closes before rejection',async()=>{
 const sentinel=Error('synthetic-private-persona')
 const {h,closed}=loginPhaseHarness(sentinel)
 await assert.rejects(prepareEdgePersonas(h),error=>error===sentinel)
 assert.equal(closed(),true)
 assert.equal(h.phase,'controller-login-username')
 assert.equal(h.attribution.at(-1).phase,'controller-login-username')
 assert.equal(JSON.stringify(h.attribution).includes(sentinel.message),false)
})
test('successful controller login leaves caller phase and original identity proof intact',async()=>{
 const {h}=loginPhaseHarness()
 await h.login()
 assert.equal(h.phase,'caller-phase')
 assert.equal(h.lastLocalIdentity.subject,h.c.subjects.control.alice)
 assert.deepEqual(h.attribution,[])
 assert.deepEqual(h.privateFailures,[])
})

// These observations never change the thrown error or the underlying wait.
test('finite navigation code and operation preserve the original rejection without private text',async()=>{
 const sentinel=Error('page.waitForURL: net::ERR_ABORTED at https://private.invalid/?credential=hidden')
 const originalMessage=sentinel.message,originalStack=sentinel.stack,row={}
 const observed=await observedResult(Promise.reject(sentinel),row,'destination')
 assert.equal(observed.error,sentinel);assert.equal(sentinel.message,originalMessage);assert.equal(sentinel.stack,originalStack)
 assert.equal(row.destination.error.operation,'page.waitForURL')
 assert.equal(row.destination.error.browserErrorCode,'ERR_ABORTED')
 assert.doesNotMatch(JSON.stringify(row),/private|credential|hidden|https:/)
})
test('URL wait and public view wait timeouts retain distinct API names without locators',()=>{
 for(const operation of ['page.waitForURL','locator.waitFor']){
  const error=Error(operation+': Timeout 10000ms exceeded.\nCall log: secret locator at https://private.invalid/?net::ERR_ABORTED');error.name='TimeoutError'
  const safe=finiteBrowserError(error)
  assert.equal(safe.name,'TimeoutError');assert.equal(safe.operation,operation);assert.equal(safe.browserErrorCode,'unknown')
  assert.doesNotMatch(JSON.stringify(safe),/secret|private|Call log|https:/)
 }
})
test('misleading, unknown or later-line error text never becomes an unbounded browser code',()=>{
 for(const message of ['https://private.invalid/?error=net::ERR_ABORTED','ordinary remote body net::ERR_ABORTED','page.waitForURL: net::ERR_UNREVIEWED_CODE','page.waitForURL: ordinary body\nnet::ERR_ABORTED']){
  const safe=finiteBrowserError(Error(message));assert.equal(safe.browserErrorCode,'unknown')
  assert.equal(safe.operation,message.startsWith('page.waitForURL:')?'page.waitForURL':'unknown')
  assert.doesNotMatch(JSON.stringify(safe),/private|ordinary|UNREVIEWED|https:/)
 }
})
test('closed target is a fixed browser observation without an inferred initiator',()=>{
 const safe=finiteBrowserError(Error('page.waitForURL: Target page, context or browser has been closed'))
 assert.equal(safe.operation,'page.waitForURL');assert.equal(safe.browserErrorCode,'TARGET_CLOSED')
 assert.equal(finiteBrowserError(Error('remote body Target page, context or browser has been closed')).browserErrorCode,'unknown')
 assert.equal(Object.hasOwn(safe,'initiator'),false)
})
test('actual persona catch preserves already-collected HTTP events before owned close',async()=>{
 const sentinel=Error('synthetic-private-persona'),{h,closed}=loginPhaseHarness()
 const event={key:'a',kind:'http',path:'/assets/fixture.js',status:503,gatewayCode:'proxy_cancelled'}
 h.events=[];h.login=async function(){this.events.push(event);throw sentinel}
 await assert.rejects(prepareEdgePersonas(h),error=>error===sentinel)
 assert.equal(closed(),true);assert.deepEqual(h.events,[event])
 assert.equal(JSON.stringify(h.attribution).includes(sentinel.message),false)
})

test('reviewed HTTP2 browser code retains its digit while future codes remain unknown',()=>{
 const known=finiteBrowserError(Error('page.waitForURL: net::ERR_HTTP2_PROTOCOL_ERROR at https://private.invalid/'))
 assert.equal(known.operation,'page.waitForURL');assert.equal(known.browserErrorCode,'ERR_HTTP2_PROTOCOL_ERROR')
 assert.equal(finiteBrowserError(Error('page.waitForURL: net::ERR_HTTP3_PRIVATE_CODE')).browserErrorCode,'unknown')
 assert.doesNotMatch(JSON.stringify(known),/private|https:/)
})
