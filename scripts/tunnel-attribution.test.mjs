import * as fs from 'node:fs/promises'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {test} from 'node:test'
import assert from 'node:assert/strict'
import vm from 'node:vm'
import {registerHooks} from 'node:module'
import {EventEmitter} from 'node:events'
import {requireContinuousStreams} from './runtime-env/tunnel-revocation.mjs'

test('pre-revocation evidence retains both edges without weakening the original thresholds',async()=>{
 const live={milliseconds:35000,wsCount:51,sseCount:51,wsClosed:false,sseErrors:0}
 const fixture=change=>({steps:[],streams:['a','b'].map(key=>({key,page:{evaluate:async()=>({...live,...(key==='a'?change:{})})}}))})
 const good=fixture({})
 await requireContinuousStreams(good,'role')
 assert.deepEqual(good.steps.map(row=>row.passed),[true,true])
 for(const change of [{milliseconds:34999},{wsCount:50},{sseCount:50},{wsClosed:true,wsClosedAt:12000},{sseErrors:1,sseClosedAt:11000},{sseCount:'private error'}]){
  const h=fixture(change)
  await assert.rejects(requireContinuousStreams(h,'role'),/35s before revocation/)
  assert.deepEqual(h.steps.map(row=>row.passed),[false,true])
  assert.equal(h.steps[0].metrics.wsClosedAt,change.wsClosedAt??null)
  assert.equal(h.steps[0].metrics.sseClosedAt,change.sseClosedAt??null)
  assert.doesNotMatch(JSON.stringify(h.steps),/private error/)
 }
})
import * as attribution from './runtime-env/tunnel-attribution.mjs'
import {hash,uuid} from './runtime-env/core.mjs'
import {gatewayProxyEvidence} from './runtime-env/tunnel-proxy-evidence.mjs'
import {finiteBrowserError,routeClass,observedResult} from './runtime-env/tunnel-attribution.mjs'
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

test('complete case reports helper screenshot failure and preserves the first error through finalization failures',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'starter-case-attribution-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 for(const fault of ['none','capture','report','close','report-and-close','blocked-report']){
  const evidence=join(root,fault);await fs.mkdir(evidence,{mode:0o700})
  const h=Object.assign(new TunnelBrowser(),{evidence,c:{authentication:'local'},d:{tunnel:{containers:[]},source:{commit:'synthetic'},build:{buildId:'synthetic',artifactSHA256:'synthetic'},instanceId:'synthetic',dataset:{datasetId:'synthetic'}},steps:[],events:[]})
  const first=Error('page.screenshot: Timeout 10000ms exceeded. private locator https://private.invalid/?token=hidden');first.name='TimeoutError';first.stack='TimeoutError: hidden\n at /owned/scripts/runtime-env/tunnel-onboarding.mjs:186:14\n at /owned/web/tests/tunnel.spec.js:22:95'
  const report=h.report.bind(h);let reportCalls=0,closed=0,workCalls=0
  h.report=async status=>{reportCalls++;await report(status);if(fault.includes('report'))throw Error('private report failed')}
  h.close=async()=>{closed++;if(fault.includes('close'))throw Error('private close failed')}
  if(fault==='capture')h.recordFailure=()=>{throw Error('private capture failed')}
  if(fault==='blocked-report')await fs.mkdir(join(evidence,'tunnel-browser.json'))
  await assert.rejects(h.runReportedCase(async()=>{workCalls++;throw first}),error=>error===first)
  assert.equal(workCalls,1);assert.equal(reportCalls,1);assert.equal(closed,1)
  const ordinary=fault==='blocked-report'?{status:'failed',attribution:h.attribution}:JSON.parse(await fs.readFile(join(evidence,'tunnel-browser.json'),'utf8'))
  assert.equal(ordinary.status,'failed');const body=ordinary.attribution.find(x=>x.phase==='case-body')
  assert.equal(body.error.operation,'page.screenshot');assert.deepEqual(body.error.locations,[{file:'tunnel-onboarding.mjs',line:186,column:14},{file:'tunnel.spec.js',line:22,column:95}])
  assert.equal(ordinary.attribution.some(x=>x.phase==='case-report'),fault.includes('report'))
  assert.equal(ordinary.attribution.some(x=>x.phase==='case-close'),fault.includes('close'))
  assert.equal(ordinary.attribution.some(x=>x.phase==='case-capture'),fault==='capture')
  assert.equal(ordinary.attribution.some(x=>x.phase==='case-publication'),fault==='blocked-report')
  assert.doesNotMatch(JSON.stringify(ordinary),/private|hidden|https:|locator|token=/)
 }
})

test('successful case cannot pass report or close failure; publication failure never masks the original error',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'starter-case-finalization-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 for(const fault of ['none','report','close','publication']){
  const evidence=join(root,fault);await fs.mkdir(evidence,{mode:0o700});const sentinel=Error('private first error')
  const h=Object.assign(new TunnelBrowser(),{evidence,c:{authentication:'local'},d:{tunnel:{containers:[]},source:{},build:{},dataset:{}},steps:[],events:[]});let closed=0
  const report=h.report.bind(h);h.report=async status=>{await report(status);if(fault==='report')throw sentinel}
  h.close=async()=>{closed++;if(fault==='close')throw sentinel;if(fault==='publication'){await fs.unlink(join(evidence,'tunnel-browser.json'));await fs.mkdir(join(evidence,'tunnel-browser.json'))}}
  if(fault==='none')await h.runReportedCase(async()=>{})
  else await assert.rejects(h.runReportedCase(async()=>{if(fault==='publication')throw sentinel}),e=>e===sentinel)
  assert.equal(closed,1)
  if(fault!=='publication')assert.equal(JSON.parse(await fs.readFile(join(evidence,'tunnel-browser.json'),'utf8')).status,fault==='none'?'passed':'failed')
 }
})

test('actual OIDC revocation case callbacks preserve their first error and close after report failure',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'starter-revocation-entry-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const target=join(root,'target.json');await fs.writeFile(target,'{}',{mode:0o600})
 const previousTarget=process.env.STARTER_E2E_TARGET,connect=TunnelBrowser.connect
 const registration=Symbol.for('starter.acceptance.revocation-registration'),cases=[]
 const spec=new URL('../web/tests/tunnel-oidc.spec.js',import.meta.url)
 globalThis[registration]=(title,work)=>cases.push({title,work})
 const hooks=registerHooks({
  resolve(name,context,next){return name==='@playwright/test'&&context.parentURL?.startsWith(spec.href)?{url:'starter-test:revocation-registration',shortCircuit:true}:next(name,context)},
  load(url,context,next){return url==='starter-test:revocation-registration'?{format:'module',source:"export const test=globalThis[Symbol.for('starter.acceptance.revocation-registration')]",shortCircuit:true}:next(url,context)}
 })
 let current
 try{
  process.env.STARTER_E2E_TARGET=target;TunnelBrowser.connect=async()=>current
  await import(spec.href+'?entry-regression='+uuid())
  const revocations=cases.filter(c=>/^tunnel live (role|membership|account|logout|expiry|database|provider) revocation /.test(c.title))
  assert.equal(revocations.length,1)
  for(const [index,c] of revocations.entries())for(const fault of ['report','close']){
   const evidence=join(root,index+'-'+fault);await fs.mkdir(evidence,{mode:0o700})
   const first=Error('page.click: original-private-canary https://private.invalid/?token=secret')
   first.stack='Error: original-private-canary\n at /owned/scripts/runtime-env/tunnel-browser.mjs:132:7'
   const h=Object.assign(new TunnelBrowser(),{evidence,c:{authentication:'local'},d:{tunnel:{containers:[]},source:{commit:'synthetic'},build:{buildId:'synthetic',artifactSHA256:'synthetic'},dataset:{}},steps:[],events:[]})
   let loginCalls=0,closeCalls=0;const report=h.report.bind(h)
   h.login=async()=>{loginCalls++;throw first}
   h.report=async status=>{await report(status);if(fault==='report')throw Error('private reporting error')}
   h.close=async()=>{closeCalls++;if(fault==='close')throw Error('private closing error')}
   current=h
   await assert.rejects(c.work({playwright:{chromium:{}}}),error=>error===first)
   assert.equal(loginCalls,1);assert.equal(closeCalls,1)
   const ordinary=JSON.parse(await fs.readFile(join(evidence,'tunnel-browser.json'),'utf8'))
   assert.equal(ordinary.status,'failed');assert.ok(ordinary.attribution.some(row=>row.phase==='case-body'))
   assert.doesNotMatch(JSON.stringify(ordinary),/original-private-canary|private\.invalid|token=secret|private reporting|private closing/)
   const progress=JSON.parse(await fs.readFile(join(evidence,'tunnel-browser-progress.json'),'utf8'))
   assert.equal(progress.phase,'controller-login');assert.equal(progress.buildId,'synthetic')
  }
 }finally{
  hooks.deregister();delete globalThis[registration];TunnelBrowser.connect=connect
  if(previousTarget===undefined)delete process.env.STARTER_E2E_TARGET;else process.env.STARTER_E2E_TARGET=previousTarget
 }
})

test('finite screenshot and cold locations reject accessor text, URL and forged or unbounded source locations',()=>{
 const e=Error('page.screenshot: secret https://private.invalid/');e.stack='Error: secret\n at /owned/web/tests/tunnel-oidc.spec.js:7:21\n at /owned/scripts/runtime-env/tunnel-onboarding.mjs:186:14'
 assert.equal(finiteBrowserError(e).operation,'page.screenshot');assert.equal(finiteBrowserError(e).locations.length,2)
 let reads=0;const getters=Object.defineProperties({},Object.fromEntries(['name','message','stack'].map(k=>[k,{get(){reads++;return 'private https://private.invalid/'}}])))
 assert.deepEqual(finiteBrowserError(getters),{name:'other',locations:[],operation:'unknown',browserErrorCode:'unknown'});assert.equal(reads,0)
 const native=Object.defineProperties(Error(),{name:{get(){reads++;return 'TimeoutError'}},message:{get(){reads++;return 'private'}}});assert.equal(finiteBrowserError(native).locations.length,0);assert.equal(reads,0)
 for(const stack of ['Error: /owned/scripts/runtime-env/tunnel-onboarding.mjs:1:2','at /owned/scripts/runtime-env/fake-tunnel-onboarding.mjs:1:2','at /owned/foreign/tunnel-onboarding.mjs:1:2','at https://private.invalid/scripts/runtime-env/tunnel-onboarding.mjs:1:2','at /owned/scripts/runtime-env/tunnel-onboarding.mjs:0:2','at /owned/scripts/runtime-env/tunnel-onboarding.mjs:1000001:2','at /owned/web/tests/tunnel-oidc.spec.js:1:1000001','at /owned/web/tests/tunnel-oidc.spec.js?private=hidden:1:2']){
  e.stack=stack;assert.deepEqual(finiteBrowserError(e).locations,[]);assert.doesNotMatch(JSON.stringify(finiteBrowserError(e)),/private|hidden|https:/)
 }
 e.stack=Array.from({length:12},()=> ' at C:\\owned\\scripts\\runtime-env\\tunnel-onboarding.mjs:186:14').join('\n');assert.equal(finiteBrowserError(e).locations.length,8)
})

test('actual cold initial page records exact edge launch or login wait and rethrows the same error',async()=>{
 for(const key of ['a','b'])for(const phase of ['cold-initial-launch','cold-initial-login-wait','cold-initial-login-observation']){
  const sentinel=Error('locator.waitFor: private login content');sentinel.name='TimeoutError'
  const h=Object.assign(new TunnelBrowser(),{caseKey:'cold'});let waits=0,observed=0
  h.launch=async actual=>{assert.equal(actual,key);if(phase==='cold-initial-launch')throw sentinel;return {getByRole:()=>({waitFor:async()=>{waits++;if(phase==='cold-initial-login-wait')throw sentinel}})}}
  h.observeCold=async()=>{observed++;throw sentinel}
  await assert.rejects(h.initialColdPage(key),error=>error===sentinel)
  assert.equal(waits,phase==='cold-initial-launch'?0:1);assert.equal(observed,phase==='cold-initial-login-observation'?1:0)
  assert.equal(h.attribution.at(-1).pageKey,key+'-application');assert.equal(h.attribution.at(-1).phase,phase)
  assert.doesNotMatch(JSON.stringify(h.attribution),/private|login content/)
 }
 const page={getByRole:()=>({waitFor:async()=>{}})},h=new TunnelBrowser();let observed=0
 h.launch=async()=>page;h.observeCold=async(key,actual,phase)=>{observed++;assert.equal(actual,page);assert.equal(phase,'first login control visible')}
 assert.equal(await h.initialColdPage('a'),page);assert.equal(observed,1);assert.deepEqual(h.attribution,[])
})


function personaPageFixture({fault = 'heading', snapshot = 'normal', visibility = 'visible', hasRects = true, headingText} = {}) {
 const id='00000000-0000-4000-8000-000000000003',sentinel=Error('locator.waitFor: hidden https://private.invalid/?code=secret')
 sentinel.name='TimeoutError';sentinel.stack='TimeoutError: hidden\n at /owned/scripts/runtime-env/tunnel-personas.mjs:51:82'
 const pages={},counters={closed:0,domReads:0,forbiddenReads:0},origins={control:'https://control.fixture.test',a:'https://a.fixture.test',b:'https://b.fixture.test',idp:'https://idp.fixture.test'}
 const request=(origin,path='/api/starter/me',method='GET')=>Object.defineProperties({url:()=>origin+path,method:()=>method},{headers:{get(){counters.forbiddenReads++;throw Error('secret')}},postData:{get(){counters.forbiddenReads++;throw Error('secret')}}})
 const makePage=key=>{
  const page=new EventEmitter(),heading={textContent:headingText||(key==='b'?'我的账号':'工作台'),getClientRects:()=>hasRects?[{}]:[]},document={readyState:'complete',querySelector:selector=>selector==='main h1'?heading:null,querySelectorAll:selector=>selector.includes('main h1')?[heading]:selector==='[role=alert]'?[{getClientRects:()=>hasRects?[{}]:[]}]:[]}
  page.url=()=>origins[key]+'/#/starter/account?credential=secret'
  page.getByRole=role=>role==='main'?{getByRole:()=>({waitFor:async()=>{if(key==='b'&&fault==='heading')throw sentinel}})}:{click:async()=>{
   for(const bad of [request('https://private.invalid'),request(origins[key],'/api/starter/me?token=secret'),request(origins[key],'/api/starter/me','POST'),request(origins[key],'/api/starter/me/extra')])page.emit('request',bad)
   for(let i=0;i<11;i++){const req=request(origins[key],i%2?'/api/starter/capabilities':'/api/starter/me');page.emit('request',req);page.emit('response',{request:()=>req,status:()=>i===0?503:200});if(i%2)page.emit('requestfailed',req);else page.emit('requestfinished',req)}
  }}
  page.waitForURL=async()=>{}
  page.evaluate=async(fn,arg)=>{
   if(String(fn).includes('fetch('))return {status:200,body:{data:{account:{id},tenantRoles:[]}}}
   counters.domReads++
   if(snapshot==='reject')throw Error('private snapshot failed')
   if(snapshot==='timeout')return new Promise(()=>{})
   if(snapshot==='getters')return Object.defineProperties({},{documentReady:{get(){counters.forbiddenReads++;return 'secret'}},workbenchHeading:{get(){counters.forbiddenReads++;return true}}})
   return vm.runInNewContext('('+fn.toString()+')',{document,location:{hash:'#/starter/account?code=secret'},getComputedStyle:()=>{if(visibility==='throw')throw Error('private computed style failure');return {visibility}}})(arg)
  }
  return page
 }
 const context={addInitScript:async()=>{},setDefaultTimeout:()=>{},newPage:async()=>({}),close:async()=>{counters.closed++}}
 const h=Object.assign(new TunnelBrowser(),{caseKey:'cold',c:{origins,subjects:{a:{alice:'gva:'+id},b:{alice:'gva:'+id}}},browser:{newContext:async()=>context},steps:[],events:[],login:async()=>{},launch:async key=>{const page=makePage(key);pages[key]=page;return page}})
 return {h,pages,counters,sentinel,request,origins,context}
}

test('actual persona failure publishes one bounded pre-close B observation in ordinary report and preserves the first error',async t=>{
 const dir=await fs.mkdtemp(join(tmpdir(),'starter-persona-failure-'));t.after(()=>fs.rm(dir,{recursive:true,force:true}))
 const {h,pages,counters,sentinel}=personaPageFixture();h.evidence=dir;h.d={tunnel:{containers:[]},source:{},build:{},dataset:{}};h.close=async()=>{}
 await assert.rejects(h.runReportedCase(()=>prepareEdgePersonas(h)),e=>e===sentinel)
 const ordinary=JSON.parse(await fs.readFile(join(dir,'tunnel-browser.json'),'utf8')),views=ordinary.attribution.filter(v=>v.phase==='edge-persona-failure-view')
 assert.equal(ordinary.status,'failed');assert.equal(counters.closed,1);assert.equal(views.length,1)
 const row=views[0];assert.equal(row.pageKey,'b-application');assert.equal(row.status,'recorded');assert.equal(row.origin,'b');assert.equal(row.hashRoute,'account');assert.equal(row.documentReady,'complete');assert.equal(row.workbenchHeading,false);assert.equal(row.accountHeading,true);assert.equal(row.visibleAlerts,1)
 assert.equal(row.requests.length,8);assert.equal(row.requests[0].status,503);assert.equal(row.requests[0].finished,true);assert.equal(row.requests[1].failed,true)
 assert.equal(counters.domReads,1);assert.equal(counters.forbiddenReads,0)
 for(const page of Object.values(pages))for(const event of ['request','response','requestfinished','requestfailed'])assert.equal(page.listenerCount(event),0)
 assert.doesNotMatch(JSON.stringify(ordinary),/secret|credential|https:|private.invalid|locator.waitFor:/)
 assert.deepEqual(ordinary.attribution.find(v=>v.phase==='edge-persona-callback').error.locations,[{file:'tunnel-personas.mjs',line:51,column:82}])
})

test('successful original persona helper only detaches listeners and adds no failure DOM read',async()=>{
 const {h,pages,counters}=personaPageFixture({fault:'none'})
 await prepareEdgePersonas(h)
 assert.equal(counters.domReads,0);assert.equal(counters.closed,1);assert.deepEqual(h.attribution,[])
 for(const page of Object.values(pages))for(const event of ['request','response','requestfinished','requestfailed'])assert.equal(page.listenerCount(event),0)
})

for(const snapshot of ['reject','timeout','getters'])test(`persona snapshot ${snapshot} remains unavailable without changing original failure or owned close`,async()=>{
 const {h,counters,sentinel}=personaPageFixture({snapshot});await assert.rejects(prepareEdgePersonas(h),e=>e===sentinel)
 const row=h.attribution.find(v=>v.phase==='edge-persona-failure-view')
 assert.equal(row.status,'unavailable');assert.equal(row.workbenchHeading,null);assert.equal(row.accountHeading,null);assert.equal(row.visibleAlerts,null);assert.equal(counters.closed,1);assert.equal(counters.forbiddenReads,0)
 assert.doesNotMatch(JSON.stringify(h.attribution),/secret|private snapshot|credential|https:/)
})

test('persona collection failure never replaces the original error or skips close',async()=>{
 const {h,counters,sentinel}=personaPageFixture();h.recordFailure=()=>{throw Error('private capture failure')}
 await assert.rejects(prepareEdgePersonas(h),e=>e===sentinel);assert.equal(counters.closed,1)
})

test('persona request producer has exact page origin/path capacity and never reads secrets or records invalid status',()=>{
 assert.equal(typeof attribution.observePersonaRequests,'function')
 const page=new EventEmitter(),watch=attribution.observePersonaRequests(page,'https://b.fixture.test');let secretReads=0
 const req={method:()=> 'GET',url:()=> 'https://b.fixture.test/api/starter/me',headers(){secretReads++;throw Error('secret')},postData(){secretReads++;throw Error('secret')}}
 page.emit('request',req);page.emit('response',{request:()=>req,status:()=>9000});page.emit('requestfinished',req)
 assert.deepEqual(watch.read().requests,[{endpoint:'me',relativeMS:watch.read().requests[0].relativeMS,status:null,finished:true,failed:false}])
 watch.detach();watch.detach();const before=watch.read();page.emit('request',req);assert.deepEqual(watch.read(),before);assert.equal(secretReads,0)
 for(const event of ['request','response','requestfinished','requestfailed'])assert.equal(page.listenerCount(event),0)
})


test('only fixed account route and exact persona source path are added to finite classifiers',()=>{
 assert.equal(routeClass('#/starter/account?credential=secret'),'account')
 for(const hash of ['#/starter/account/foreign?secret','https://private.invalid/#/starter/account','#/starter/accounts'])assert.equal(routeClass(hash),'other')
 const error=Error('secret');error.stack='Error: secret\n at /owned/scripts/runtime-env/tunnel-personas.mjs:51:82'
 assert.deepEqual(finiteBrowserError(error).locations,[{file:'tunnel-personas.mjs',line:51,column:82}])
 for(const line of ['at /owned/foreign/tunnel-personas.mjs:51:82','at https://private.invalid/scripts/runtime-env/tunnel-personas.mjs:51:82','at /owned/scripts/runtime-env/tunnel-personas.mjs?secret:51:82','at /owned/scripts/runtime-env/tunnel-personas.mjs:0:82']){error.stack=line;assert.deepEqual(finiteBrowserError(error).locations,[])}
})

test('persona snapshot exposes only fixed IdP/callback/location classes and validated scalar observations',async()=>{
 for(const [url,origin,pathClass]of [['https://idp.fixture.test/realms/secret/login-actions/authenticate?session_code=secret','idp','idp'],['https://b.fixture.test/api/starter/auth/oidc/private-id/callback?code=secret','b','callback']]){
  const view={documentReady:'complete',hashRoute:'other',workbenchHeading:false,accountHeading:false,visibleAlerts:0},page={url:()=>url,evaluate:async()=>view}
  const row=await attribution.personaFailureView(page,{idp:'https://idp.fixture.test',b:'https://b.fixture.test'})
  assert.equal(row.status,'recorded');assert.equal(row.origin,origin);assert.equal(row.pathClass,pathClass);assert.equal(row.requestsStatus,'unavailable')
  assert.doesNotMatch(JSON.stringify(row),/secret|private-id|https:|session_code|code=/)
 }
 const page={url:()=> 'https://private.invalid/?token=secret',evaluate:async()=>({documentReady:'secret',workbenchHeading:'secret',accountHeading:900,visibleAlerts:1e9,hashRoute:'private-route'})}
 const row=await attribution.personaFailureView(page,{});assert.equal(row.status,'unavailable');assert.equal(row.origin,'other');assert.equal(row.workbenchHeading,null);assert.equal(row.visibleAlerts,null)
 assert.doesNotMatch(JSON.stringify(row),/secret|private|https:/)
})

test('secondary context close failure is recorded but does not replace an existing persona error or become success',async()=>{
 for(const fault of ['heading','none']){
  const {h,context,counters,sentinel}=personaPageFixture({fault}),closeError=Error('secret close failure')
  context.close=async()=>{counters.closed++;throw closeError}
  await assert.rejects(prepareEdgePersonas(h),e=>e===(fault==='heading'?sentinel:closeError));assert.equal(counters.closed,1)
  assert.equal(h.attribution.some(row=>row.phase==='edge-persona-close'),true);assert.doesNotMatch(JSON.stringify(h.attribution),/secret close failure/)
 }
})

test('failed request observation attaches no surviving listeners and cannot abort persona work',async()=>{
 const {h,pages,counters,sentinel}=personaPageFixture(),original=h.launch
 h.launch=async function(...args){const page=await original.apply(this,args),on=page.on;page.on=function(event,listener){if(event==='response')throw Error('secret listener failure');return on.call(this,event,listener)};return page}
 await assert.rejects(prepareEdgePersonas(h),e=>e===sentinel)
 const row=h.attribution.find(v=>v.phase==='edge-persona-failure-view');assert.equal(row.requestsStatus,'unavailable');assert.equal(counters.closed,1)
 for(const page of Object.values(pages))for(const event of ['request','response','requestfinished','requestfailed'])assert.equal(page.listenerCount(event),0)
})


for(const visibility of ['hidden','collapse'])test(`actual failure closure excludes ${visibility} headings and alerts even with layout rectangles`,async()=>{
 for(const headingText of ['工作台','我的账号']){
  const {h,sentinel}=personaPageFixture({visibility,headingText});await assert.rejects(prepareEdgePersonas(h),e=>e===sentinel)
  const row=h.attribution.find(v=>v.phase==='edge-persona-failure-view')
  assert.equal(row.status,'recorded');assert.equal(row.workbenchHeading,false);assert.equal(row.accountHeading,false);assert.equal(row.visibleAlerts,0)
 }
})

test('actual failure closure keeps visible positive observations and excludes display-none rectangles',async()=>{
 for(const headingText of ['工作台','我的账号'])for(const hasRects of [true,false]){
  const {h,sentinel}=personaPageFixture({visibility:'visible',headingText,hasRects});await assert.rejects(prepareEdgePersonas(h),e=>e===sentinel)
  const row=h.attribution.find(v=>v.phase==='edge-persona-failure-view')
  assert.equal(row.status,'recorded');assert.equal(row.workbenchHeading,hasRects&&headingText==='工作台');assert.equal(row.accountHeading,hasRects&&headingText==='我的账号');assert.equal(row.visibleAlerts,hasRects?1:0)
 }
})

test('computed style throw or unknown value preserves unavailable nulls and the primary error',async()=>{
 for(const visibility of ['throw','private-unknown-style']){
  const {h,sentinel,counters}=personaPageFixture({visibility});await assert.rejects(prepareEdgePersonas(h),e=>e===sentinel)
  const row=h.attribution.find(v=>v.phase==='edge-persona-failure-view')
  assert.equal(row.status,'unavailable');assert.equal(row.workbenchHeading,null);assert.equal(row.accountHeading,null);assert.equal(row.visibleAlerts,null);assert.equal(counters.closed,1)
  assert.doesNotMatch(JSON.stringify(h.attribution),/private-unknown-style|private computed style failure/)
 }
})

test('finite health proof location uses only its exact existing-driver filename and bounded line',()=>{
 const e=Error('locator.waitFor: hidden https://private.invalid/?secret=hidden')
 e.stack='Error: hidden\n at /owned/scripts/runtime-env/tunnel-health.mjs:88:14'
 assert.deepEqual(finiteBrowserError(e),{name:'Error',locations:[{file:'tunnel-health.mjs',line:88,column:14}],operation:'locator.waitFor',browserErrorCode:'unknown'})
 for(const file of ['tunnel-health-extra.mjs','tunnel-health.mjs?private=hidden','tunnel-health.mjs:0','tunnel-health.mjs:1000001']){
  e.stack='Error: hidden\n at /owned/scripts/runtime-env/'+file+':88:14'
  assert.deepEqual(finiteBrowserError(e).locations,[])
 }
})

async function proxyFixture(t,component='starter-control'){
 const home=await fs.mkdtemp(join(tmpdir(),'starter-proxy-evidence-'))
 t.after(()=>fs.rm(home,{recursive:true,force:true}))
 const instanceId=uuid(),root=join(home,'instances',instanceId),runId=uuid(),datasetId=uuid(),buildId=uuid()
 const source={commit:'a'.repeat(40),sourceHash:hash('source'),dirty:false},artifactSHA256=hash('artifact')
 const controlBuildProof={instanceId,buildId,sourceHash:source.sourceHash,revision:source.commit}
 const started={instanceId,root,runId,allocationId:uuid(),managerId:uuid(),task:'test',mode:'test',state:'ready',
  targetKind:'tunnel-topology',source,build:{buildId,artifactSHA256,source},dataset:{datasetId},activeBuildId:buildId}
 const closed={...structuredClone(started),state:'destroyed',tunnel:{controlBuildProof,logEvidence:[]}}
 const result={instanceId,runId,datasetId,sourceCommit:source.commit,source,buildId,artifactSHA256,status:'failed',cleanup:'success',error:'original failure'}
 const dir=join(root,'runtime'),path=join(dir,'tunnel-'+component+'-'+uuid()+'.log')
 await fs.mkdir(dir,{recursive:true,mode:0o700})
 const event={level:'info',caller:'runtime/runtime.go:125',msg:'tunnel_event',kind:'gateway_proxy_failed',reason:'transport_failure',
  request_id:uuid(),proxy_error_class:'cancelled',request_context:'active',root_context:'active',lease_state:'active',lease_reason:'unknown',
  transport_operation:'stream_read',session_context:'active',stream_context:'cancelled',connection_error_class:'eof',
  upstream_dial_state:'connected',upstream_first_read_error_class:'eof',upstream_first_write_error_class:'none',upstream_first_io_operation:'read',upstream_local_close_state:'not_started'}
 async function write(rows){
  const bytes=Buffer.from(rows.map(row=>'2026-12-16T13:34:08.604123456Z '+JSON.stringify(row)+'\n').join(''))
  await fs.writeFile(path,bytes,{mode:0o600})
  const ref={key:component,path,bytes:bytes.length,sha256:hash(bytes)}
  closed.tunnel.logEvidence=[ref]
  return ref
 }
 const ref=await write([event])
 return {project:()=>gatewayProxyEvidence(home,started,closed,result),home,started,closed,result,event,write,ref}
}

test('gateway projection keeps only the controller ID and finite ModuleEvent fields after execution failure',async t=>{
 const {project,event,write,result}=await proxyFixture(t)
 const prior=structuredClone(result)
 const secret='private-canary'
 await write([{...event,kind:'other',request_id:uuid()},{...event,message:secret,stack:secret,url:'https://private.invalid/?q='+secret,
  token:secret,cookie:secret,password:secret,dsn:secret,extension:{nested:secret},stream_context:[secret],lease_reason:secret,
  upstream_dial_state:secret,upstream_first_read_error_class:secret,upstream_first_write_error_class:secret,upstream_first_io_operation:secret,upstream_local_close_state:secret}])
 assert.deepEqual(await project(),{status:'available',events:[{requestID:event.request_id,proxyErrorClass:'cancelled',
  requestContext:'active',rootContext:'active',leaseState:'active',leaseReason:'unknown',transportOperation:'stream_read',
  sessionContext:'active',streamContext:'unknown',connectionErrorClass:'eof',upstreamDialState:'unknown',
  upstreamFirstReadErrorClass:'unknown',upstreamFirstWriteErrorClass:'unknown',upstreamFirstIOOperation:'unknown',upstreamLocalCloseState:'unknown'}]})
 assert.deepEqual(result,prior)
})

test('gateway projection rejects another allocation, source, build, dataset or controller proof',async t=>{
 const {project,closed}=await proxyFixture(t)
 for(const [obj,key] of [[closed,'instanceId'],[closed,'allocationId'],[closed,'managerId'],[closed,'runId'],[closed.dataset,'datasetId'],
  [closed.source,'sourceHash'],[closed.source,'commit'],[closed,'activeBuildId'],[closed.build,'buildId'],[closed.build,'artifactSHA256'],
  [closed.tunnel.controlBuildProof,'instanceId'],[closed.tunnel.controlBuildProof,'sourceHash'],[closed.tunnel.controlBuildProof,'buildId']]){
  const saved=obj[key];obj[key]=uuid()
  assert.deepEqual(await project(),{status:'unavailable',reason:'identity'},key)
  obj[key]=saved
 }
})

test('gateway projection requires one private ordinary managed file with the original size and digest',async t=>{
 const {project,ref,closed}=await proxyFixture(t)
 const original=ref.path,other=join(closed.root,'other.log')
 await fs.rename(original,other)
 assert.equal((await project()).reason,'missing')
 ref.path=other
 assert.equal((await project()).reason,'unsafe-log')
 ref.path=original
 await fs.symlink(other,original)
 assert.equal((await project()).reason,'unsafe-log')
 await fs.unlink(original)
 await fs.rename(other,original)
 await fs.link(original,other)
 assert.equal((await project()).reason,'unsafe-log')
 await fs.unlink(other)
 await fs.chmod(original,0o644)
 assert.equal((await project()).reason,'unsafe-log')
 await fs.chmod(original,0o600)
 ref.bytes++
 assert.equal((await project()).reason,'integrity')
 ref.bytes--
 ref.sha256=hash('different')
 assert.equal((await project()).reason,'integrity')
})

test('gateway projection never infers a match from a header, unrelated row, absent log or duplicate UUID',async t=>{
 const {project,write,event,closed}=await proxyFixture(t)
 closed.tunnel.logEvidence.push({...closed.tunnel.logEvidence[0]})
 assert.equal((await project()).reason,'ambiguous')
 closed.tunnel.logEvidence=[]
 assert.equal((await project()).reason,'missing')
 await write([{...event,msg:'request',header:event.request_id},{...event,caller:'other/file.go:12'},
  {...event,kind:'gateway_rejected',request_id:uuid()}])
 assert.deepEqual(await project(),{status:'unavailable',reason:'no-event'})
 await write([{...event,request_id:'not-an-id',header:event.request_id}])
 assert.equal((await project()).reason,'invalid-event')
 await write([event,{...event,lease_state:'ended'}])
 assert.deepEqual(await project(),{status:'unavailable',reason:'ambiguous'})
 await write([event,{...event,kind:'gateway_rejected'}])
 assert.equal((await project()).reason,'ambiguous')
})

test('gateway projection preserves only whitelisted upstream finite fields and rejects ASCII canaries',async t=>{
 const {project,event,write}=await proxyFixture(t)
 const canary='PRIVATE_ASCII_CANARY'
 await write([{...event,upstream_dial_state:'in_flight',upstream_first_read_error_class:'credit',upstream_first_write_error_class:'cancelled',upstream_first_io_operation:'write',upstream_local_close_state:'started',unknown_extension:canary}])
 const r=await project()
 assert.equal(r.status,'available')
 assert.equal(r.events[0].upstreamDialState,'in_flight')
 assert.equal(r.events[0].upstreamFirstReadErrorClass,'credit')
 assert.equal(r.events[0].upstreamFirstWriteErrorClass,'cancelled')
 assert.equal(r.events[0].upstreamFirstIOOperation,'write')
 assert.equal(r.events[0].upstreamLocalCloseState,'started')
 assert.ok(!JSON.stringify(r).includes(canary))
 const bad=''
 await write([{...event,upstream_dial_state:canary,upstream_first_read_error_class:canary,upstream_first_write_error_class:canary,upstream_first_io_operation:canary,upstream_local_close_state:canary}])
 const rejected=await project()
 assert.deepEqual([rejected.events[0].upstreamDialState,rejected.events[0].upstreamFirstReadErrorClass,rejected.events[0].upstreamFirstWriteErrorClass,rejected.events[0].upstreamFirstIOOperation,rejected.events[0].upstreamLocalCloseState],['unknown','unknown','unknown','unknown','unknown'])
 assert.ok(!JSON.stringify(rejected).includes(canary))
 await write([{...event,upstream_dial_state:bad,upstream_first_read_error_class:bad,upstream_first_write_error_class:bad,upstream_first_io_operation:bad,upstream_local_close_state:bad}])
 const missing=await project()
 assert.deepEqual([missing.events[0].upstreamDialState,missing.events[0].upstreamFirstReadErrorClass,missing.events[0].upstreamFirstWriteErrorClass,missing.events[0].upstreamFirstIOOperation,missing.events[0].upstreamLocalCloseState],['unknown','unknown','unknown','unknown','unknown'])
})
test('gateway projection refuses excess input and output without reporting a partial match',async t=>{
 const {project,event,write,ref}=await proxyFixture(t)
 ref.bytes=4*1024*1024+1
 assert.equal((await project()).reason,'limit')
 await write([{...event,message:'x'.repeat(65536)}])
 assert.equal((await project()).reason,'limit')
 await write(Array.from({length:32},()=>({...event,request_id:uuid()})))
 assert.equal((await project()).events.length,32)
 await write(Array.from({length:33},()=>({...event,request_id:uuid()})))
 assert.deepEqual(await project(),{status:'unavailable',reason:'limit'})
})

test('unified logout observer projects fixed fields and never publishes raw state or URL canaries',async t=>{
 const {createLogoutObserver}=await import('./runtime-env/tunnel-unified-logout.mjs')
 const root=await fs.mkdtemp(join(tmpdir(),'starter-unified-logout-canary-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const origins={control:'https://control.canary.test:8443',a:'https://a.canary.test:8443',b:'https://b.canary.test:8443',idp:'https://idp.canary.test:8443'}
 const issuer=origins.idp+'/realms/canary'
 const canaryState='CANARY_RAW_STATE_ABCDEFGHIJKLMNOPQRSTUVWXYZ'
 const canaryNonce='CANARY_NONCE_PRIVATE_VALUE_123456789'
 assert.equal(canaryState.length,43,'synthetic canary state length')
 const context=new EventEmitter()
 const observer=createLogoutObserver(context,issuer,origins)
 const request=({method='GET',url,postData,isNavigationRequest=true})=>({method:()=>method,url:()=>url,postData:()=>postData,isNavigationRequest:()=>isNavigationRequest})
 context.emit('request',request({method:'POST',url:issuer+'/login-actions/authenticate?execution=1',postData:'password=synthetic-password'}))
 context.emit('request',request({url:issuer+'/protocol/openid-connect/logout?client_id=starter-tunnel-a&post_logout_redirect_uri='+encodeURIComponent(origins.a+'/api/starter/auth/logout/callback')+'&state='+canaryState+'&nonce='+canaryNonce}))
 context.emit('request',request({url:origins.a+'/api/starter/auth/logout/callback?state='+canaryState}))
 context.emit('request',request({url:origins.a+'/api/starter/auth/logout/callback?state='+canaryState+'&nonce='+canaryNonce}))
 const summary=observer.summary()
 observer.close()
 assert.equal(summary.passwordPosts,1)
 assert.equal(summary.logoutNavigations.length,1)
 assert.equal(summary.logoutNavigations[0].origin,'idp')
 assert.equal(summary.logoutNavigations[0].path,'protocol/openid-connect/logout')
 assert.equal(summary.logoutNavigations[0].hasClientId,true)
 assert.equal(summary.logoutNavigations[0].hasState,true)
 assert.equal(summary.logoutNavigations[0].stateLength,43)
 assert.equal(summary.logoutNavigations[0].hasIdTokenHint,false)
 assert.equal(summary.logoutNavigations[0].postLogoutRedirectUriMatches,true)
 assert.equal(summary.logoutNavigations[0].unknownParamCount,1)
 assert.equal(summary.callbacks.length,2)
 for(const callback of summary.callbacks){
  assert.equal(callback.origin,'a');assert.equal(callback.path,'logout-callback');assert.equal(callback.hasState,true);assert.equal(callback.stateLength,43);assert.equal(callback.queryKeys.length,1);assert.equal(callback.queryKeys[0],'state')
 }
 assert.equal(summary.callbacks[0].unknownQueryCount,0);assert.equal(summary.callbacks[1].unknownQueryCount,1)
 const serialized=JSON.stringify(summary)
 assert.equal(serialized.includes(canaryState),false);assert.equal(serialized.includes(canaryNonce),false);assert.equal(serialized.includes('synthetic-password'),false)
 const successError='unified logout failed '+JSON.stringify(summary.callbacks)
 assert.equal(successError.includes(canaryState),false);assert.equal(successError.includes(canaryNonce),false)
 const safe=finiteBrowserError(Error('page.waitForURL: https://edge-a.tunnel.test:8443/#/login?state='+canaryState+'&nonce='+canaryNonce))
 assert.doesNotMatch(JSON.stringify(safe),new RegExp(canaryState+'|'+canaryNonce))
 for(const fault of ['success','failure']){
  const evidence=join(root,fault);await fs.mkdir(evidence,{mode:0o700})
  const h=Object.assign(new TunnelBrowser(),{evidence,caseKey:'unified-logout',c:{authentication:'oidc'},d:{tunnel:{containers:[]},source:{commit:'05a80f9a',sourceHash:'canaryhash',dirty:false},build:{buildId:'canary',artifactSHA256:'canary'},instanceId:'canary',dataset:{datasetId:'canary'}},steps:[{step:'synthetic canary',passed:true,log:summary}],events:[],attribution:[],coldObservations:[],privateFailures:[]})
  h.close=async()=>{}
  if(fault==='success')await h.runReportedCase(async()=>{})
  else await assert.rejects(h.runReportedCase(async()=>{throw new Error('unified logout returned failure; callbacks='+JSON.stringify(summary.callbacks))}),/unified logout returned failure/)
  for(const name of ['tunnel-browser.json','tunnel-browser-private-errors.json']){
   const raw=await fs.readFile(join(evidence,name),'utf8')
   assert.equal(raw.includes(canaryState),false,name);assert.equal(raw.includes(canaryNonce),false,name);assert.equal(raw.includes('synthetic-password'),false,name)
   assert.equal(raw.includes('state='+canaryState),false,name)
  }
  const ordinary=JSON.parse(await fs.readFile(join(evidence,'tunnel-browser.json'),'utf8'))
  assert.equal(ordinary.status,fault==='success'?'passed':'failed')
  assert.equal(JSON.stringify(ordinary.steps).includes(canaryState),false)
 }
 const {operatorRPRequest}=await import('./runtime-env/tunnel-rp-operator.mjs')
 const rejected=await operatorRPRequest({d:{tunnel:{containers:[],networks:[]}}},{key:'b',path:'/api/starter/me',cookie:'__Host-starter_oidc='+canaryState,origins})
 assert.equal(rejected.reachedRp,false);assert.equal(JSON.stringify(rejected).includes(canaryState),false)
 const unreviewed=await operatorRPRequest({d:{tunnel:{containers:[],networks:[]}}},{key:'b',path:'/other',cookie:'__Host-starter_oidc='+canaryState,origins})
 assert.equal(unreviewed.reachedRp,false)
 assert.equal(JSON.stringify(unreviewed).includes(canaryState),false)
})

test('actual three-RP residual acceptance gate rejects negative observations and accepts only owned RP observed 200/401',async()=>{
 const {assertResidualComplete,remainingMs}=await import('./runtime-env/tunnel-unified-logout.mjs')
 const base=()=>({
  residualUnobserved:false,
  aGateway:{requestPath:'control-gateway',reachedRp:false,gatewayRejected:true,status:401,remainingMs:null,error:'gateway-rejected'},
  bGateway:{requestPath:'control-gateway',reachedRp:false,gatewayRejected:true,status:401,remainingMs:null,error:'gateway-rejected'},
  bDirect:{requestPath:'owned-rp-direct-tls-ca-sni-host',reachedRp:true,ownedTlsPeer:true,status:200,remainingMs:1234,error:null},
  control:{requestPath:'console-rp-direct',reachedRp:true,status:401,remainingMs:null,error:'rp-unauthenticated'}
 })
 assert.doesNotThrow(()=>assertResidualComplete(base()))
 const authBase=base();authBase.bDirect={requestPath:'owned-rp-direct-tls-ca-sni-host',reachedRp:true,ownedTlsPeer:true,status:401,remainingMs:null,error:'rp-unauthenticated'}
 assert.doesNotThrow(()=>assertResidualComplete(authBase))
 const control200=base();control200.control={requestPath:'console-rp-direct',reachedRp:true,status:200,remainingMs:345,error:null}
 assert.doesNotThrow(()=>assertResidualComplete(control200))
 const negatives=[
  ['unobserved',r=>{r.residualUnobserved=true}],
  ['transport',r=>{r.bDirect.reachedRp=false;r.bDirect.ownedTlsPeer=false;r.bDirect.status=null;r.bDirect.remainingMs=null;r.bDirect.error='rp_transport_or_tls_failed'}],
  ['no-cookie',r=>{Object.assign(r.bDirect,{reachedRp:false,ownedTlsPeer:false,status:null,remainingMs:null,error:'rp-cookie-absent'})}],
  ['unexpected-status',r=>{r.bDirect.status=500;r.bDirect.remainingMs=null;r.bDirect.error='rp-unexpected-status'}],
  ['missing-expiry',r=>{r.bDirect.remainingMs=null}],
  ['nan-expiry',r=>{r.bDirect.remainingMs=NaN}],
  ['negative-expiry',r=>{r.bDirect.remainingMs=-1}],
  ['infinite-expiry',r=>{r.bDirect.remainingMs=Infinity}],
  ['401-not-owned-tls',r=>{r.bDirect={requestPath:'owned-rp-direct-tls-ca-sni-host',reachedRp:true,ownedTlsPeer:false,status:401,remainingMs:null,error:'rp-unauthenticated'}}],
  ['401-wrong-error',r=>{r.bDirect={requestPath:'owned-rp-direct-tls-ca-sni-host',reachedRp:true,ownedTlsPeer:true,status:401,remainingMs:5,error:'rp-unauthenticated'}}],
  ['control-unobserved',r=>{r.control.reachedRp=false}],
  ['control-unexpected',r=>{r.control.status=503;r.control.remainingMs=null}],
  ['control200-null-expiry',r=>{r.control={requestPath:'console-rp-direct',reachedRp:true,status:200,remainingMs:null,error:null}}],
  ['gateway-200-marked-rejected',r=>{r.bGateway.status=200;r.bGateway.gatewayRejected=true;r.bGateway.reachedRp=false}]
 ]
 for(const [name,mutate] of negatives){
  const r=base();mutate(r)
  assert.throws(()=>assertResidualComplete(r),undefined,name)
 }
 assert.equal(remainingMs({body:{data:{externalSession:{expiresAt:'not-a-date'}}}}),null)
 assert.equal(remainingMs({body:{data:{externalSession:{expiresAt:null}}}}),null)
 assert.equal(remainingMs({body:{data:{externalSession:{expiresAt:new Date(Date.now()+5000).toISOString()}}}})>=0,true)
})

test('actual unifiedLogoutThreeRP entry creates and closes observer and preserves login sentinel error',async()=>{
 const {unifiedLogoutThreeRP}=await import('./runtime-env/tunnel-unified-logout.mjs')
 const context=new EventEmitter()
 const origins={idp:'https://idp.example.test',control:'https://control.example.test',a:'https://a.example.test',b:'https://b.example.test'}
 const sentinel=Error('synthetic login sentinel')
 let loginCalls=0,attached=0
 const h={context,c:{issuer:'https://idp.example.test/realms/business',origins},async login(){loginCalls++;attached=context.listenerCount('request');assert.equal(attached,1,'observer attached before login');throw sentinel}}
 await assert.rejects(()=>unifiedLogoutThreeRP(h),error=>{assert.equal(error,sentinel,'original login error preserved');return true})
 assert.equal(loginCalls,1)
 assert.equal(attached,1)
 assert.equal(context.listenerCount('request'),0,'observer listener closed in finally')
})

test('each tunnel operator owns a new browser context and never reuses the retained tab',async()=>{
 const calls=[],tab=new EventEmitter()
 const browser={
  contexts(){throw Error('retained browser profile accessed')},
  async newContext(settings){
   assert.deepEqual(settings,{locale:'zh-CN',acceptDownloads:true})
   return {setDefaultTimeout:n=>assert.equal(n,10000),addInitScript:async()=>calls.push('locale'),newPage:async()=>tab,close:async()=>calls.push('context')}
  },close:async()=>calls.push('cdp')
 }
 const attach=()=>Object.assign(new TunnelBrowser(),{browser,c:{origins:{}},owned:[]})
 const first=attach(),second=attach()
 for(const h of [first,second]){
  await h.openController()
  assert.equal(h.page,tab)
  await h.close()
 }
 assert.notEqual(first.context,second.context)
 assert.deepEqual(calls,['locale','context','cdp','locale','context','cdp'])
 const failed=attach(),error=Error('before login')
 browser.newContext=async()=>({setDefaultTimeout(){},addInitScript:async()=>{throw error},close:async()=>calls.push('partial')})
 await assert.rejects(failed.openController(),e=>e===error)
 assert.deepEqual(calls.slice(-2),['partial','cdp'])
})

test('failed controller and held requests expose only fixed network outcomes',async()=>{
 const {observeTunnelPage}=await import('./runtime-env/tunnel-attribution.mjs')
 const page=new EventEmitter(),origin='https://fixture.invalid',{row}=observeTunnelPage(page,origin)
 const request=(path,errorText,resource='fetch')=>({method:()=> 'GET',url:()=>new URL(path,origin).href,resourceType:()=>resource,failure:()=>({errorText})})
 const failure=(...args)=>page.emit('requestfailed',request(...args))
 page.emit('response',{request:()=>request('/api/starter/auth/providers'),status:()=>503})
 page.emit('response',{request:()=>request('/api/starter/auth/providers'),status:()=>200})
 failure('https://private.invalid/held?slot=4','net::ERR_FAILED')
 failure('/api/starter/accounts?private','net::ERR_ABORTED')
 failure('/held?slot=5','net::ERR_NETWORK_CHANGED')
 failure('/assets/private.js','net::ERR_FAILED private','script')
 page.emit('crash')
 assert.equal(row.provider,503)
 assert.equal(row.crashed,true)
 assert.deepEqual(row.failures,[{resource:'held',code:'ERR_NETWORK_CHANGED'},{resource:'script',code:'unknown'}])
 for(let i=0;i<50;i++)failure('/held?slot=4','net::ERR_FAILED')
 assert.equal(row.failures.length,8)
 assert.doesNotMatch(JSON.stringify(row),/private|https|fixture|slot/)
})

test('only the failed allocation’s verified browser log can supply crash categories',async t=>{
 const {browserFailureEvidence}=await import('./runtime-env/tunnel-proxy-evidence.mjs')
 const {home,started,closed,result,ref}=await proxyFixture(t,'browser')
 const signal=()=>browserFailureEvidence(home,started,closed,result)
 const bytes=Buffer.from([
  '[9:19:0331/091121.001:ERROR:content/browser/network_service_instance_impl.cc:401] Network service crashed, restarting service.',
  '[9:19:0331/091121.002:ERROR:content/browser/gpu/gpu_process_host.cc:1000] GPU process exited unexpectedly: exit_code=4',
  '[9:19:0331/091121.003:ERROR:dbus/bus.cc:123] failed to connect to private bus',
  'private cookie=private https://private.invalid/\n'
 ].map(line=>'2026-12-16T13:34:08.604123456Z '+line).join('\n'))
 await fs.writeFile(ref.path,bytes);ref.sha256=hash(bytes);ref.bytes=bytes.length
 const projected=await signal()
 assert.equal(projected.networkServiceCrash,true)
 assert.equal(projected.gpuExit,true)
 assert.equal(projected.memoryPressure,false)
 assert.doesNotMatch(JSON.stringify(projected),/cookie|private|https|exit_code|\.cc|2026/)
 closed.task='foreign'
 assert.deepEqual(await signal(),{status:'unavailable',reason:'identity'})
 closed.task=started.task
 await fs.appendFile(ref.path,'changed')
 assert.deepEqual(await signal(),{status:'unavailable',reason:'integrity'})
})
