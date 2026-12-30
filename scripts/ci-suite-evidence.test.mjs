import {sessionCookieName,secureCookiePrefix} from './runtime-env/identity-contract.mjs'
import {retiredContract} from './retired-identity-contract.mjs'
import test from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {tmpdir} from 'node:os'
import {createHash,randomUUID} from 'node:crypto'
import {EventEmitter} from 'node:events'
import {requireSuiteEvidence} from './ci-suite-evidence.mjs'
import {suiteDirectory,suites as definitions} from './runtime-env/suites.mjs'
import {caseResults,requireCompleteResult,provisioningCaseTitle,provisioningObservationType,safeProvisioningObservation} from './runtime-env/results.mjs'
import {observeProvisioningNavigation} from '../web/tests/helpers/provisioning-observation.js'
import {secureEvidence} from './runtime-env/evidence.mjs'
const source='a'.repeat(40),suite='module:stocktasks',buildId=randomUUID(),sourceHash='c'.repeat(64),artifactSHA256='d'.repeat(64),sha=s=>createHash('sha256').update(s).digest('hex')
const full10={app:3,'frontend-integration':27,presentation:1,roles:4,workorders:5,'admin-boundary':4,members:4,attachments:4,provisioning:2,customers:4}
// Current 008 producer adds safe-error mocks, administrative write faults and product experience.
const full11={...full10,'frontend-integration':30,roles:5,members:5,'product-experience':13}
const navigationDOM=()=>({pathCategory:'projects',expectedTenant:true,documentReady:true,crudMounted:true,projectsHeading:true,contentInert:false,readBranchMounted:true,listBusy:false,emptyVisible:true,expectedSpaceSelected:true,visibleAlerts:0,alertsCapped:false,contextReady:null,viewCurrent:null,hasTenant:null,canRead:null,listReady:null})
const navigationValue=()=>({format:provisioningObservationType,phase:'post-grant',snapshots:[{point:'goto-complete',atMs:1,state:'observed',...navigationDOM()}],requests:[{atMs:0,endMs:1,status:200,outcome:'finished'}],truncated:false,captureFailed:false,cleanup:'detached'})
function navigationRaw(value,{project='provisioning',file='provisioning.spec.js',title=provisioningCaseTitle,status='passed',annotations}={}){
 const annotation={type:provisioningObservationType,description:typeof value==='string'?value:JSON.stringify(value)}
 return {suites:[{specs:[{file,title,tests:[{projectName:project,annotations:annotations??[annotation],results:[{retry:0,status,duration:1,annotations:[annotation]}]}]}]}]}
}
test('provisioning observation projects only exact approved-case enums and booleans without changing verdict',()=>{
 for(const status of ['passed','failed','timedOut']){
  const row=caseResults(navigationRaw(navigationValue(),{status}),'provisioning')[0]
  assert.equal(row.attempts[0].status,status);assert.equal(row.networkMode,'live');assert.deepEqual(row.attempts[0].navigationObservation,navigationValue())
 }
 for(const change of [{project:'app'},{file:'other.spec.js'},{title:'other'}])assert.equal(caseResults(navigationRaw(navigationValue(),change),'provisioning')[0].attempts[0].navigationObservation,undefined)
 const raw=navigationRaw(navigationValue(),{status:'failed'});assert.throws(()=>requireCompleteResult(raw,1),/incomplete/)
})
test('provisioning public projection refuses arbitrary strings, additional fields, excessive arrays and fake internal state',()=>{
 const mutations=[v=>v.headers='SECRET',v=>v.snapshots[0].pathCategory='https://private/?token=SECRET',v=>v.snapshots[0].contextReady=true,v=>v.snapshots[0].visibleAlerts=9,v=>v.snapshots[0].atMs=90001,v=>v.requests[0].status=999,v=>v.requests[0].endMs=-1,v=>v.requests.push(...Array.from({length:8},()=>({...v.requests[0]}))),v=>v.snapshots.push({...v.snapshots[0]}),v=>v.requests[0].body='SECRET']
 for(const mutate of mutations){const value=navigationValue();mutate(value);assert.equal(safeProvisioningObservation(value),null);assert.equal(caseResults(navigationRaw(value),'provisioning')[0].attempts[0].navigationObservation,undefined)}
 for(const value of ['SECRET'.repeat(1000),'{"format":"SECRET"','{"__proto__":{"secret":"SECRET"}}'])assert.equal(caseResults(navigationRaw(value),'provisioning')[0].attempts[0].navigationObservation,undefined)
 const raw=navigationRaw(navigationValue(),{annotations:Array.from({length:9},()=>({type:'other',description:'SECRET'}))});assert.equal(caseResults(raw,'provisioning')[0].attempts[0].navigationObservation,undefined)
})
class NavigationPage extends EventEmitter {
 url(){return 'http://127.0.0.1:31999/#/starter/account?private=not-collected'}
 async evaluate(){return navigationDOM()}
}
const navigationRequest=(path='/api/starter/tenants/alpha/projects',method='GET')=>({url:()=>`http://127.0.0.1:31999${path}?secret=not-collected`,method:()=>method,headers:()=>{throw Error('must not read headers')},postData:()=>{throw Error('must not read body')},failure:()=>{throw Error('must not read raw error')}})
test('navigation observer excludes pre-phase and unrelated requests, caps8, detaches and never captures request material',async()=>{
 const page=new NavigationPage(),before=navigationRequest();page.emit('request',before)
 const observation=observeProvisioningNavigation(page),info={annotations:[]}
 page.emit('response',{request:()=>before,status:()=>403})
 page.emit('request',navigationRequest('/api/starter/tenants/alpha/members'));page.emit('request',navigationRequest(undefined,'POST'))
 for(let i=0;i<10;i++){const q=navigationRequest();page.emit('request',q);page.emit('response',{request:()=>q,status:()=>200});page.emit(i===0?'requestfailed':'requestfinished',q)}
 await observation.sample('goto-complete');await observation.sample('assertion-failure');await observation.finish(info);await observation.finish(info)
 assert.equal(info.annotations.length,1)
 const value=JSON.parse(info.annotations[0].description);assert.equal(value.requests.length,8);assert.equal(value.truncated,true);assert.equal(value.requests[0].outcome,'transport-failed');assert.equal(value.cleanup,'detached');assert.equal(value.snapshots.length,2)
 assert.ok(value.requests.every(q=>q.status===200));assert.doesNotMatch(JSON.stringify(value),/not-collected|headers|body|31999|403/)
 assert.equal(page.eventNames().length,0);assert.ok(safeProvisioningObservation(value))
})
test('navigation sample timeout or exception is finite; original assertion is rethrown and cleanup survives reporting failure',async()=>{
 for(const mode of ['throw','pending']){
  const page=new NavigationPage();page.evaluate=mode==='throw'?()=>{throw Error('SECRET')}:()=>new Promise(()=>{})
  const observer=observeProvisioningNavigation(page),info={annotations:[]},original=Error('original assertion')
  let caught
  try {try{throw original}catch(error){await observer.sample('assertion-failure');throw error}finally{await observer.finish(info)}}catch(error){caught=error}
  assert.equal(caught,original);assert.equal(page.eventNames().length,0)
  const value=JSON.parse(info.annotations[0].description);assert.equal(value.snapshots[0].state,mode==='throw'?'unavailable':'timeout');assert.doesNotMatch(info.annotations[0].description,/SECRET/)
 }
 const page=new NavigationPage(),observer=observeProvisioningNavigation(page);await observer.finish({get annotations(){throw Error('SECRET')}});assert.equal(page.eventNames().length,0)
})
test('safe navigation report uses the existing private evidence permission boundary',async()=>{
 const root=await fs.mkdtemp(join(tmpdir(),'safe-navigation-'))
 try{const p=join(root,'result.json');await fs.chmod(root,0o755);await fs.writeFile(p,JSON.stringify(caseResults(navigationRaw(navigationValue()),'provisioning')),{mode:0o644});await secureEvidence(root);assert.equal((await fs.stat(root)).mode&0o777,0o700);assert.equal((await fs.stat(p)).mode&0o777,0o600)}finally{await fs.rm(root,{recursive:true})}
})
test('navigation cleanup removes only its own listeners',async()=>{
 const page=new NavigationPage(),existing=()=>{};page.on('request',existing)
 const observer=observeProvisioningNavigation(page);await observer.finish({annotations:[]})
 assert.deepEqual(page.listeners('request'),[existing]);assert.equal(page.listenerCount('response'),0)
})
test('failed attempt diagnostics retain only the exact spec location and finite class',()=>{
 const raw={suites:[{specs:[{file:'generated.spec.js',tests:[{results:[{retry:0,status:'timedOut',duration:30000,error:{message:'private selector/token/body',stack:'private stack',location:{file:'/owned/source/web/tests/generated.spec.js',line:211,column:19}}}]}]}]}]}
 const attempt=caseResults(raw)[0].attempts[0]
 assert.deepEqual(attempt,{retry:0,status:'timedOut',duration:30000,failure:{kind:'timeout',location:{file:'generated.spec.js',line:211,column:19}}})
 assert.ok(!JSON.stringify(attempt).includes('private'))
})
test('foreign or invalid failure locations stay unknown; successful attempts are unchanged',()=>{
 const wrap=result=>({suites:[{specs:[{file:'generated.spec.js',tests:[{results:[result]}]}]}]})
 for(const location of [{file:'/foreign/secret.txt',line:1,column:1},{file:'generated.spec.js',line:0,column:1},{file:'generated.spec.js',line:1,column:1000001},null]){
  const attempt=caseResults(wrap({retry:0,status:'failed',error:{name:'untrusted-error-name',message:'sensitive payload',location}}))[0].attempts[0]
  assert.deepEqual(attempt.failure,{kind:'unknown',location:null})
 }
 assert.deepEqual(caseResults(wrap({retry:0,status:'passed',duration:1,error:{message:'unused'}}))[0].attempts[0],{retry:0,status:'passed',duration:1})
})
test('a generic test timeout retains the reported same-spec blocked action location',()=>{
 const result={retry:0,status:'timedOut',error:{message:'Test timeout exceeded'},errors:[{location:{file:'/private/helper.js',line:1,column:1}},{message:'private locator',location:{file:'/owned/web/tests/generated.spec.js',line:222,column:7}}]}
 const raw={suites:[{specs:[{file:'generated.spec.js',tests:[{results:[result]}]}]}]}
 assert.deepEqual(caseResults(raw)[0].attempts[0].failure,{kind:'timeout',location:{file:'generated.spec.js',line:222,column:7}})
})
test('same-spec framework action states expose only finite enums without private text',()=>{
 const examples=[['element(s) not found','not-found'],['Received: hidden','not-visible'],['element is not enabled','not-enabled'],['subtree intercepts pointer events','pointer-blocked'],['element is not stable','unstable'],['element was detached','detached'],['strict mode violation','ambiguous']]
 for(const [message,expected] of examples){
  const error={message:message+' private-cookie https://private.invalid/secret',location:{file:'/owned/generated.spec.js',line:211,column:27}}
  const raw={specs:[{file:'generated.spec.js',tests:[{results:[{status:'failed',error}]}]}]}
  const failure=caseResults(raw)[0].attempts[0].failure
  assert.equal(failure.actionState,expected);assert.deepEqual(failure.location,{file:'generated.spec.js',line:211,column:27})
  assert.ok(!JSON.stringify(failure).includes('private'))
 }
})
test('action state never comes from a foreign or unlocated error or successful result',()=>{
 for(const result of [{status:'failed',error:{message:'Received: hidden',location:{file:'foreign.spec.js',line:1,column:1}}},{status:'failed',error:{message:'element(s) not found'}},{status:'passed',error:{message:'Received: hidden',location:{file:'generated.spec.js',line:1,column:1}}}]){
  const raw={specs:[{file:'generated.spec.js',tests:[{results:[result]}]}]}
  assert.equal(caseResults(raw)[0].attempts[0].failure?.actionState,undefined)
 }
})
test('bounded secondary action state preserves the primary timeout kind and original errors',()=>{
 const result={status:'timedOut',error:{message:'Test timeout exceeded'},errors:[{message:'element was detached',location:{file:'generated.spec.js',line:212,column:1}}]},before=JSON.stringify(result)
 const raw={specs:[{file:'generated.spec.js',tests:[{results:[result]}]}]}
 assert.deepEqual(caseResults(raw)[0].attempts[0].failure,{kind:'timeout',location:{file:'generated.spec.js',line:212,column:1},actionState:'detached'})
 assert.equal(JSON.stringify(result),before)
})
async function fixture(request={[suite]:2}){
 const home=await fs.mkdtemp(join(tmpdir(),'ci-suite-')),records={}
 const write=async(p,v)=>{await fs.mkdir(join(p,'..'),{recursive:true});const bytes=JSON.stringify(v);await fs.writeFile(p,bytes);return sha(bytes)}
 const read=async p=>JSON.parse(await fs.readFile(p,'utf8'))
 for(const [name,count] of Object.entries(request)){
  const runId=randomUUID(),root=join(home,'runs',runId),dir=join(root,suiteDirectory(name)),kind=name.startsWith('module:')?'artifact':definitions[name].kind
  const spec=n=>({id:'case'+n,title:'Case '+n,file:name.replace(':','-')+'.spec.js',line:n,tests:[{testId:'case'+n,projectName:name,status:'expected',results:[]}]})
  const discovery={suites:[{specs:Array.from({length:count},(_,i)=>spec(i+1))}]},ids=caseResults(discovery,name).map(c=>c.caseId),selection={scope:'full-suite',discovered:ids,selected:ids,uncovered:[]},index={format:'starter-test-index/v1',runId,sourceCommit:source,scope:'full-suites',status:'passed',results:[]},attempts=[]
  await write(join(dir,'case-inventory.json'),discovery);await write(join(dir,'selection.json'),selection)
  const groups=name==='frontend-integration'?[Array.from({length:count},(_,i)=>i+1)]:Array.from({length:count},(_,i)=>[i+1])
  for(const numbers of groups){
   const attemptId=randomUUID(),rawSpecs=numbers.map(n=>{const s=spec(n);s.tests[0].results=[{status:'passed',retry:0,duration:1}];return s}),raw={suites:[{specs:rawSpecs}],stats:{unexpected:0,skipped:0}},rawSHA256=await write(join(dir,attemptId,'raw-result.json'),raw)
   const shared={suite:name,source:{commit:source,sourceHash,dirty:false},buildId:kind==='artifact'?buildId:null,artifactSHA256:kind==='artifact'?artifactSHA256:null,datasetId:randomUUID(),rawSHA256,status:'passed',cleanup:'success'}
   const result={...shared,format:'starter-test-result/v1',runId,attemptId,suiteDirectory:suiteDirectory(name),project:name,targetKind:kind,layer:kind==='artifact'?'embedded-e2e':definitions[name].layer,sourceCommit:source,selectedCase:name==='frontend-integration'?null:'case'+numbers[0],exitCode:0,caseCount:numbers.length,cases:caseResults(raw,name)}
   await write(join(dir,attemptId,'result.json'),result);index.results.push({...shared,caseId:result.selectedCase});attempts.push({id:attemptId,path:join(dir,attemptId),result})
  }
  await write(join(root,'index.json'),index);records[name]={root,dir,index,selection,discovery,attempts}
 }
 const first=records[Object.keys(request)[0]]
 return {home,...first,records,write,read,check:(options={sourceHash})=>requireSuiteEvidence(home,source,Object.keys(request),options),close:()=>fs.rm(home,{recursive:true,force:true})}
}
async function withFixture(fn,request){const f=await fixture(request);try{await fn(f)}finally{await f.close()}}
test('legitimate artifact stocktasks explicit Build shape passes',()=>withFixture(async f=>{const r=await f.check({buildId,sourceHash,artifactSHA256});assert.equal(r.suites[0].caseCount,1)}, {[suite]:1}))
test('legitimate complete full10 dev fixtures explicitly null Builds pass',()=>withFixture(async f=>{const r=await f.check();assert.equal(r.suites.length,10);assert.equal(r.suites.reduce((n,s)=>n+s.caseCount,0),58);assert.ok(r.suites.every(s=>s.attempts.every(a=>a.buildId===null&&a.artifactSHA256===null)))},full10))
test('current full11 producer preserves all76 dev cases and explicit null Builds',()=>withFixture(async f=>{const r=await f.check();assert.equal(r.suites.length,11);assert.equal(r.suites.reduce((n,s)=>n+s.caseCount,0),76);assert.deepEqual(Object.fromEntries(r.suites.map(s=>[s.suite,s.caseCount])),full11);assert.ok(r.suites.every(s=>s.attempts.every(a=>a.buildId===null&&a.artifactSHA256===null)))},full11))
test('legitimate OIDC5 dev fixture explicitly null Build passes',()=>withFixture(async f=>assert.equal((await f.check()).suites[0].caseCount,5),{oidc:5}))
test('complete core tunnel11 artifact receipts bind Source Build binary and discovery',()=>withFixture(async f=>{
 const report=await f.check({buildId,sourceHash,artifactSHA256})
 assert.deepEqual(Object.fromEntries(report.suites.map(s=>[s.suite,s.caseCount])),{tunnel:11,'tunnel-oidc':11})
 for(const wrong of [{buildId:randomUUID(),sourceHash,artifactSHA256},{buildId,sourceHash:'e'.repeat(64),artifactSHA256},{buildId,sourceHash,artifactSHA256:'e'.repeat(64)}])await assert.rejects(f.check(wrong),/mismatch/)
 await f.write(join(f.dir,'selection.json'),{...f.selection,selected:f.selection.selected.slice(0,-1)});await assert.rejects(f.check(),/selection/)
},{tunnel:11,'tunnel-oidc':11}))
test('dev Source fingerprint can differ from embedded snapshot but remains required and bound',()=>withFixture(async f=>{
 for(const a of f.attempts){const p=join(a.path,'result.json'),r=await f.read(p);r.source.sourceHash='e'.repeat(64);await f.write(p,r)}
 f.index.results=f.index.results.map(r=>({...r,source:{...r.source,sourceHash:'e'.repeat(64)}}));await f.write(join(f.root,'index.json'),f.index)
 assert.equal((await f.check({})).suites[0].caseCount,5)
},{oidc:5}))
test('R1 A rejects selection/result jointly truncating discovery denominator',()=>withFixture(async f=>{
 await f.write(join(f.dir,'selection.json'),{...f.selection,discovered:['case1'],selected:['case1']});await fs.rm(f.attempts[1].path,{recursive:true});f.index.results.pop();await f.write(join(f.root,'index.json'),f.index);await assert.rejects(f.check(),/discovery/)
}))
test('R1 B rejects changed file title project with unchanged IDs',()=>withFixture(async f=>{
 const p=join(f.attempts[0].path,'result.json'),r=await f.read(p);Object.assign(r.cases[0],{file:'unrelated.spec.js',title:'Unrelated',project:'other'});await f.write(p,r);await assert.rejects(f.check(),/raw result|identity/)
}))
test('missing empty duplicate and wrong-project discovery fail',()=>withFixture(async f=>{
 const p=join(f.dir,'case-inventory.json');await fs.unlink(p);await assert.rejects(f.check())
 for(const specs of [[],[f.discovery.suites[0].specs[0],f.discovery.suites[0].specs[0]],[{...f.discovery.suites[0].specs[0],tests:[{testId:'case1',projectName:'other'}]}]]){await f.write(p,{suites:[{specs}]});await assert.rejects(f.check(),/discovery/)}
}))
test('selection index and attempt reference differences fail',()=>withFixture(async f=>{
 await f.write(join(f.dir,'selection.json'),{...f.selection,selected:['case1'],uncovered:['case2']});await assert.rejects(f.check(),/selection/);await f.write(join(f.dir,'selection.json'),f.selection)
 for(const change of [{results:f.index.results.slice(0,1)},{results:[...f.index.results,f.index.results[0]]},{runId:'other'},{status:'failed'},{scope:'explicit-case'},{results:f.index.results.map(r=>({...r,rawSHA256:'e'.repeat(64)}))},{results:f.index.results.map(r=>({...r,source:{...r.source,sourceHash:'e'.repeat(64)}}))},{results:f.index.results.map(r=>({...r,buildId:'wrong'}))},{results:f.index.results.map(r=>({...r,datasetId:randomUUID()}))},{results:f.index.results.map(r=>({...r,cleanup:'failed'}))},{results:f.index.results.map(r=>({...r,caseId:'other'}))}]){await f.write(join(f.root,'index.json'),{...f.index,...change});await assert.rejects(f.check())}
}))
test('raw hash identity and structured source build retry cleanup failures fail',()=>withFixture(async f=>{
 const p=join(f.attempts[0].path,'result.json'),original=await f.read(p)
 for(const change of [{sourceCommit:'b'.repeat(40)},{buildId:'wrong'},{artifactSHA256:'wrong'},{cleanup:'failed'},{status:'failed'},{attemptId:randomUUID()},{rawSHA256:'e'.repeat(64)},{cases:[{...original.cases[0],attempts:[{status:'passed',retry:1}]}]}]){await f.write(p,{...original,...change});await assert.rejects(f.check())}
 await f.write(p,original);const rawPath=join(f.attempts[0].path,'raw-result.json'),raw=await f.read(rawPath);raw.suites[0].specs[0].title='Forged actual identity';const digest=await f.write(rawPath,raw);original.rawSHA256=digest;original.cases=caseResults(raw,suite);await f.write(p,original);f.index.results[0].rawSHA256=digest;await f.write(join(f.root,'index.json'),f.index);await assert.rejects(f.check(),/identity/)
}))
test('missing raw result cannot be replaced by agreeing summaries',()=>withFixture(async f=>{await fs.unlink(join(f.attempts[0].path,'raw-result.json'));await assert.rejects(f.check())}))
test('omitted suite has no substitute receipt',async()=>{const home=await fs.mkdtemp(join(tmpdir(),'ci-suite-empty-'));try{await fs.mkdir(join(home,'runs'));await assert.rejects(requireSuiteEvidence(home,source,[suite]),/complete suite/)}finally{await fs.rm(home,{recursive:true,force:true})}})
async function mutateBoth(f,mutate){
 const r=await f.read(join(f.attempts[0].path,'result.json')),ref=f.index.results[0];mutate(r);mutate(ref);await f.write(join(f.attempts[0].path,'result.json'),r);await f.write(join(f.root,'index.json'),f.index)
}
test('R2 mutually missing Dataset cannot pass undefined equality',()=>withFixture(async f=>{await mutateBoth(f,r=>delete r.datasetId);await assert.rejects(f.check({}),/attempt|Dataset/)}))
test('R2 mutually missing Source hash cannot pass without optional expected hash',()=>withFixture(async f=>{await mutateBoth(f,r=>delete r.source.sourceHash);await assert.rejects(f.check({}),/attempt|Source/)}))
test('R2 finite mandatory identity fields reject missing empty null and malformed values on both sides',()=>withFixture(async f=>{
 const original=await f.read(join(f.attempts[0].path,'result.json')),ref=structuredClone(f.index.results[0])
 const changes=[r=>delete r.datasetId,r=>r.datasetId='',r=>r.datasetId=null,r=>r.datasetId='invalid',r=>r.datasetId='00000000-0000-0000-0000-000000000000',r=>delete r.source,r=>delete r.source.commit,r=>r.source.commit='',r=>delete r.source.sourceHash,r=>r.source.sourceHash='',r=>r.source.sourceHash='invalid',r=>delete r.source.dirty,r=>delete r.buildId,r=>r.buildId='',r=>r.buildId=null,r=>delete r.artifactSHA256,r=>r.artifactSHA256='',r=>r.artifactSHA256=null]
 for(const mutate of changes){await f.write(join(f.attempts[0].path,'result.json'),original);f.index.results[0]=structuredClone(ref);await mutateBoth(f,mutate);await assert.rejects(f.check({}))}
}))
test('R2 dev null is explicit and cannot be replaced by missing Build fields',()=>withFixture(async f=>{
 const original=await f.read(join(f.attempts[0].path,'result.json')),ref=structuredClone(f.index.results[0])
 for(const mutate of [r=>delete r.buildId,r=>delete r.artifactSHA256,r=>{delete r.buildId;delete r.artifactSHA256},r=>r.buildId='',r=>r.artifactSHA256='',r=>{r.buildId=buildId;r.artifactSHA256=artifactSHA256}]){await f.write(join(f.attempts[0].path,'result.json'),original);f.index.results[0]=structuredClone(ref);await mutateBoth(f,mutate);await assert.rejects(f.check({}))}
},{oidc:1}))
test('R2 run attempt and selected-case references cannot be absent or empty',()=>withFixture(async f=>{
 const p=join(f.attempts[0].path,'result.json'),original=await f.read(p)
 for(const key of ['runId','attemptId','selectedCase','suite','suiteDirectory','project','targetKind']){const copy=structuredClone(original);delete copy[key];await f.write(p,copy);await assert.rejects(f.check({}))}
 await f.write(p,original);for(const change of [{runId:undefined},{runId:''},{sourceCommit:undefined}]){await f.write(join(f.root,'index.json'),{...f.index,...change});await assert.rejects(f.check({}))}
}))

test('R2 explicit expected anchors cannot silently disable comparisons with undefined or empty values',()=>withFixture(async f=>{
 for(const options of [{sourceHash:undefined},{sourceHash:''},{sourceHash:null},{buildId:undefined},{buildId:''},{artifactSHA256:undefined},{artifactSHA256:''}])await assert.rejects(f.check(options),/expected/)
}))

test('completed private starterverify log siblings coexist with full suite receipts',()=>withFixture(async f=>{
 const root=join(f.home,'runs','independent-verifier-1234567890');await fs.mkdir(root,{mode:0o700})
 await f.write(join(root,'context.json'),{report:join(f.home,'verifier-report.json'),baselineCommit:source,candidateSha256:'f'.repeat(64)})
 await fs.chmod(join(root,'context.json'),0o600)
 assert.equal((await f.check()).suites[0].caseCount,2)
}))
test('verifier-family exception refuses incomplete forged unsafe or run-index directories',()=>withFixture(async f=>{
 const root=join(f.home,'runs','independent-verifier-123');await fs.mkdir(root,{mode:0o700})
 await assert.rejects(f.check())
 const context={report:join(f.home,'report.json'),baselineCommit:source,candidateSha256:'f'.repeat(64)},p=join(root,'context.json')
 for(const change of [{baselineCommit:''},{candidateSha256:''},{report:'relative'},{extra:'unexpected'}]){await f.write(p,{...context,...change});await fs.chmod(p,0o600);await assert.rejects(f.check())}
 await f.write(p,context);await fs.chmod(p,0o600);await f.write(join(root,'index.json'),f.index);await assert.rejects(f.check());await fs.unlink(join(root,'index.json'))
 await fs.chmod(root,0o755);await assert.rejects(f.check());await fs.chmod(root,0o700)
 await fs.chmod(p,0o644);await assert.rejects(f.check());await fs.unlink(p)
 await fs.symlink(join(f.dir,'case-inventory.json'),p);await assert.rejects(f.check());await fs.unlink(p)
 await fs.rm(root,{recursive:true});await fs.symlink(f.root,root);await assert.rejects(f.check())
}))

// Public diagnostics use the same evidence leak guard, with a fail-closed
// message allowlist. These regressions join the existing CI wiring entry point.
const {failureSummaries,publishFailureSummaries,safeLine}=await import('./ci-failure-summary.mjs')
const {publicFailureText,containsEvidenceSecret,secretValues}=await import('./runtime-env/evidence.mjs')
const failureCookies=[sessionCookieName(false),sessionCookieName(true),retiredContract().retiredCookieName,secureCookiePrefix+retiredContract().retiredCookieName]
const failureReport=(message='Error: expect(locator).toBeVisible() failed')=>({suites:[{suites:[{specs:[
 {title:'项目列表显示新建记录',tests:[{status:'unexpected',results:[{status:'failed',errors:[{message},{message:'SECOND ERROR MUST NOT APPEAR'}]}]}]},
 {title:'passing case',tests:[{status:'expected',results:[{status:'passed'}]}]}
]}]}]})
test('public failure summary emits one JSON line per failed case with suite title first error and phase',()=>{
 const raw=failureReport('Error: expect(locator).toBeVisible() failed\nCall log: waiting for heading')
 const expected={format:'starter-ci-failure/v1',stage:'case-execution',suite:'app',title:'项目列表显示新建记录',message:'Error: expect(locator).toBeVisible() failed'}
 assert.deepEqual(failureSummaries(raw,'app'),[expected])
 const tests=raw.suites[0].suites[0].specs[0].tests
 tests.push({status:'unexpected',results:[{status:'timedOut',error:{message:'TimeoutError: locator.click: Timeout 30000ms exceeded.'}}]})
 const rows=failureSummaries(raw,'app');assert.equal(rows.length,2)
 assert.equal(rows[1].message,'TimeoutError: locator.click: Timeout 30000ms exceeded.')
 assert.equal(JSON.stringify(rows[0]).split('\n').length,1)
})
test('public failure messages fail closed for credentials cookies DSNs private paths and arbitrary assertion values',()=>{
 const environment={STARTER_PASSWORD:'fixture-password-123456',STARTER_TOKEN:'opaque-bearer-1234567890'},secrets=secretValues(environment)
 const messages=[
  'password=short','token: abc','Cookie: session=short','Set-Cookie: custom=short',
  'client_secret: tiny','Authorization: Bearer short','postgresql://app:pass@localhost/db',
  'host=localhost user=app password=short dbname=private','DSN: user:pass@tcp(localhost)/db',
  '/Users/private-customer/private-run/result.json','C:\\Users\\private-customer\\result.json',
  'eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJwcml2YXRlIn0.signature',
  ...failureCookies.map(name=>name+'=short'),'api_key: short','arbitrary opaque assertion value',
  'Error: expect(received).toEqual(superPrivateValue)',
  ...Object.values(environment),
  '\u202eError: expect(locator).toBeVisible() failed','Error: expect(locator).toBeVisible() failed\u0007',
 ]
 for(const message of messages){
  const rows=failureSummaries(failureReport(message),'app',secrets)
  assert.equal(rows[0].message,'[redacted]',message)
 }
 assert.equal(containsEvidenceSecret(environment.STARTER_PASSWORD,secrets),true)
 for(const name of failureCookies)assert.equal(containsEvidenceSecret(name+'=short',[]),true)
 for(const value of ['Cookie: custom=private','/private/tmp/customer','token-private',environment.STARTER_TOKEN]){
  const raw=failureReport();raw.suites[0].suites[0].specs[0].title=value
  const row=failureSummaries(raw,value,secrets)[0]
  assert.equal(row.suite,'[redacted]');assert.equal(row.title,'[redacted]')
 }
})
test('safe titles are bounded by Unicode characters and secrets after the boundary cannot leak as prefixes',()=>{
 const title='项目 '.repeat(120)
 assert.equal(Array.from(publicFailureText(title,[])).length,300)
 assert.equal(publicFailureText(title+'token=private',[]),'[redacted]')
 assert.equal(publicFailureText('项目\u202e隐藏',[]),'[redacted]')
})
test('all passed skipped expected failures and empty reports emit no failure summary',()=>{
 assert.deepEqual(failureSummaries({suites:[]},'app'),[])
 for(const status of ['passed','skipped']){
  const raw=failureReport();raw.suites[0].suites[0].specs[0].tests[0].results[0].status=status
  assert.deepEqual(failureSummaries(raw,'app'),[])
 }
 const raw=failureReport();raw.suites[0].suites[0].specs[0].tests[0].status='expected'
 assert.deepEqual(failureSummaries(raw,'app'),[])
})
async function withSummaryFixture(fn){
 const home=await fs.realpath(await fs.mkdtemp(join(tmpdir(),'ci-public-summary-')))
 await fs.chmod(home,0o700)
 const root=join(home,'runs',randomUUID()),dir=join(root,suiteDirectory('app'),randomUUID())
 await fs.mkdir(dir,{recursive:true,mode:0o700})
 const write=async(p,v)=>fs.writeFile(p,JSON.stringify(v),{mode:0o600})
 const raw=failureReport(),bytes=JSON.stringify(raw)
 const result={format:'starter-test-result/v1',suite:'app',status:'failed',sourceCommit:source,rawSHA256:sha(bytes)}
 await write(join(dir,'raw-result.json'),raw);await write(join(dir,'result.json'),result)
 const lines=[],publish=()=>publishFailureSummaries(home,line=>lines.push(line),{})
 try{await fn({home,root,dir,result,raw,write,lines,publish})}finally{await fs.rm(home,{recursive:true,force:true})}
}
test('real existing raw JSON and receipt produce public JSON; passed receipt and hash mismatch never expose raw bytes',()=>withSummaryFixture(async f=>{
 await f.publish();assert.equal(f.lines.length,1);assert.equal(JSON.parse(f.lines[0]).message,'Error: expect(locator).toBeVisible() failed')
 f.lines.length=0;await f.write(join(f.dir,'result.json'),{...f.result,status:'passed'});await f.publish();assert.deepEqual(f.lines,[])
 await f.write(join(f.dir,'result.json'),f.result);await f.write(join(f.dir,'raw-result.json'),failureReport('PRIVATE CONTENT MUST NOT APPEAR'))
 await f.publish();assert.deepEqual(f.lines,['CI failure summary unavailable for an attempt; private evidence retained.'])
}))
test('collector refuses symlink and unsafe evidence without publishing path or repairing it',()=>withSummaryFixture(async f=>{
 const raw=join(f.dir,'raw-result.json'),original=join(f.home,'private.json')
 await fs.rename(raw,original);await fs.symlink(original,raw)
 await f.publish();assert.equal(f.lines.length,1);assert.doesNotMatch(f.lines.join(''),/private.json|expect\(/)
 await fs.unlink(raw);await fs.rename(original,raw);await fs.chmod(raw,0o644);f.lines.length=0
 await f.publish();assert.equal(f.lines.length,1);assert.equal((await fs.stat(raw)).mode&0o777,0o644)
}))
test('successful deliberate retention controls suppress only their own variant failure',()=>withSummaryFixture(async f=>{
 const control=join(f.home,'retention-controls',randomUUID());await fs.mkdir(control,{recursive:true,mode:0o700})
 await f.write(join(control,'retention-control-result.json'),{format:'starter-retention-control/v1',status:'passed',variantSourceCommit:source})
 await f.publish();assert.deepEqual(f.lines,[])
 await f.write(join(f.dir,'result.json'),{...f.result,sourceCommit:'b'.repeat(40)});await f.publish();assert.equal(f.lines.length,1)
}))
test('existing cleanup action always runs the summary (it prints only failed results) before cleanup and tolerates diagnostic failure',async()=>{
 const action=await fs.readFile('.github/actions/preview-cleanup/action.yml','utf8')
 const step=action.slice(action.indexOf('- name: Publish sanitized browser failure summaries'),action.indexOf('node scripts/ci-failure-summary.mjs'))
 // Composite steps cannot observe the caller job's failure(); the step must not depend on it.
 assert.match(step,/^\s*if: always\(\)$/m)
 assert.doesNotMatch(step,/failure\(\)/)
 assert.match(step,/^\s*continue-on-error: true$/m)
 assert.ok(action.indexOf('node scripts/ci-failure-summary.mjs')<action.indexOf('node scripts/preview-cleanup.mjs'))
})

test('strict shared secret inventory includes short credentials encoded DSN passwords and cookie values',()=>{
 const values=secretValues({APP_PASSWORD:'tiny',APP_TOKEN:'tok',APP_COOKIE:'custom=crumb; other=morsel',DATABASE_URL:'postgres://app:p%40ss@localhost/db'},{strict:true})
 for(const value of ['tiny','tok','crumb','morsel','p%40ss','p@ss']){
  assert.ok(values.includes(value),value)
  assert.equal(publicFailureText(value,values),'[redacted]')
 }
 assert.deepEqual(secretValues({APP_PASSWORD:'tiny',APP_COOKIE:'custom=crumb'}),[],'existing service-log inventory defaults are unchanged')
})
test('oracle result families share the same failure publication',()=>withSummaryFixture(async f=>{
 await fs.rm(join(f.home,'runs'),{recursive:true})
 const paths=[join(f.home,'oracles','delivery-'+randomUUID(),'browser-restored'),join(f.home,'oracles','fresh-runtime-'+randomUUID(),'browser-source')]
 for(const dir of paths){
  await fs.mkdir(dir,{recursive:true,mode:0o700})
  await f.write(join(dir,'result.json'),{...f.result,suite:'embedded'})
  await f.write(join(dir,'raw-result.json'),f.raw)
 }
 await f.publish();assert.equal(f.lines.length,2)
 assert.deepEqual(f.lines.map(line=>JSON.parse(line).suite),['embedded','embedded'])
}))
test('real summary CLI is silent without allocated state and never exports parser errors',()=>withSummaryFixture(async f=>{
 const {execFileSync}=await import('node:child_process')
 const run=home=>execFileSync(process.execPath,['scripts/ci-failure-summary.mjs'],{encoding:'utf8',env:{...process.env,STARTER_PREVIEW_HOME:home}})
 assert.equal(run(''),'')
 const output=run(f.home).trim().split('\n');assert.equal(output.length,1);assert.equal(JSON.parse(output[0]).stage,'case-execution')
 await fs.writeFile(join(f.dir,'result.json'),'PRIVATE_INVALID_JSON',{mode:0o600})
 assert.equal(run(f.home),'CI failure summary unavailable for an attempt; private evidence retained.\n')
}))

// Structured assertion messages: samples captured from Playwright 1.61.1 JSON
// reporter output (colours on, as in CI) and Node assert.
const esc='\u001b'
const message=(text,secrets=[])=>publicFailureText(text,secrets,{message:true})
const snippet='\n\nCall log:\n  - waiting for getByRole(\'button\')\n\n   5 | test(\'x\',()=>{})\n    at /home/runner/work/starter/starter/web/e2e/x.spec.js:5:3'
test('recognized assertion headers and the first assertion block are published line by line',()=>{
 const samples=[
  ['Error: expect(locator).toBeVisible() failed\n\nLocator: getByRole(\'button\', { name: \'保存\' })\nExpected: visible\nTimeout: 5000ms\nError: element(s) not found'+snippet,
   'Error: expect(locator).toBeVisible() failed\nLocator: getByRole(\'button\', { name: \'保存\' })\nExpected: visible\nTimeout: 5000ms\nError: element(s) not found'],
  [`Error: ${esc}[2mexpect(${esc}[22m${esc}[31mreceived${esc}[39m${esc}[2m).${esc}[22mtoBe${esc}[2m(${esc}[22m${esc}[32mexpected${esc}[39m${esc}[2m) // Object.is equality${esc}[22m\n\nExpected: ${esc}[32m"ab${esc}[7md${esc}[27m"${esc}[39m\nReceived: ${esc}[31m"ab${esc}[7mc${esc}[27m"${esc}[39m`+snippet,
   'Error: expect(received).toBe(expected) // Object.is equality\nExpected: "abd"\nReceived: "abc"'],
  ['Error: expect(locator).toHaveText(expected) failed\n\nLocator:  locator(\'h1\')\nExpected: "world"\nReceived: "hello"\nTimeout:  500ms'+snippet,
   'Error: expect(locator).toHaveText(expected) failed\nLocator: locator(\'h1\')\nExpected: "world"\nReceived: "hello"\nTimeout: 500ms'],
  ['Error: expect(received).toEqual(expected) // deep equality\n\n- Expected  - 1\n+ Received  + 1\n\n  Object {\n-   "a": 2,', 'Error: expect(received).toEqual(expected) // deep equality'],
  ['TimeoutError: locator.click: Timeout 5000ms exceeded.\nCall log:\n  - waiting for getByRole(\'button\')','TimeoutError: locator.click: Timeout 5000ms exceeded.'],
  ['Timeout 5000ms exceeded.','Timeout 5000ms exceeded.'],
  ['Test timeout of 30000ms exceeded.','Test timeout of 30000ms exceeded.'],
  ['Error: locator.click: Test timeout of 30000ms exceeded.\nCall log:','Error: locator.click: Test timeout of 30000ms exceeded.'],
  ['AssertionError [ERR_ASSERTION]: Expected values to be strictly equal:\n\n1 !== 2\n','AssertionError [ERR_ASSERTION]: Expected values to be strictly equal:'],
  ['AssertionError: The expression evaluated to a falsy value:\n\n  assert.ok(false)\n','AssertionError: The expression evaluated to a falsy value:'],
 ]
 for(const [input,output] of samples)assert.equal(message(input),output,input)
 // Bounded: at most the header plus six block lines and 400 characters.
 const long=message('Error: expect(received).toBe(expected)\n\n'+Array.from({length:10},()=>'Expected: "'+'值'.repeat(150)+'"').join('\n'))
 assert.ok(Array.from(long).length<=400);assert.ok(long.split('\n').length<=3)
})
test('credential-like Expected Received Locator and assertion values are replaced individually',()=>{
 const header='Error: expect(received).toBe(expected)\n\n'
 const values=[
  'eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJwcml2YXRlIn0.c2lnbmF0dXJl','Bearer abc.def','"Authorization: Bearer xyz"',
  'postgres://app:hunter2@db/app','"https://user:pw@example.com/x"','host=db user=app password=hunter2 dbname=app','app:pw@tcp(db:3306)/app',
  '"Cookie: sid=abc"','"'+failureCookies[2]+'=abc"','"/home/runner/.local/state/starter-preview/runs/x"','"/private/tmp/starter-dev.x/starter.sqlite"','"/Users/someone/x"','"C:\\\\Users\\\\x"',
  '"a1B2c3D4e5F6g7H8i9J0k1L2m3"','"6f1c2b0e-4c7d-4a43-9e0b-2f5d6c7a8b9c"','"127.0.0.1:18891"','"db.internal:5432"','"postgres.svc.cluster.local"','"[::1]:443"','"someone@example.com"','"opens foo.xyz"','"listens on :18910"',
 ]
 for(const value of values){
  assert.equal(message(header+'Expected: '+value+'\nReceived: "visible"'),'Error: expect(received).toBe(expected)\nExpected: [redacted]\nReceived: "visible"',value)
 }
 assert.equal(message('Error: expect(locator).toBeVisible() failed\n\nLocator: locator(\'#x\').filter({ hasText: \'/home/runner/x\' })\nExpected: visible'),'Error: expect(locator).toBeVisible() failed\nLocator: [redacted]\nExpected: visible')
 assert.equal(message('Error: expect(locator).toBeVisible() failed\n\nLocator: page.evaluate(secretThing)'),'Error: expect(locator).toBeVisible() failed\nLocator: [redacted]')
 assert.equal(message('Error: expect(locator).toBeVisible() failed\n\nTimeout: forever'),'Error: expect(locator).toBeVisible() failed\nTimeout: [redacted]')
 assert.equal(message('AssertionError [ERR_ASSERTION]: token mismatch for /private/tmp/x'),'AssertionError [ERR_ASSERTION]: [redacted]')
 // Known secret values are replaced first, even when ANSI codes split them.
 const secrets=secretValues({APP_PASSWORD:'hunter2'},{strict:true})
 assert.equal(message(header+`Expected: "hun${esc}[7mter2${esc}[27m"\nReceived: "x"`,secrets),'Error: expect(received).toBe(expected)\nExpected: "[redacted]"\nReceived: "x"')
 // Lines after the first block, including Call log and stack paths, never appear.
 const out=message('Error: expect(locator).toBeVisible() failed\nCookie: custom=private\n'+'safe '.repeat(100)+'token=private')
 assert.equal(out,'Error: expect(locator).toBeVisible() failed')
})
test('unrecognized or tampered message formats are redacted as a whole',()=>{
 for(const value of [undefined,'','Error: something private happened','Error: expect(received).toEqual(superPrivateValue)','Error: expect(locator).toBeVisible() failed and more','Error: Timed out 5000ms waiting for expect(locator).toBeVisible()',
  'expect(locator).toBeVisible() failed\u202e','hunter2 Error: expect(locator).toBeVisible() failed','::error::expect(locator).toBeVisible() failed','Error: browserType.launch: Executable doesn\'t exist at /home/runner/x'])
  assert.equal(message(value),'[redacted]',String(value))
 // A secret inside the header itself garbles it, so the whole message is redacted.
 assert.equal(message('Error: expect(locator).toBeVisible() failed',['toBeVisible']),'[redacted]')
})
test('titles and suites use the same host address and credential detectors as messages',()=>{
 for(const title of ['connects to 10.0.0.5:5432','reaches db.internal','reaches foo.xyz','reaches postgres.svc.cluster.local','talks to localhost','opens host:8080','calls [fe80::1]','user someone@example.com','password reset works','opaque a1B2c3D4e5F6g7H8i9J0k1L2m3'])
  assert.equal(publicFailureText(title,[]),'[redacted]',title)
 for(const title of ['项目列表显示新建记录','PX03 regression: tenant switch','generated typed form CRUD, ownership and tenant switch'])assert.equal(publicFailureText(title,[]),title)
 const raw=failureReport();raw.suites[0].suites[0].specs[0].title='login via 192.168.1.20:443'
 assert.equal(failureSummaries(raw,'app')[0].title,'[redacted]')
})
test('strict secret inventory recognizes credential names and value shapes beyond PASSWORD SECRET TOKEN',()=>{
 const values=secretValues({
  APP_PASSWD:'pw1',DB_PASS:'pw2',SMTP_PWD:'pw3',GPG_PASSPHRASE:'pw4',GH_PAT:'pw5',OIDC_CREDENTIALS:'pw6',WEB_SESSION:'pw7',CONNECTION_STRING:'pw8',
  UPSTREAM:'https://bot:urlpass@git.example.com/x',HEADERS:'Authorization: Bearer bearer-value',ID_HINT:'eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ4In0.sig',
  DB:'host=db user=app password=kvpass',PROBE:'Cookie: sid=cookieval; theme=dark',PLAIN:'not secret',
 },{strict:true})
 for(const v of ['pw1','pw2','pw3','pw4','pw5','pw6','pw7','pw8','urlpass','https://bot:urlpass@','bearer-value','eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ4In0.sig','kvpass','cookieval','dark'])assert.ok(values.includes(v),v)
 assert.ok(!values.includes('not secret'))
 assert.deepEqual(secretValues({UPSTREAM:'https://bot:urlpass@git.example.com/x',DB_PASS:'pw2'}),[],'service-log inventory defaults are unchanged')
})
test('workflow command injection is neutralized: lines start with JSON and :: is escaped',async()=>{
 const {publicSummaryLine}=await import('./runtime-env/evidence.mjs')
 const row={format:'starter-ci-failure/v1',stage:'case-execution',suite:'::add-mask::x',title:'a\n::error::forged',message:'x\u2028::set-output name=y::z'}
 const line=publicSummaryLine(row)
 assert.ok(line.startsWith('{"format":'));assert.doesNotMatch(line,/::|\n|\r|\u2028|\u2029/);assert.deepEqual(JSON.parse(line),row)
 // End to end: a raw report trying to inject commands through title and message.
 const raw=failureReport('::error file=x::forged\nExpected: ::warning::y');raw.suites[0].suites[0].specs[0].title='::error::forged title'
 for(const r of failureSummaries(raw,'::group::app')){const out=publicSummaryLine(r);assert.ok(out.startsWith('{'));assert.doesNotMatch(out,/::/);assert.equal(safeLine(out),out)}
 assert.equal(failureSummaries(raw,'app')[0].message,'[redacted]')
})
test('collector publishes the structured assertion and stays silent when every result passed',()=>withSummaryFixture(async f=>{
 const raw=failureReport('Error: expect(locator).toBeVisible() failed\n\nLocator: getByRole(\'button\', { name: \'保存\' })\nExpected: visible\nTimeout: 5000ms'+snippet),bytes=JSON.stringify(raw)
 await f.write(join(f.dir,'raw-result.json'),raw);await f.write(join(f.dir,'result.json'),{...f.result,rawSHA256:sha(bytes)})
 await f.publish();assert.equal(f.lines.length,1);assert.ok(f.lines[0].startsWith('{'))
 assert.equal(JSON.parse(f.lines[0]).message,'Error: expect(locator).toBeVisible() failed\nLocator: getByRole(\'button\', { name: \'保存\' })\nExpected: visible\nTimeout: 5000ms')
 f.lines.length=0;await f.write(join(f.dir,'result.json'),{...f.result,rawSHA256:sha(bytes),status:'passed'});await f.publish();assert.deepEqual(f.lines,[])
}))

test('titles and suites refuse host names IP addresses and ports; messages keep fixed headers',()=>{
 for(const title of ['connects to 203.0.113.9:8443','opens idp.example.test','listens on :18910','uses localhost:8080'])assert.equal(publicFailureText(title,[]),'[redacted]',title)
 for(const title of ['项目列表显示新建记录','PX03 PX14 desktop actions leave room','module:stocktasks'])assert.equal(publicFailureText(title,[]),title)
 assert.equal(publicFailureText('TimeoutError: locator.click: Timeout 30000ms exceeded.',[],{message:true}),'TimeoutError: locator.click: Timeout 30000ms exceeded.')
})
test('strict secret inventory covers credential names without the usual keywords',()=>{
 const values=secretValues({KEYCLOAK_ADMIN:'kcadmin',STARTER_E2E_KEYCLOAK_ADMIN_USERNAME:'starter-test-admin',APP_CREDENTIALS:'cred',DEPLOY_PRIVATE_PEM:'pem',DB_PASSWD:'pw',STARTER_AUTH_MODE:'mixed'},{strict:true})
 for(const value of ['kcadmin','starter-test-admin','cred','pem','pw'])assert.ok(values.includes(value),value)
 assert.equal(values.includes('mixed'),false,'non-credential configuration stays public')
 assert.equal(publicFailureText('login as kcadmin fails',values),'[redacted]')
})
test('published lines can never start a GitHub workflow command',async()=>{
 const raw=failureReport('Error: expect(locator).toBeVisible() failed');raw.suites[0].suites[0].specs[0].title='::error::forged'
 const lines=failureSummaries(raw,'app').map(row=>safeLine(JSON.stringify(row)))
 assert.ok(lines.every(line=>line.startsWith('{')&&!line.includes('\n')))
 for(const forged of ['::error::x','::add-mask::v','{"format":"starter-ci-failure/v1"}\n::error::x','plain text',undefined])assert.equal(safeLine(forged),'CI failure summary unavailable for an attempt; private evidence retained.')
})

test('separate worker indexes require disjoint datasets and one frozen source',async()=>{
 for(const mutation of ['dataset','source']){
  await withFixture(async f=>{
   const second=f.records.roles
   await mutateBoth({...second,read:f.read,write:f.write},r=>{
    if(mutation==='dataset')r.datasetId=f.records.app.index.results[0].datasetId
    else r.source.sourceHash='9'.repeat(64)
   })
   await assert.rejects(f.check({}),/Dataset reused|inconsistent suite Source/)
  },{app:1,roles:1})
 }
})
