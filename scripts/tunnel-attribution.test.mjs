import {test} from 'node:test'
import assert from 'node:assert/strict'
import {finiteBrowserError,routeClass,observedResult} from './runtime-env/tunnel-attribution.mjs'
import {EventEmitter} from 'node:events'
import {TunnelBrowser} from './runtime-env/tunnel-browser.mjs'
import {prepareEdgePersonas} from './runtime-env/tunnel-personas.mjs'
import {createTunnelHandlerJobs} from '../web/tests/fixtures/tunnel-handler-jobs.js'
import * as fs from 'node:fs/promises'
import {tmpdir} from 'node:os'
import {join} from 'node:path'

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
