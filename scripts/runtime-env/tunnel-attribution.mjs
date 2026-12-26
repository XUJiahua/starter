// Acceptance-only observations. Never serialize browser URLs, titles or raw errors.
import {isNativeError} from 'node:util/types'
const browserOperations=['page.goto','page.waitForURL','page.waitForEvent','page.screenshot','locator.click','locator.waitFor','browserContext.waitForEvent']
const browserErrorCodes=new Set(['ERR_ABORTED','ERR_FAILED','ERR_INSUFFICIENT_RESOURCES','ERR_HTTP2_SERVER_REFUSED_STREAM','ERR_CONNECTION_CLOSED','ERR_CONNECTION_RESET','ERR_CONNECTION_REFUSED','ERR_NAME_NOT_RESOLVED','ERR_TIMED_OUT','ERR_HTTP2_PROTOCOL_ERROR','ERR_SSL_PROTOCOL_ERROR','ERR_CERT_AUTHORITY_INVALID','ERR_CERT_COMMON_NAME_INVALID','ERR_CERT_DATE_INVALID','ERR_NETWORK_CHANGED','ERR_EMPTY_RESPONSE','ERR_HTTP_RESPONSE_CODE_FAILURE','ERR_TOO_MANY_REDIRECTS'])
const nativeStackGetter=Object.getOwnPropertyDescriptor(new Error(),'stack')?.get
function errorData(error,key){
 if(!error||typeof error!=='object')return
 try{let value=error;for(let depth=0;value&&depth<4;depth++,value=Object.getPrototypeOf(value)){
  const property=Object.getOwnPropertyDescriptor(value,key)
  if(property)return Object.hasOwn(property,'value')?property.value:undefined
 }}catch{/* No custom accessor or string conversion participates in the projection. */}
}
function errorStack(error){
 try{
  const property=Object.getOwnPropertyDescriptor(error,'stack')
  if(typeof property?.value==='string')return property.value
  // Node24 uses a lazy native stack getter. Allow only that exact getter on a
  // native Error with data-only name/message, never an application accessor.
  if(nativeStackGetter&&property?.get===nativeStackGetter&&isNativeError(error)&&typeof errorData(error,'name')==='string'&&typeof errorData(error,'message')==='string'){
   const value=Reflect.apply(nativeStackGetter,error,[]);if(typeof value==='string')return value
  }
 }catch{/* A missing or unavailable stack leaves the original error untouched. */}
 return ''
}
export function finiteBrowserError(error){
 const rawName=errorData(error,'name'),name=['TimeoutError','AssertionError','TypeError','SyntaxError','ReferenceError','Error'].includes(rawName)?rawName:'other',locations=[]
 for(const rawLine of errorStack(error).slice(0,16384).split(/\r?\n/)){
  const line=rawLine.replaceAll('\\','/')
  if(!/^\s*at\s/.test(line)||/https?:\/\/|[?#]/i.test(line))continue
  const match=/(?:^|[\s(/\\])(?:scripts\/runtime-env\/(tunnel-browser\.mjs|tunnel-onboarding\.mjs|tunnel-health\.mjs|tunnel-attribution\.mjs|tunnel-personas\.mjs)|web\/tests\/(tunnel-attribution\.spec\.js|application\.spec\.js|tunnel\.spec\.js|tunnel-oidc\.spec\.js)):(\d{1,7}):(\d{1,7})(?=\)?\s*$)/.exec(line)
  if(match&&Number(match[3])>0&&Number(match[3])<=1000000&&Number(match[4])>0&&Number(match[4])<=1000000)locations.push({file:match[1]||match[2],line:Number(match[3]),column:Number(match[4])})
  if(locations.length===8)break
 }
 // Only the bounded first API error line may identify an operation/code.
 // Call logs, locator text, URLs and arbitrary future codes are never exported.
 const message=errorData(error,'message'),first=typeof message==='string'?message.slice(0,512).split(/\r?\n/,1)[0]:''
 const operation=browserOperations.find(value=>first.startsWith(value+':'))||'unknown'
 const detail=operation==='unknown'?'':first.slice(operation.length+1).trimStart()
 const code=/^net::(ERR_[A-Z0-9_]+)(?=\s|$)/.exec(detail)?.[1]
 const browserErrorCode=browserErrorCodes.has(code)?code:detail.startsWith('Target page, context or browser has been closed')?'TARGET_CLOSED':'unknown'
 return {name,locations,operation,browserErrorCode}
}
// Only the initial GETs and held-stream failures can explain a missing login
// control or a rejected reservation. Never copy URLs or Chromium error text.
export function observeTunnelPage(page,origin){
 const row={document:null,provider:null,scriptFailed:false,crashed:false,failures:[]}
 const observe=(request,status)=>{
  const url=new URL(request.url())
  if(url.origin!==origin||request.method()!=='GET')return
  const type=request.resourceType()
  const resource=type==='document'&&url.pathname==='/'?'document':
   url.pathname==='/api/starter/auth/providers'?'provider':
   type==='script'?'script':url.pathname==='/held'?'held':null
  if(!resource)return
  if(resource==='document'||resource==='provider')row[resource]??=status
  if(resource==='script'&&(status===0||status>=400))row.scriptFailed=true
  if(status===0&&row.failures.length<8){
   const code=/^net::(ERR_[A-Z0-9_]+)$/.exec(request.failure()?.errorText)?.[1]
   row.failures.push({resource,code:browserErrorCodes.has(code)?code:'unknown'})
  }
 }
 const response=r=>observe(r.request(),r.status()),failed=request=>observe(request,0),crash=()=>{row.crashed=true}
 page.on('response',response)
 page.on('requestfailed',failed)
 page.on('crash',crash)
 return {row,close(){
  page.off('response',response)
  page.off('requestfailed',failed)
  page.off('crash',crash)
 }}
}
export function routeClass(hash){
 const path=String(hash).replace(/^#/,'').split('?')[0]
 return path==='/login'?'login':path==='/starter/account'?'account':path==='/starter/projects'?'projects':path==='/starter/tunnel'?'tunnel':/^\/starter\/tunnel\/sites\/[^/]+$/.test(path)?'tunnel-site':path==='/starter'?'home':'other'
}
export async function viewObservation(page,siteTitle,{failure=false}={}){
 try{return await page.evaluate(({siteTitle,failure})=>{
  const path=location.hash.replace(/^#/,'').split('?')[0],heading=document.querySelector('main h1')?.textContent.trim()
  const hashRoute=path==='/login'?'login':path==='/starter/account'?'account':path==='/starter/projects'?'projects':path==='/starter/tunnel'?'tunnel':/^\/starter\/tunnel\/sites\/[^/]+$/.test(path)?'tunnel-site':path==='/starter'?'home':'other'
  const committedView=heading&&siteTitle&&heading===siteTitle?'requested-site':heading==='项目管理'?'projects':heading==='工作台'?'home':heading==='我的账号'?'account':document.querySelector('.starter-login-panel')?'login':'unknown'
  const buttons=[...document.querySelectorAll('.tunnel-page button')].filter(el=>el.textContent.trim()==='打开应用')
  const extra={}
  if(failure){const visible=el=>{if(!el.getClientRects().length)return false;const value=getComputedStyle(el).visibility;if(!['visible','hidden','collapse'].includes(value))throw Error('CSS visibility unavailable');return value==='visible'},headings=[...document.querySelectorAll('main h1,main h2,main [role=heading]')];Object.assign(extra,{workbenchHeading:headings.some(el=>visible(el)&&el.textContent.trim()==='工作台'),accountHeading:headings.some(el=>visible(el)&&el.textContent.trim()==='我的账号'),visibleAlerts:Math.min(50,[...document.querySelectorAll('[role=alert]')].filter(visible).length)})}
  return {...extra,hashRoute,committedView,committedViewSource:'rendered-main-heading',launchButtons:buttons.length,launchEnabled:buttons.filter(el=>!el.disabled&&!el.closest('[inert]')).length,documentReady:document.readyState}
 },{siteTitle,failure})}catch{return {hashRoute:'unknown',committedView:'unknown',committedViewSource:'unavailable'}}
}
// One active edge page, never a context-wide request history or an HTTP probe.
export function observePersonaRequests(page,origin){
 const rows=[],requests=new WeakMap(),started=Date.now();let available=true,detached=false
 const boundedTime=()=>Math.min(180000,Math.max(0,Date.now()-started))
 const handlers={
  request(request){
   if(rows.length===8)return
   const raw=request.url();if(typeof raw!=='string'||raw.length>8192||request.method()!=='GET')return
   const url=new URL(raw);if(url.origin!==origin||url.search||url.hash||url.username||url.password||!['/api/starter/me','/api/starter/capabilities'].includes(url.pathname))return
   const row={endpoint:url.pathname.endsWith('/me')?'me':'capabilities',relativeMS:boundedTime(),status:null,finished:false,failed:false};rows.push(row);requests.set(request,row)
  },
  response(response){const row=requests.get(response.request());if(row){const status=response.status();if(Number.isInteger(status)&&status>=100&&status<=599)row.status=status}},
  requestfinished(request){const row=requests.get(request);if(row)row.finished=true},
  requestfailed(request){const row=requests.get(request);if(row)row.failed=true}
 }
 const listeners=Object.fromEntries(Object.entries(handlers).map(([event,handler])=>[event,(...args)=>{if(detached)return;try{handler(...args)}catch{available=false}}]))
 const detach=()=>{if(detached)return;detached=true;for(const [event,listener]of Object.entries(listeners))try{page.off(event,listener)}catch{available=false}}
 try{if(typeof origin!=='string'||new URL(origin).origin!==origin)throw Error('finite origin required');for(const [event,listener]of Object.entries(listeners))page.on(event,listener)}catch{available=false;detach()}
 return {detach,read:()=>({requestsStatus:available?'recorded':'unavailable',requests:rows.map(row=>({...row}))})}
}

export async function personaFailureView(page,origins,observer){
 const row={status:'unavailable',origin:'unavailable',pathClass:'unavailable',hashRoute:'unavailable',documentReady:'unavailable',workbenchHeading:null,accountHeading:null,visibleAlerts:null,requestsStatus:'unavailable',requests:[]};let timer
 try{
  const raw=page.url();if(typeof raw!=='string'||raw.length>8192)throw Error('finite URL unavailable')
  const url=new URL(raw);row.origin=['control','a','b','idp'].find(key=>origins[key]===url.origin)||'other'
  row.pathClass=url.pathname.startsWith('/realms/')?'idp':/^\/api\/starter\/auth\/oidc\/[^/]+\/callback$/.test(url.pathname)?'callback':['/login','/starter','/starter/account'].includes(url.pathname)?routeClass('#'+url.pathname):'other'
  const hash=routeClass(url.hash);row.hashRoute=['login','home','account'].includes(hash)?hash:'other'
  const view=await Promise.race([viewObservation(page,undefined,{failure:true}),new Promise(resolve=>{timer=setTimeout(()=>resolve(null),1000)})])
  const ready=errorData(view,'documentReady'),workbench=errorData(view,'workbenchHeading'),account=errorData(view,'accountHeading'),alerts=errorData(view,'visibleAlerts'),route=errorData(view,'hashRoute')
  if(['loading','interactive','complete'].includes(ready))row.documentReady=ready
  if(typeof workbench==='boolean')row.workbenchHeading=workbench
  if(typeof account==='boolean')row.accountHeading=account
  if(Number.isInteger(alerts)&&alerts>=0&&alerts<=50)row.visibleAlerts=alerts
  if(['login','home','account','other'].includes(route))row.hashRoute=route
  if(row.documentReady!=='unavailable'&&row.workbenchHeading!==null&&row.accountHeading!==null&&row.visibleAlerts!==null)row.status='recorded'
 }catch{/* Only finite unavailable fields survive observation failure. */}
 finally{clearTimeout(timer);try{Object.assign(row,observer?.read())}catch{/* Original business failure remains the primary error. */}}
 return row
}
export async function observeLaunch(h,key,transport){
 const row={case:h.caseKey||'tunnel',pageKey:'control',targetPageKey:key+(transport?'-stream':'-application'),phase:'launch-observer',at:Date.now(),requestedRoute:'tunnel-site',click:{status:'pending'},page:{status:'pending'},ownedPages:0,posts:[]}
 ;(h.attribution||=[]).push(row)
 const expectedPath='/api/starter/tenants/alpha/tunnel/applications/'+h.sites[key].applications.find(a=>a.transport===transport).id+'/launch'
 const isPost=request=>request.method()==='POST'&&new URL(request.url()).origin===h.c.origins.control&&new URL(request.url()).pathname===expectedPath
 const requestListener=request=>{if(isPost(request))row.posts.push({at:Date.now(),status:'pending'})}
 const responseListener=response=>{if(isPost(response.request())){const post=row.posts.find(p=>p.status==='pending');if(post)post.status=response.status()}}
 const pageListener=()=>{row.ownedPages++}
 h.page.on('request',requestListener);h.page.on('response',responseListener);h.context.on('page',pageListener)
 try{await h.page.evaluate(()=>{
  const key=Symbol.for('starter.acceptance.launch'),original=window.open,state={calls:0,returnedNull:0,threw:0}
  function observed(...args){state.calls++;try{const popup=Reflect.apply(original,this,args);if(popup===null)state.returnedNull++;return popup}catch(error){state.threw++;throw error}}
  window[key]={original,observed,state};window.open=observed
 })}catch{row.openObservation='unavailable'}
 return {row,async finish(){
  h.page.off('request',requestListener);h.page.off('response',responseListener);h.context.off('page',pageListener)
  try{row.synchronousOpen=await h.page.evaluate(()=>{const key=Symbol.for('starter.acceptance.launch'),v=window[key];if(!v)return null;if(window.open===v.observed)window.open=v.original;delete window[key];return v.state})}catch{row.openObservation='unavailable'}
  Object.assign(row,await viewObservation(h.page,h.sites[key].site.title));row.endedAt=Date.now()
 }}
}
export function observedResult(promise,row,key){
 // Both handlers are attached immediately. Keep the exact error object privately.
 return promise.then(value=>{row[key]={status:'fulfilled',at:Date.now()};return {status:'fulfilled',value}},error=>{row[key]={status:'rejected',at:Date.now(),error:finiteBrowserError(error)};return {status:'rejected',error}})
}
