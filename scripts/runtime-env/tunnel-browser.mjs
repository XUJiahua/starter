import {copyRegistration, registerAgent, startCommand} from './tunnel-registration.mjs'
// Acceptance operator for one finite owned tunnel Dataset. No production import.
/* global window, document, location, WebSocket, EventSource */
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {createHash} from 'node:crypto'
import assert from 'node:assert/strict'
import {Environment} from './environment.mjs'
import {TunnelResources} from './tunnel-resources.mjs'
import {json,write,fail,run} from './core.mjs'
import {enterTunnelLogin,configureTunnelPresentation,waitForTunnelControlCallback} from './tunnel-login.mjs'
import {changeTunnelRole} from './tunnel-governance.mjs'
import {acceptJITPersona,prepareEdgePersonas} from './tunnel-personas.mjs'
import {tunnelFixtureProfile} from './tunnel-profile.mjs'
import {enterLocalTunnelLogin,humanRequest} from './tunnel-local.mjs'
import {openPageTabs} from '../../web/tests/helpers/shell.js'
import {finiteBrowserError,viewObservation,observeLaunch,observedResult,observeTunnelPage} from './tunnel-attribution.mjs'

// Test/operator waits are finite; this does not alter any product deadline.
function bounded(promise,phase){let timer;return Promise.race([promise,new Promise((_,reject)=>{timer=setTimeout(()=>reject(new Error('bounded browser phase unavailable: '+phase)),10000)})]).finally(()=>clearTimeout(timer))}
const expectedAbort=record=>record.signalAborted===true&&record.errorName==='AbortError'

export class TunnelBrowser {
 coldObservations=[]
 attribution=[]
 privateFailures=[]
 static async connect(target,chromium,evidence){
  if(target.mode!=='test'||target.state!=='ready'||target.targetKind!=='tunnel-topology')fail('fresh owned tunnel test Dataset required')
  const profile=tunnelFixtureProfile(target.dataset?.fixtureVersion)
  if(target.fixture!==profile.fixture)fail('fresh owned tunnel test Dataset profile mismatch')
  const manager=new Environment(),d=await manager.select(target.instanceId)
  for(const key of ['instanceId','allocationId','managerId','task','runId'])assert.equal(d[key],target[key])
  assert.equal(d.source.sourceHash,target.source.sourceHash);assert.equal(d.build.buildId,target.build.buildId)
  assert.equal(d.tunnel.browserEndpoint,`http://127.0.0.1:${d.slot+200}`)
  assert.equal(d.fixture,profile.fixture)
  assert.deepEqual(d.tunnel.containers.map(r=>r.key).sort(),[...profile.components].sort())
  assert.equal(d.tunnel.preflights.length,profile.components.length);assert.equal(d.tunnel.beforeLoginMaterialProof.length,profile.components.length);assert.equal(d.tunnel.preflightNegatives.length,5)
  for(const ref of d.tunnel.containers)assert.ok(d.tunnel.processIdentityProofs.some(proof=>proof.containerId===ref.id&&proof.component===ref.key&&proof.phase==='started'))
  assert.ok(d.tunnel.processIdentityProofs.some(proof=>proof.component==='browser'&&proof.phase==='ready'))
  const c=await json(join(d.root,'private/tunnel/config.json'))
  assert.equal(c.authentication||'oidc',profile.authentication)
  assert.equal(c.instanceId,d.instanceId);assert.equal(c.allocationId,d.allocationId);assert.equal(c.buildId,d.build.buildId)
  const resources=new TunnelResources(manager,d)
  for(const ref of d.tunnel.containers){assert.equal((await resources.inspectContainer(ref)).State.Running,true);await resources.endpoints(ref)}
  const browser=await chromium.connectOverCDP(d.tunnel.browserEndpoint,{artifactsDir:d.tunnel.browserArtifacts,isLocal:true})
  const h=new TunnelBrowser();Object.assign(h,{manager,d,c,resources,browser,evidence,sites:{},owned:[],streams:[],events:[],responseObservers:[],steps:[],coldObservations:[]})
  await h.openController()
  return h
 }
 async openController(){
  // The default CDP tab and profile outlive the client. Own one fresh context
  // for the whole journey, including its real IdP, gateway cookies and tabs.
  try{
   this.context=await this.browser.newContext({locale:'zh-CN',acceptDownloads:true})
   this.context.setDefaultTimeout(10000)
   await configureTunnelPresentation(this.context,this.c.origins)
   this.page=await this.context.newPage()
   this.controllerObserver=observeTunnelPage(this.page,this.c.origins.control)
  }catch(error){
   try{await this.close()}catch{/* preserve the first failure, Environment owns the browser */}
   throw error
  }
 }
 async report(status){
  if(status==='failed'&&this.controllerObserver){
   this.coldObservations.push({phase:'controller page',...this.controllerObserver.row})
   await this.coldContainerObservation()
  }
  let deviceState={status:'not-collected'}
  try{
   const ref=this.d.tunnel.containers.find(r=>r.key==='pg-control'),actual=await this.resources.inspectContainer(ref)
   const ids=Object.values(this.sites).map(s=>s.agent?.id).filter(Boolean)
   if(actual.State.Running&&!actual.State.Paused&&ids.length&&ids.every(id=>/^[a-f0-9-]{36}$/.test(id))){
    const sql=`SELECT coalesce(json_agg(json_build_object('id',a.id,'generation',a.generation,'version',a.version,'enabled',a.enabled,'deleted',a.deleted,'credentialPresent',a.credential_hash<>'','siteEnabled',s.enabled,'siteDeleted',s.deleted)),'[]'::json) FROM starter_tunnel_agents a JOIN starter_tunnel_sites s ON s.id=a.site_id WHERE a.id IN (${ids.map(id=>"'"+id+"'").join(',')});`
    deviceState={status:'actual-db',at:Date.now(),rows:JSON.parse(await this.resources.exec(ref,['psql','-X','-U','operator','-d','business','-At','-v','ON_ERROR_STOP=1'],{input:sql}))}
   }
  }catch{deviceState={status:'unavailable'}}
  this.reportSnapshot={format:'starter-tunnel-browser/v1',status,phase:this.phase||null,source:this.d.source,buildId:this.d.build.buildId,artifactSHA256:this.d.build.artifactSHA256,instanceId:this.d.instanceId,datasetId:this.d.dataset.datasetId,classification:this.c.authentication==='local'?'real task bridge networks + canonical local sessions + production embedded browser':'real task bridge networks + Keycloak + production embedded browser',lastLocalIdentity:this.lastLocalIdentity||null,deviceState,steps:this.steps,events:this.events,coldObservations:this.coldObservations||[],attribution:this.attribution}
  await write(join(this.evidence,'tunnel-browser-private-errors.json'),this.privateFailures)
  await write(join(this.evidence,'tunnel-browser.json'),this.reportSnapshot)}
 recordFailure(error,pageKey,phase){
  this.privateFailures.push({case:this.caseKey||'tunnel',pageKey,phase,at:Date.now(),stack:String(error?.stack||error)})
  return finiteBrowserError(error)
 }
 captureCaseFailure(error,pageKey,phase){
  const row={case:this.caseKey||'tunnel',pageKey,phase,status:'rejected',at:Date.now()};let captureError,captureFailed=false
  try{row.error=this.recordFailure(error,pageKey,phase)}catch(capture){captureError=capture;captureFailed=true;row.error=finiteBrowserError(error)}
  this.attribution.push(row)
  if(captureFailed)this.attribution.push({case:this.caseKey||'tunnel',pageKey,phase:'case-capture',status:'rejected',at:Date.now(),error:finiteBrowserError(captureError)})
 }
 async runReportedCase(work){
  let first,failed=false,finalizationFailed=false;this.reportSnapshot=null
  const remember=(error,phase)=>{if(!failed){first=error;failed=true}this.captureCaseFailure(error,'case',phase)}
  try{await work()}catch(error){remember(error,'case-body')}
  finally{
   try{await this.report(failed?'failed':'passed')}catch(error){finalizationFailed=true;remember(error,'case-report')}
   try{await this.close()}catch(error){finalizationFailed=true;remember(error,'case-close')}
   // Re-publish only the existing finite snapshot on a finalization failure;
   // never repeat DB observations, browser actions, or the case body.
   if(finalizationFailed&&this.reportSnapshot)try{
    await write(join(this.evidence,'tunnel-browser.json'),{...this.reportSnapshot,status:'failed',attribution:this.attribution})
    await write(join(this.evidence,'tunnel-browser-private-errors.json'),this.privateFailures)
   }catch(error){remember(error,'case-publication')}
  }
  if(failed)throw first
 }
 async checkpoint(phase){this.phase=phase;await write(join(this.evidence,'tunnel-browser-progress.json'),{source:this.d.source,buildId:this.d.build.buildId,phase,at:Date.now()})}
 async close(){
  for(const page of this.owned){try{await page.evaluate(()=>{const s=window.tunnelStreams;if(s){clearInterval(s.timer);s.ws.close();s.sse.close()}});await page.close()}catch{/* exact Environment cleanup still owns all processes */}}
  this.controllerObserver?.close()
  try{await this.context?.close()}finally{await this.browser.close()}
 }
 async login(name='alice'){
  assert.ok(Object.hasOwn(this.c.people,name))
  let phase='controller-login-entry'
  try{
   if(this.c.authentication==='local'){
    await enterLocalTunnelLogin(this,this.page,name)
    const providers=await humanRequest(this.page,'/api/starter/auth/providers');assert.equal(providers.status,200);assert.equal(providers.body.data.mode,'local');assert.deepEqual(providers.body.data.providers,[])
    const me=await humanRequest(this.page,'/api/starter/me');assert.equal(me.status,200);assert.equal('gva:'+me.body.data.account.id,this.c.subjects.control[name])
    this.lastLocalIdentity={person:name,subject:'gva:'+me.body.data.account.id,tenantRoles:me.body.data.tenantRoles};this.steps.push({step:'real controller local password login '+name,passed:true});return
   }
   await enterTunnelLogin(this.context,this.page,this.c.origins.control+'/#/login')
   phase='controller-login-username';await this.page.locator('#username').fill(this.c.people[name].username)
   phase='controller-login-password';await this.page.locator('#password').fill(this.c.people[name].password)
   phase='controller-login-submit';await this.page.locator('#kc-login').click()
   phase='controller-login-callback';await this.controlCallback()
   phase='controller-login-persona';const me=await acceptJITPersona(this,'control',name,this.page)
   this.lastLocalIdentity={person:name,subject:'gva:'+me.account.id,tenantRoles:me.tenantRoles}
   this.steps.push({step:'real controller Keycloak login '+name,passed:true})
  }catch(error){
   this.phase=phase
   this.attribution.push({case:this.caseKey||'tunnel',pageKey:'control',phase,status:'rejected',at:Date.now(),error:this.recordFailure(error,'control',phase)})
   throw error
  }
 }
 async controlCallback(){
  const row={case:this.caseKey||'tunnel',pageKey:'control',phase:'control-callback-public-view',at:Date.now(),status:'pending'};this.attribution.push(row)
  try{await waitForTunnelControlCallback(this.page,this.c.origins.control);row.status='fulfilled'}
  catch(error){row.status='rejected';row.error=this.recordFailure(error,'control',row.phase);throw error}
  finally{Object.assign(row,await viewObservation(this.page));row.endedAt=Date.now()}
 }
 async seedEdges(){
  await this.page.getByRole('navigation',{name:'业务导航',exact:true}).getByRole('link',{name:'边缘隧道',exact:true}).click()
  const created=async(path,button)=>{const pending=this.page.waitForResponse(r=>new URL(r.url()).pathname===path&&r.request().method()==='POST');await this.page.getByRole('button',{name:button,exact:true}).click();const r=await pending,b=await r.json();assert.equal(r.status(),200);assert.equal(b.code,0);await this.page.locator('.tunnel-editor').waitFor({state:'detached'});return b.data}
  for(const key of ['a','b']){
   await this.checkpoint('seed-'+key+'-ui')
   if(key==='b')await this.page.getByRole('link',{name:'返回边缘隧道',exact:true}).click()
   const title=key==='a'?'边缘 A · '+('LongUnbrokenSiteLabel'.repeat(6)):'边缘 B · 独立内网应用'
   await this.page.getByRole('button',{name:'新建站点',exact:true}).click();await this.page.getByLabel('站点名称',{exact:true}).fill(title)
   const site=await created('/api/starter/tenants/alpha/tunnel/sites','保存站点');assert.equal(site.ownerId,this.c.subjects.control.alice);assert.equal(site.tenantId,'alpha');this.sites[key]={site,applications:[]}
   await this.page.getByRole('link',{name:title,exact:true}).click();await this.page.getByRole('button',{name:'新建设备',exact:true}).click();await this.page.getByLabel('设备名称',{exact:true}).fill('出站 Agent '+key.toUpperCase())
   const agent=await created('/api/starter/tenants/alpha/tunnel/sites/'+site.id+'/agents','保存设备');this.sites[key].agent=agent
   for(const transport of [false,true]){
    const publicHost=new URL(this.c.origins[transport?(key==='a'?'streamA':'streamB'):key]).host,target=transport?'http://echo-'+key+'.internal:8081':'https://app-'+key+'.internal:8444',name=transport?'传输诊断 '+key.toUpperCase():'独立 Starter '+key.toUpperCase()
    await this.page.getByRole('button',{name:'新建应用',exact:true}).click();await this.page.getByLabel('应用名称',{exact:true}).fill(name);await this.page.getByLabel('公网应用 Host',{exact:true}).fill(publicHost);await this.page.getByLabel('边缘内网目标',{exact:true}).fill(target)
    this.sites[key].applications.push({...await created('/api/starter/tenants/alpha/tunnel/sites/'+site.id+'/applications','保存应用'),transport})
   }
   const rotation=this.page.waitForResponse(r=>new URL(r.url()).pathname==='/api/starter/tenants/alpha/tunnel/agents/'+agent.id+'/rotate'&&r.request().method()==='POST')
   await this.page.getByRole('button',{name:/^(生成注册码|轮换注册)$/}).click();await this.page.locator('.el-message-box').getByRole('button',{name:'确定',exact:true}).click();assert.equal((await rotation).status(),200)
   const ref=this.d.tunnel.containers.find(r=>r.key==='agent-'+key)
   await this.checkpoint('seed-'+key+'-register')
   // Check registration while the dialog is still open on one site. On the
   // other, register after closing it and exercise the independent refresh.
   const register=code=>registerAgent(this,ref,agent.id,code)
   const material=await copyRegistration(this,agent.id,site.id,'zh-CN',key==='b'?register:undefined)
   assert.equal(await this.page.evaluate(()=>document.activeElement?.tagName==='BUTTON'&&/^(生成注册码|轮换注册)$/.test(document.activeElement.textContent.trim())),true)
   if(key==='a')await register(material.code)
   else{
    assert.equal(await this.page.getByRole('button',{name:'撤销凭据',exact:true}).isEnabled(),true)
    assert.equal(await this.page.getByText(/签发结果待核对|登记记录已变化/).count(),0)
   }
   await this.checkpoint('seed-'+key+'-connect')
   await this.resources.exec(ref,startCommand(agent.id));await this.page.getByRole('button',{name:'刷新详情',exact:true}).click()
   const card=this.page.locator('.tunnel-card').filter({has:this.page.getByRole('heading',{name:'出站 Agent '+key.toUpperCase(),exact:true})})
   for(let i=0;;i++){
    const status=this.page.waitForResponse(r=>new URL(r.url()).pathname==='/api/starter/tenants/alpha/tunnel/agents/'+agent.id+'/status'&&r.request().method()==='GET')
    await card.getByRole('button',{name:'刷新连接状态',exact:true}).click()
    const response=await status;assert.equal(response.status(),200)
    if((await response.json()).data.online)break
    if(i>=29)fail('real agent WSS did not become online');await this.page.waitForTimeout(100)
   }
   await this.checkpoint('seed-'+key+'-admit')
   const verification=this.page.waitForResponse(r=>new URL(r.url()).pathname==='/api/starter/tenants/alpha/tunnel/agents/'+agent.id+'/verify'&&r.request().method()==='POST')
   await card.getByRole('button',{name:'指定验证并准入',exact:true}).click();await this.page.locator('.el-message-box').getByRole('button',{name:'确定',exact:true}).click()
   const verified=await verification;assert.equal(verified.status(),200);assert.equal((await verified.json()).data.state,'admitted')
   await card.getByText('在线（已准入）',{exact:true}).waitFor()
   await this.checkpoint('seed-'+key+'-ready')
   this.steps.push({step:'UI approved enrollment, cleared dialog/native focus, standalone real WSS '+key,passed:true,generation:material.generation})
  }
  await write(join(this.evidence,'tunnel-resource-ids.json'),this.sites)
 }
 async launch(key,transport,{probe=true}={}){
  const f=this.sites[key],app=f.applications.find(a=>a.transport===transport),origin=this.c.origins[transport?(key==='a'?'streamA':'streamB'):key]
  this.attribution.push({case:this.caseKey||'tunnel',pageKey:'control',phase:'before-site-navigation',at:Date.now(),...await viewObservation(this.page,f.site.title)})
  await this.page.goto(this.c.origins.control+'/#/starter/tunnel/sites/'+f.site.id+'?tenant=alpha')
  const card=this.page.locator('.tunnel-card').filter({has:this.page.getByRole('heading',{name:app.title,exact:true})})
  if(probe){await card.getByRole('button',{name:'探测目标',exact:true}).click();await card.getByText('目标可达',{exact:true}).waitFor()}
  const observer=await observeLaunch(this,key,transport)
  let page
  try{
   const pending=observedResult(this.context.waitForEvent('page'),observer.row,'page')
   const click=observedResult(card.getByRole('button',{name:'打开应用',exact:true}).click(),observer.row,'click')
   const [clicked,opened]=await Promise.all([click,pending])
   if(opened.status==='fulfilled')this.owned.push(opened.value)
   for(const [phase,result] of [['click',clicked],['page',opened]])if(result.status==='rejected')this.recordFailure(result.error,'control','launch-'+phase)
   if(clicked.status==='rejected')throw clicked.error
   if(opened.status==='rejected')throw opened.error
   page=opened.value
  page.on('pageerror',error=>this.events.push({key,pageKey:key+(transport?'-stream':'-application'),case:this.caseKey||'tunnel',kind:'pageerror',at:Date.now(),error:finiteBrowserError(error)}))
  page.on('framenavigated',frame=>{if(frame===page.mainFrame())this.coldObservations.push({key,phase:'main navigation',at:Date.now(),...this.safePageLocation(page)})})
  page.on('crash',()=>this.coldObservations.push({key,phase:'page crash',at:Date.now()}))
  page.on('close',()=>this.coldObservations.push({key,phase:'page closed',at:Date.now()}))
  let authenticated=false
  page.on('response',r=>{
   if(r.status()<400)return
   const preAuthentication=!authenticated,path=new URL(r.url()).pathname
   this.responseObservers.push((async()=>{const cookieAbsent=!await r.request().headerValue('cookie');this.events.push({key,kind:'http',path,status:r.status(),at:Date.now(),gatewayCode:await r.headerValue('x-starter-tunnel-error'),gatewayStage:await r.headerValue('x-starter-tunnel-stage'),requestID:await r.headerValue('x-starter-tunnel-request-id'),expectedPreAuthentication:preAuthentication&&r.status()===401&&['/api/starter/me','/api/starter/capabilities'].includes(path),expectedCredentialOmittingMetadataProbe:path==='/__starter/preview'&&r.status()===401&&cookieAbsent,cookieAbsent})})().catch(()=>this.events.push({key,kind:'observer-error'})))
  })
  page.markAuthenticated=()=>{authenticated=true}
  const destination=await observedResult(page.waitForURL(u=>u.origin===origin&&!u.pathname.includes('/_starter/entry')),observer.row,'destination')
  if(destination.status==='rejected'){this.recordFailure(destination.error,observer.row.targetPageKey,'launch-destination');throw destination.error}
  return page
  }finally{await observer.finish()}
 }
 async startStreams(){
  for(const key of ['a','b']){
   const page=await this.launch(key,true)
   await page.evaluate(()=>{const s={wsCount:0,sseCount:0,wsClosed:false,sseErrors:0,start:performance.now()};window.tunnelStreams=s;s.ws=new WebSocket(location.origin.replace('https:','wss:')+'/ws');s.ws.onmessage=()=>s.wsCount++;s.ws.onclose=()=>s.wsClosed=true;s.timer=setInterval(()=>{if(s.ws.readyState===WebSocket.OPEN)s.ws.send('bounded-progress')},100);s.sse=new EventSource('/sse');s.sse.onmessage=()=>s.sseCount++;s.sse.onerror=()=>s.sseErrors++})
   await page.waitForFunction(()=>window.tunnelStreams.wsCount>0&&window.tunnelStreams.sseCount>0,null,{timeout:10000});this.streams.push({key,page})
  }
 }
 async coldContainerObservation(phase='failure-only browser resource observation'){
  if(this.coldContainerObserved)return;this.coldContainerObserved=true
  const ref=this.d.tunnel.containers.find(r=>r.key==='browser'),code=`const fs=require('node:fs');const read=p=>fs.readFileSync(p,'utf8').trim();if(read('/proc/self/cgroup')!=='0::/'){process.stdout.write(JSON.stringify({status:'private cgroup namespace not observed'}));process.exit(0)}const fields=(p,keys)=>Object.fromEntries(read(p).split('\\n').map(l=>l.split(' ')).filter(([k,v])=>keys.includes(k)&&/^\\d+$/.test(v)).map(([k,v])=>[k,Number(v)]));process.stdout.write(JSON.stringify({status:'actual private browser cgroup',memoryBytes:Number(read('/sys/fs/cgroup/memory.current')),peakBytes:Number(read('/sys/fs/cgroup/memory.peak')),tmpFreeBytes:fs.statfsSync('/tmp').bavail*fs.statfsSync('/tmp').bsize,events:fields('/sys/fs/cgroup/memory.events',['low','high','max','oom','oom_kill','oom_group_kill']),cpu:fields('/sys/fs/cgroup/cpu.stat',['usage_usec','user_usec','system_usec','nr_periods','nr_throttled','throttled_usec'])}));`
  try{const facts=JSON.parse(await this.resources.exec(ref,['node','-e',code]));this.coldObservations.push({phase,at:Date.now(),facts})}catch{this.coldObservations.push({phase:'failure-only browser resource observation unavailable',at:Date.now()})}
 }
 safePageLocation(page){
  try{const u=new URL(page.url());return {origin:Object.entries(this.c.origins).find(([,origin])=>origin===u.origin)?.[0]||'other',route:u.pathname.includes('/callback')?'callback':u.pathname.startsWith('/realms/')?'identity-provider':u.pathname==='/'?(u.hash.startsWith('#/login')?'login':u.hash.startsWith('#/starter')?'application':'root'):'other'}}catch{return {origin:'unavailable',route:'unavailable'}}
 }
 async observeCold(key,page,phase){
  const row={key,pageKey:key+'-application',case:this.caseKey||'tunnel',phase,at:Date.now(),...this.safePageLocation(page),closed:page.isClosed()}
  if(!row.closed){let timer;try{Object.assign(row,await Promise.race([page.evaluate(()=>({documentReady:document.readyState,visibility:document.visibilityState,focused:document.hasFocus(),loginButtons:[...document.querySelectorAll('button')].filter(b=>b.textContent.trim()==='使用 本任务 Keycloak 登录').length})),new Promise((_,reject)=>{timer=setTimeout(()=>reject(new Error('finite page observation unavailable')),1000)})]))}catch{row.observation='unavailable'}finally{clearTimeout(timer)}}
  Object.assign(row,await viewObservation(page));this.coldObservations.push(row)
 }
 async initialColdPage(key){
  let phase='cold-initial-launch'
  try{
   const page=await this.launch(key,false);phase='cold-initial-login-wait'
   await page.getByRole('button',{name:'使用 本任务 Keycloak 登录',exact:true}).waitFor()
   phase='cold-initial-login-observation';await this.observeCold(key,page,'first login control visible');return page
  }catch(error){this.captureCaseFailure(error,key+'-application',phase);throw error}
 }
 async coldBootstrap(){
  assert.notEqual(this.c.authentication,'local');await prepareEdgePersonas(this)
  const cdp=await this.context.newCDPSession(this.page);await cdp.send('Network.clearBrowserCache');await cdp.detach()
  await this.startStreams()
  const pages=[];for(const key of ['a','b'])pages.push({key,page:await this.initialColdPage(key)})
  const upload=this.streams[0].page.evaluate(async()=>{let remaining=32*1024*1024;const body=new ReadableStream({pull(controller){if(!remaining){controller.close();return}const size=Math.min(65536,remaining);controller.enqueue(new Uint8Array(size));remaining-=size}},{highWaterMark:1,size:()=>1});const r=await fetch('/upload?file=bounded',{method:'POST',body,duplex:'half'});const result=await r.json(),protocol=performance.getEntriesByName(location.origin+'/upload?file=bounded').at(-1)?.nextHopProtocol||'unknown';return {status:r.status,body:result,protocol,chunkBytes:65536,generatedBytes:32*1024*1024-remaining}}).then(value=>{this.coldObservations.push({phase:'upload settled',at:Date.now(),status:value.status,bytes:value.body?.bytes});return {value}},()=>{this.coldObservations.push({phase:'upload rejected',at:Date.now()});return {failed:true}})
  const loginResults=await Promise.allSettled(pages.map(async({key,page})=>{
   const redirects=[];page.on('request',r=>{const u=new URL(r.url());if(r.isNavigationRequest()&&u.origin===this.c.origins.idp&&u.searchParams.has('client_id'))redirects.push({clientId:u.searchParams.get('client_id'),redirectURI:u.searchParams.get('redirect_uri')})})
   await this.observeCold(key,page,'before concurrent login click')
   try{await page.getByRole('button',{name:'使用 本任务 Keycloak 登录',exact:true}).click()}catch(error){await this.observeCold(key,page,'concurrent login click failed');this.coldFocusProbe=(this.coldFocusProbe||Promise.resolve()).then(async()=>{await this.coldContainerObservation();try{await page.bringToFront();await this.observeCold(key,page,'failure-only foreground probe')}catch{this.coldObservations.push({key,phase:'failure-only foreground probe unavailable',at:Date.now()})}});await this.coldFocusProbe;throw error}
   let phase='cold-application-url'
   try{await page.waitForURL(u=>u.origin===this.c.origins[key]&&!u.pathname.includes('/callback')&&!u.hash.startsWith('#/login'));await page.getByRole('main').getByRole('heading',{name:'工作台',exact:true}).waitFor();await page.goto(this.c.origins[key]+'/#/starter/projects?tenant=alpha');await this.observeCold(key,page,'after concurrent application URL');phase='cold-new-project-visible';await page.getByRole('button',{name:'新建项目',exact:true}).waitFor();await this.observeCold(key,page,'exact New Project visible');page.markAuthenticated()}
   catch(error){this.attribution.push({case:this.caseKey||'tunnel',pageKey:key+'-application',phase,at:Date.now(),error:this.recordFailure(error,key+'-application',phase),...await viewObservation(page)});throw error}
   const me=await page.evaluate(async()=>{const r=await fetch('/api/starter/me');return {status:r.status,body:await r.json()}});assert.equal(me.status,200);assert.equal('gva:'+me.body.data.account.id,this.c.subjects[key].alice);assert.notEqual('gva:'+me.body.data.account.id,this.c.subjects.control.alice)
   assert.ok(redirects.some(v=>v.clientId===this.c.clients[key].clientId&&v.redirectURI===this.c.origins[key]+'/api/starter/auth/oidc/'+this.c.clients[key].providerId+'/callback'))
   this.steps.push({step:'concurrent cold edge independent OIDC/client/public callback '+key,passed:true,redirects})
  }))
  const loginFailure=loginResults.find(r=>r.status==='rejected');if(loginFailure)throw loginFailure.reason
  const uploaded=await upload;assert.equal(uploaded.failed,undefined);assert.equal(uploaded.value.status,200);assert.equal(uploaded.value.protocol,'h2');assert.equal(uploaded.value.generatedBytes,32*1024*1024);await this.coldContainerObservation('after bounded streaming upload browser resource observation');assert.equal(uploaded.value.body.bytes,32*1024*1024);assert.equal(uploaded.value.body.method,'POST');assert.equal(uploaded.value.body.query,'file=bounded');assert.equal(uploaded.value.body.identityHeaderAbsent,true);assert.ok(!uploaded.value.body.cookieNames.some(name=>['__Host-starter_gateway'].includes(name)))
  const digest=createHash('sha256'),chunk=Buffer.alloc(65536);for(let i=0;i<512;i++)digest.update(chunk);assert.equal(uploaded.value.body.sha256,digest.digest('hex'))
  this.steps.push({step:'legal32MiB upload while both cold bootstraps and existing WS/SSE progress',passed:true,bytes:uploaded.value.body.bytes,protocol:uploaded.value.protocol,chunkBytes:uploaded.value.chunkBytes,generatedBytes:uploaded.value.generatedBytes})
  for(const {key,page}of pages){
   await page.getByRole('button',{name:'新建项目',exact:true}).click();await page.getByRole('textbox',{name:'项目名称',exact:true}).fill('真实隧道业务 '+key)
   const saved=page.waitForResponse(r=>new URL(r.url()).pathname==='/api/starter/tenants/alpha/projects'&&r.request().method()==='POST');await page.getByRole('dialog').getByRole('button',{name:'保存',exact:true}).click();const r=await saved,b=await r.json();assert.equal(r.status(),200);assert.equal(b.code,0);assert.equal(b.data.ownerId,this.c.subjects[key].alice)
   const cookies=(await this.context.cookies(this.c.origins[key])).map(({name,domain,secure,httpOnly,sameSite})=>({name,domain,secure,httpOnly,sameSite}));assert.ok(cookies.some(c=>c.name==='__Host-starter_oidc'&&c.domain===new URL(this.c.origins[key]).hostname&&c.secure&&c.httpOnly));
   this.steps.push({step:'independent edge business UI mutation/standard cookie isolated '+key,passed:true,cookies})
  }
  const elapsed=Math.min(...await Promise.all(this.streams.map(({page})=>page.evaluate(()=>performance.now()-window.tunnelStreams.start))));if(elapsed<35500)await this.page.waitForTimeout(35500-elapsed)
  for(const {key,page}of this.streams){const metrics=await page.evaluate(()=>{const s=window.tunnelStreams;return {milliseconds:performance.now()-s.start,wsCount:s.wsCount,sseCount:s.sseCount,wsClosed:s.wsClosed,sseErrors:s.sseErrors}});const passed=!metrics.wsClosed&&metrics.sseErrors===0&&metrics.wsCount>50&&metrics.sseCount>50&&metrics.milliseconds>=35000;this.steps.push({step:'real WS/SSE35s across bootstrap/upload '+key,passed,metrics});assert.equal(passed,true)}
  await Promise.all(this.responseObservers)
  assert.deepEqual(this.events.filter(e=>!e.expectedPreAuthentication&&!e.expectedCredentialOmittingMetadataProbe),[])
 }
 async permissions(){
  const site=this.sites.a,app=site.applications.find(a=>!a.transport)
  const request=(path,method='GET',body)=>humanRequest(this.page,'/api/starter/tenants/'+path,method,body)
  for(const name of ['reader','manager','foreignowner','nomember','operator']){
   await this.login(name)
   const list=await request('alpha/tunnel/sites?limit=1&offset=0')
   if(['nomember','operator'].includes(name)){assert.equal(list.status,403);this.steps.push({step:'bound '+name+' no membership/data-range bypass',passed:true});continue}
   assert.equal(list.status,200)
   if(name==='foreignowner'){
    assert.deepEqual(list.body.data,[]);assert.equal((await request('alpha/tunnel/sites/'+site.site.id)).status,404)
    assert.equal((await request('beta/tunnel/sites')).status,403)
    assert.equal((await request('alpha/tunnel/sites','POST',{title:'forged owner/tenant',enabled:true,ownerId:this.c.subjects.control.alice,tenantId:'beta'})).status,400)
    assert.equal((await request('alpha/tunnel/applications/'+app.id+'/launch','POST',{version:app.version})).status,404)
    this.steps.push({step:'foreign owner scoped before pagination/foreign tenant/forged owner DTO/launch',passed:true});continue
   }
   await this.page.goto(this.c.origins.control+'/#/starter/tunnel?tenant=alpha');await this.page.locator('.tunnel-card').first().waitFor()
   if(name==='reader'){assert.equal(await this.page.getByRole('button',{name:'新建站点',exact:true}).count(),0);assert.equal(await this.page.getByRole('button',{name:'编辑站点',exact:true}).count(),0)}
   await this.page.locator('.tunnel-card').filter({has:this.page.getByRole('heading',{name:site.site.title,exact:true})}).getByRole('link',{name:/查看详情/}).click()
   await this.page.getByRole('heading',{name:app.title,exact:true}).waitFor();await this.page.getByRole('heading',{name:'出站 Agent A',exact:true}).waitFor()
   assert.equal(await this.page.getByRole('button',{name:'打开应用',exact:true}).count(),0)
   assert.equal((await request('alpha/tunnel/applications/'+app.id+'/launch','POST',{version:app.version})).status,403)
   if(name==='reader'){
    for(const action of ['探测目标','生成注册码','轮换注册','核对注册记录','撤销凭据','新建设备','新建应用','编辑应用','编辑设备'])assert.equal(await this.page.getByRole('button',{name:action,exact:true}).count(),0)
    assert.equal((await request('alpha/tunnel/applications/'+app.id+'/probe','POST',{})).status,403)
    assert.equal((await request('alpha/tunnel/sites','POST',{title:'denied readonly',enabled:true})).status,403)
    assert.equal((await request('alpha/tunnel/agents/'+site.agent.id+'/rotate','POST',{version:3})).status,403)
   }else{assert.equal(await this.page.getByRole('button',{name:'探测目标',exact:true}).count(),2);assert.equal(await this.page.getByRole('button',{name:/^(生成注册码|轮换注册)$/}).count(),1)}
   this.steps.push({step:name+' detail without editing; independent write/connect/probe/credential controls and API',passed:true})
  }
  await this.login('connector')
  const edge=await this.launch('a',false,{probe:false})
  const anonymous=await edge.evaluate(async()=>{
   const statuses=[]
   for(const [path,method]of [['/api/starter/me','GET'],['/api/starter/tenants/alpha/projects','GET'],['/api/starter/tenants/alpha/projects','POST']]){
    const r=await fetch(path,{method,...(method==='POST'?{headers:{'Content-Type':'application/json'},body:JSON.stringify({title:'control identity must not transfer'})}:{})});statuses.push(r.status)
   }
   return statuses
  })
  assert.deepEqual(anonymous,[401,401,401])
  this.steps.push({step:'positive control connect never authenticates the independent edge application',passed:true})
 }
 async independentEdgeIdentity(){
  assert.notEqual(this.c.authentication,'local')
  await prepareEdgePersonas(this,'connect')
  await this.login('connector')
  const edge=await this.launch('a',false,{probe:false})
  await edge.getByRole('button',{name:'使用 本任务 Keycloak 登录',exact:true}).click();await edge.waitForURL(u=>u.origin===this.c.origins.a&&!u.pathname.includes('/callback')&&!u.hash.startsWith('#/login'))
  const denied=await edge.evaluate(async()=>{const me=await fetch('/api/starter/me'),read=await fetch('/api/starter/tenants/alpha/projects'),write=await fetch('/api/starter/tenants/alpha/projects',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({title:'control connect does not grant edge write'})});return {meStatus:me.status,me:await me.json(),read:read.status,write:write.status}})
  assert.equal(denied.meStatus,200);assert.equal('gva:'+denied.me.data.account.id,this.c.subjects.a.connector);assert.equal(denied.read,403);assert.equal(denied.write,403)
  this.steps.push({step:'positive control connect with independent edge local binding but zero business permissions',passed:true})
 }
 async cancellation(){
  await this.startStreams()
  const browserComponent=this.d.tunnel.containers.find(ref=>ref.key==='browser'),local=JSON.parse(await this.resources.exec(browserComponent,['/release/tunnel-fixture','-probe-stdin'],{input:JSON.stringify({mode:'probe',targets:['127.0.0.1:9224']})}));assert.equal(local.probes.length,1);assert.equal(local.probes[0].connected,false)
  const oraclePage=await this.context.newPage();let probe
  try{
   assert.equal((await oraclePage.goto('http://127.0.0.1:9223/')).status(),421) // Owned shim's denied entry gives a controlled local document, no debugger data.
   probe=await oraclePage.evaluate(async()=>{
    const controller=new AbortController(),limit=setTimeout(()=>controller.abort(),1000)
    try{return await fetch('http://127.0.0.1:9224/',{credentials:'omit',signal:controller.signal}).then(()=>({resolved:true}),error=>({signalAborted:controller.signal.aborted,errorName:['AbortError','TypeError','TimeoutError','NetworkError','SecurityError','Error'].includes(error?.name)?error.name:'other',at:Date.now()}))}finally{clearTimeout(limit);controller.abort()}
   })
  }finally{await oraclePage.close()}
  const rejects=probe.signalAborted===false&&!expectedAbort(probe)&&typeof probe.errorName==='string'
  this.steps.push({step:'controlled absent browser-local TCP endpoint rejects before abort; shared fetch oracle does not swallow it',passed:rejects,probe});assert.equal(rejects,true)
  const waves=await this.streams.find(s=>s.key==='a').page.evaluate(async()=>{
   const rows=[]
   for(let wave=0;wave<20;wave++){
    const cancellation=new AbortController(),failures=[],rejections=[],pending=Array.from({length:6},(_,index)=>fetch('/slow?wave='+wave+'-'+index,{signal:cancellation.signal}).then(r=>{if(r.status>=400)failures.push({phase:'HTTP failure',signalAborted:cancellation.signal.aborted,status:r.status,at:Date.now(),gatewayCode:r.headers.get('x-starter-tunnel-error'),gatewayStage:r.headers.get('x-starter-tunnel-stage'),requestID:r.headers.get('x-starter-tunnel-request-id')});return {status:r.status}},error=>{const signalAborted=cancellation.signal.aborted,record={index,signalAborted,phase:signalAborted?'after explicit abort':'before explicit abort',errorName:['AbortError','TypeError','TimeoutError','NetworkError','SecurityError','Error'].includes(error?.name)?error.name:'other',at:Date.now()};rejections.push(record);return record}))
    await new Promise(resolve=>setTimeout(resolve,40));cancellation.abort();await Promise.all(pending)
    if(failures.length||rejections.some(r=>!r.signalAborted||r.errorName!=='AbortError')){rows.push({wave,failures,rejections});break}
    const response=await fetch('/?independent-progress='+wave),row={wave,rejections,status:response.status,at:Date.now(),gatewayCode:response.headers.get('x-starter-tunnel-error'),gatewayStage:response.headers.get('x-starter-tunnel-stage'),requestID:response.headers.get('x-starter-tunnel-request-id')};await response.body.cancel();rows.push(row)
    if(response.status!==200)break
   }
   return rows
  })
  await Promise.all(this.responseObservers)
  const passed=waves.length===20&&waves.every(row=>row.status===200&&!row.failures&&row.rejections.every(expectedAbort))
  this.steps.push({step:'bounded six canceled GETs per wave preserve independent uncanceled live-authorized progress',passed,waves})
  assert.equal(passed,true)
  const elapsed=Math.min(...await Promise.all(this.streams.map(({page})=>page.evaluate(()=>performance.now()-window.tunnelStreams.start))));if(elapsed<35500)await this.page.waitForTimeout(35500-elapsed)
  for(const {key,page}of this.streams){const metrics=await page.evaluate(()=>{const s=window.tunnelStreams;return {milliseconds:performance.now()-s.start,wsCount:s.wsCount,sseCount:s.sseCount,wsClosed:s.wsClosed,sseErrors:s.sseErrors}});this.steps.push({step:'each edge WS/SSE survives bounded cancellation waves35s '+key,passed:!metrics.wsClosed&&!metrics.sseErrors&&metrics.milliseconds>=35000,metrics});assert.equal(!metrics.wsClosed&&!metrics.sseErrors&&metrics.milliseconds>=35000,true)}
 }
 async ui(){
  const page=this.page,base=this.c.origins.control,listHash='#/starter/tunnel?tenant=alpha',site=this.sites.a
  await page.goto(base+'/'+listHash)
  // Return state is module-local history state; canonical tenant URL stays stable.
  for(let i=0;i<19;i++){
   const created=await page.evaluate(async(i)=>{const r=await fetch('/api/starter/tenants/alpha/tunnel/sites',{method:'POST',headers:{'Content-Type':'application/json','x-token':localStorage.getItem('token')||''},body:JSON.stringify({title:'分页站点 '+i,enabled:true})});return {status:r.status,body:await r.json()}},i)
   assert.equal(created.status,200);assert.equal(created.body.code,0)
  }
  await page.getByRole('button',{name:'刷新站点',exact:true}).click()
  await page.getByRole('button',{name:'下一页',exact:true}).click();await page.getByText('第 2 页',{exact:true}).waitFor()
  await page.locator('.tunnel-card').first().getByRole('link',{name:/^查看详情：/}).click();await page.getByRole('link',{name:'返回边缘隧道',exact:true}).click();await page.getByText('第 2 页',{exact:true}).waitFor()
  assert.equal(new URL(page.url()).hash,listHash)
  const tabs=page.getByRole('navigation',{name:'已打开页面',exact:true})
  if(openPageTabs)assert.equal(await tabs.getByRole('link',{name:'边缘隧道',exact:true}).count(),1)
  else assert.equal(await tabs.count(),0)
  this.steps.push({step:'canonical tenant list/detail/back; page2 restored without duplicate list tab',passed:true})
  const card=page.locator('.tunnel-card').first(),original=await card.getByRole('heading').textContent()
  await card.getByRole('button',{name:'编辑站点',exact:true}).click()
  const field=page.getByRole('textbox',{name:'站点名称',exact:true})
  assert.equal(await field.evaluate(el=>el===document.activeElement),true)
  await field.fill(original+' 键盘草稿');const draft=await field.inputValue()
  let enteredRefresh,refreshRequest,continued=false
  const refreshHeld=new Promise(resolve=>{enteredRefresh=resolve}),refreshCDP=await this.context.newCDPSession(page),writes=[]
  const recordWrite=request=>{if(request.method()==='POST'&&new URL(request.url()).pathname.startsWith('/api/starter/tenants/alpha/tunnel/sites'))writes.push('mutation')}
  page.on('request',recordWrite)
  refreshCDP.on('Fetch.requestPaused',event=>{refreshRequest=event.requestId;enteredRefresh()})
  await refreshCDP.send('Fetch.enable',{patterns:[{urlPattern:base+'/api/starter/capabilities',requestStage:'Request'}]})
  try{
   const refreshed=page.waitForResponse(r=>new URL(r.url()).pathname==='/api/starter/capabilities');await page.evaluate(()=>window.dispatchEvent(new Event('focus')));await bounded(refreshHeld,'capability pause')
   const save=page.locator('.tunnel-editor').getByRole('button',{name:'保存站点',exact:true})
   assert.equal(await save.isDisabled(),true)
   assert.equal(await field.evaluate(el=>el===document.activeElement),true)
   const box=await save.boundingBox();assert.ok(box);await page.mouse.click(box.x+box.width/2,box.y+box.height/2);await field.press('Enter')
   await page.locator('.tunnel-editor').dispatchEvent('submit') // Invoke the original submit path without relying on native disabled controls.
   assert.equal(await field.inputValue(),draft);assert.equal(await field.evaluate(el=>el===document.activeElement),true)
   continued=true;await refreshCDP.send('Fetch.continueRequest',{requestId:refreshRequest});await refreshed
   await page.waitForFunction(()=>[...document.querySelectorAll('.tunnel-editor button')].some(b=>b.textContent.trim()==='保存站点'&&!b.disabled))
   assert.deepEqual(writes,[])
   this.steps.push({step:'live held capability refresh keeps draft/focus; real pointer and Enter emit no writes; save recovers',passed:true})
  }finally{
   if(refreshRequest&&!continued)await refreshCDP.send('Fetch.continueRequest',{requestId:refreshRequest})
   await refreshCDP.send('Fetch.disable');await refreshCDP.detach();page.off('request',recordWrite)
  }
  assert.equal(await field.inputValue(),draft);assert.equal(await field.evaluate(el=>el===document.activeElement),true)
  await field.press('Tab');await page.keyboard.press('Shift+Tab')
  const screenshot=async(mode,width)=>{
   await page.setViewportSize({width,height:1000});await field.scrollIntoViewIfNeeded();await field.focus()
   assert.equal(await page.locator('dialog[open]').count(),0)
   if(await page.locator('dialog.tunnel-material input').count())assert.ok(await page.locator('dialog.tunnel-material input').evaluate(input=>input.value===''))
   const metrics=await field.evaluate(el=>{const inner=getComputedStyle(el),outer=getComputedStyle(el.closest('.el-input__wrapper'));return {innerStyle:inner.outlineStyle,innerWidth:inner.outlineWidth,wrapperStyle:outer.outlineStyle,wrapperWidth:outer.outlineWidth,wrapperShadow:outer.boxShadow,wrapperColor:outer.outlineColor,overflow:document.documentElement.scrollWidth>innerWidth,active:el===document.activeElement}})
   assert.equal(metrics.active,true);assert.equal(metrics.wrapperStyle,'solid');assert.ok(parseFloat(metrics.wrapperWidth)>=2);assert.equal(metrics.wrapperShadow,'none');assert.ok(metrics.innerStyle==='none'||parseFloat(metrics.innerWidth)===0);assert.equal(metrics.overflow,false)
   const path=join(this.evidence,'ordinary-ui-source-'+this.d.source.commit+'-build-'+this.d.build.buildId+'-'+mode+'-'+width+'.png');await page.screenshot({path});const sha256=createHash('sha256').update(await fs.readFile(path)).digest('hex')
   this.steps.push({step:'ordinary keyboard editor focus '+mode+' '+width,passed:true,source:this.d.source,buildId:this.d.build.buildId,path,sha256,category:'ordinary material-free editor focus',metrics})
  }
  for(const mode of ['normal','forced-colors']){await page.emulateMedia({forcedColors:mode==='normal'?'none':'active'});for(const width of [1440,1280,390,320])await screenshot(mode,width)}
  await page.emulateMedia({forcedColors:'none'});await page.setViewportSize({width:1440,height:1000})
  await page.locator('.tunnel-editor').getByRole('button',{name:'取消',exact:true}).click()
  await page.waitForFunction(()=>document.activeElement?.tagName==='BUTTON'&&document.activeElement.textContent.trim()==='编辑站点')
  assert.equal(await page.locator('.tunnel-editor').count(),0)
  this.steps.push({step:'explicit editor initial focus; background refresh preserves draft/focus; Cancel restores invoker',passed:true})
  await page.goto(base+'/#/starter/tunnel/sites/'+site.site.id+'?tenant=alpha')
  const app=site.applications.find(a=>!a.transport),appCard=page.locator('.tunnel-card').filter({has:page.getByRole('heading',{name:app.title,exact:true})})
  await appCard.getByRole('button',{name:'编辑应用',exact:true}).click();assert.equal(await page.getByRole('textbox',{name:'应用名称',exact:true}).evaluate(el=>el===document.activeElement),true)
  const target=page.getByRole('textbox',{name:'边缘内网目标',exact:true}),example=await target.getAttribute('placeholder');assert.equal(example,'https://app.internal:8443');await target.fill(example);assert.equal(await target.evaluate(el=>el.checkValidity()),true)
  await page.locator('.tunnel-editor').getByRole('button',{name:'取消',exact:true}).click();await page.waitForFunction(()=>document.activeElement?.textContent?.trim()==='编辑应用')
  this.steps.push({step:'visible target example accepts origin syntax; application Cancel restores invoker',passed:true})
  const agentPath='/api/starter/tenants/alpha/tunnel/agents/'+site.agent.id
  const readAgent=()=>page.evaluate(async(path)=>{const r=await fetch(path,{headers:{'x-token':localStorage.getItem('token')||''}});return {status:r.status,body:await r.json()}},agentPath)
  const before=await readAgent();assert.equal(before.status,200)
  await this.checkpoint('before lost rotation response')
  const cdp=await this.context.newCDPSession(page);let lostStatus,resolveLoss;const lost=new Promise(resolve=>{resolveLoss=resolve})
  cdp.on('Fetch.requestPaused',event=>{void(async()=>{lostStatus=event.responseStatusCode;await cdp.send('Fetch.failRequest',{requestId:event.requestId,errorReason:'Aborted'});resolveLoss()})()})
  await cdp.send('Fetch.enable',{patterns:[{urlPattern:base+agentPath+'/rotate',requestStage:'Response'}]})
  try{
   await page.getByRole('button',{name:/^(生成注册码|轮换注册)$/}).click();await page.locator('.el-message-box').getByRole('button',{name:'确定',exact:true}).click();await bounded(lost,'committed rotation response pause');assert.equal(lostStatus,200)
   await page.waitForFunction(()=>[...document.querySelectorAll('.tunnel-page button')].some(b=>/^(生成注册码|轮换注册)$/.test(b.textContent.trim())&&b.disabled))
  }finally{await cdp.send('Fetch.disable');await cdp.detach()}
  const after=await readAgent();assert.equal(after.status,200);assert.equal(after.body.data.generation,before.body.data.generation+1)
  assert.equal(await page.locator('dialog[open]').count(),0)
  const reloadCDP=await this.context.newCDPSession(page);let rowRequest,continuedRow=false,enteredRow
  const rowHeld=new Promise(resolve=>{enteredRow=resolve}),rotationWrites=[],observeRotation=request=>{if(request.method()==='POST'&&new URL(request.url()).pathname===agentPath+'/rotate')rotationWrites.push('rotate')}
  reloadCDP.on('Fetch.requestPaused',event=>{rowRequest=event.requestId;enteredRow()});page.on('request',observeRotation)
  await reloadCDP.send('Fetch.enable',{patterns:[{urlPattern:base+'/api/starter/tenants/alpha/tunnel/sites/'+site.site.id+'/agents*',requestStage:'Request'}]})
  try{
   const refresh=page.waitForResponse(r=>new URL(r.url()).pathname==='/api/starter/capabilities');await page.getByRole('button',{name:'刷新权限',exact:true}).click();await refresh;await bounded(rowHeld,'fresh agent row after unknown result')
   const rotate=page.getByRole('button',{name:/^(生成注册码|轮换注册)$/});assert.equal(await rotate.isDisabled(),true)
   const box=await rotate.boundingBox();assert.ok(box);await page.mouse.click(box.x+box.width/2,box.y+box.height/2);await rotate.dispatchEvent('click')
   assert.deepEqual(rotationWrites,[]);assert.equal(await page.locator('.el-message-box:visible').count(),0)
   continuedRow=true;await reloadCDP.send('Fetch.continueRequest',{requestId:rowRequest})
   const check=page.getByRole('button',{name:'核对注册记录',exact:true})
   await page.waitForFunction(()=>[...document.querySelectorAll('.tunnel-page button')].some(b=>b.textContent.trim()==='核对注册记录'&&!b.disabled))
   assert.equal(await rotate.isDisabled(),true)
   const registration=page.waitForResponse(r=>new URL(r.url()).pathname===agentPath+'/registration'&&r.request().method()==='GET')
   await check.click()
   assert.equal((await (await registration).json()).data.generation,after.body.data.generation)
   await page.waitForFunction(()=>[...document.querySelectorAll('.tunnel-page button')].some(b=>/^(生成注册码|轮换注册)$/.test(b.textContent.trim())&&!b.disabled))
   const agentCard=page.locator('.tunnel-card').filter({has:page.getByRole('heading',{name:'出站 Agent A',exact:true})});assert.equal(await agentCard.locator('dd').nth(1).textContent(),String(after.body.data.version));assert.deepEqual(rotationWrites,[])
   this.steps.push({step:'caps ready with local row still pending keeps credential clicks/handler locked until the version and registration are checked',passed:true})
  }finally{if(rowRequest&&!continuedRow)await reloadCDP.send('Fetch.continueRequest',{requestId:rowRequest});await reloadCDP.send('Fetch.disable');await reloadCDP.detach();page.off('request',observeRotation)}
  await this.checkpoint('before explicit fresh rotation after unknown response')
  await page.getByRole('button',{name:/^(生成注册码|轮换注册)$/}).click();await page.locator('.el-message-box').getByRole('button',{name:'确定',exact:true}).click();const material=page.locator('dialog[open]');await material.getByRole('heading',{name:'注册 Agent',exact:true}).waitFor()
  const fresh=await readAgent();assert.equal(fresh.body.data.generation,after.body.data.generation+1)
  await material.getByRole('button',{name:'关闭并清除',exact:true}).click();await material.waitFor({state:'hidden'});assert.ok(await page.locator('dialog.tunnel-material input').evaluate(input=>input.value===''))
  this.steps.push({step:'fault-injected live committed rotation response lost; writes lock; refresh+explicit new rotation only',passed:true,firstGeneration:before.body.data.generation,lostGeneration:after.body.data.generation,newGeneration:fresh.body.data.generation})
  await this.checkpoint('before lost credential revocation response')
  const revoke=page.getByRole('button',{name:'撤销凭据',exact:true}),rotation=page.getByRole('button',{name:'轮换注册',exact:true})
  const revokeCDP=await this.context.newCDPSession(page),revoked=Promise.withResolvers(),credentialPosts=[]
  const observeCredential=request=>{
   if(request.method()==='POST'&&new URL(request.url()).pathname.startsWith(agentPath+'/'))credentialPosts.push(new URL(request.url()).pathname)
  }
  revokeCDP.on('Fetch.requestPaused',event=>{
   revokeCDP.send('Fetch.failRequest',{requestId:event.requestId,errorReason:'Aborted'}).then(()=>revoked.resolve(event.responseStatusCode),revoked.reject)
  })
  page.on('request',observeCredential)
  try{
   await revokeCDP.send('Fetch.enable',{patterns:[{urlPattern:base+agentPath+'/revoke',requestStage:'Response'}]})
   await revoke.click()
   await page.locator('.el-message-box').getByRole('button',{name:'确定',exact:true}).click()
   assert.equal(await bounded(revoked.promise,'committed revocation response pause'),200)
   await page.getByText(/撤销结果待核对/).waitFor()
   // Transport failure invalidates the global permission snapshot first.
   const detail=page.getByRole('button',{name:'刷新详情',exact:true})
   assert.ok(await detail.isDisabled())
   const refreshed=page.waitForResponse(r=>new URL(r.url()).pathname.endsWith('/sites/'+site.site.id+'/agents'))
   await page.getByRole('button',{name:'刷新权限',exact:true}).click()
   assert.equal((await refreshed).status(),200)
   await page.waitForFunction(()=>[...document.querySelectorAll('.tunnel-page button')].some(b=>b.textContent.trim()==='核对注册记录'&&!b.disabled))
   assert.ok(await revoke.isDisabled()&&await rotation.isDisabled())
   await revoke.dispatchEvent('click');await rotation.dispatchEvent('click')
   assert.equal(await page.locator('.el-message-box:visible').count(),0)
   const registration=page.waitForResponse(r=>new URL(r.url()).pathname===agentPath+'/registration'&&r.request().method()==='GET')
   await page.getByRole('button',{name:'核对注册记录',exact:true}).click()
   const checked=(await (await registration).json()).data
   assert.equal(checked.generation,fresh.body.data.generation+1)
   assert.equal(checked.state,'not_issued')
   await page.waitForFunction(()=>[...document.querySelectorAll('.tunnel-page button')].some(b=>b.textContent.trim()==='撤销凭据'&&!b.disabled))
   assert.deepEqual(credentialPosts,[agentPath+'/revoke'])
   this.steps.push({step:'lost revocation response requires explicit registration check and never repeats the write',passed:true})
  }finally{page.off('request',observeCredential);await revokeCDP.send('Fetch.disable');await revokeCDP.detach()}
  await this.checkpoint('before actual local read grant failure')
  await appCard.getByRole('button',{name:'编辑应用',exact:true}).click();const heldDraft=page.getByRole('textbox',{name:'应用名称',exact:true});await heldDraft.fill(app.title+' 读取失败草稿')
  const ownPG=this.d.tunnel.containers.find(ref=>ref.key==='pg-control'),localWrites=[],observeLocal=request=>{if(['POST','PATCH','DELETE'].includes(request.method())&&new URL(request.url()).pathname.startsWith('/api/starter/tenants/alpha/tunnel/'))localWrites.push('mutation')};page.on('request',observeLocal)
  try{
   await this.resources.exec(ownPG,['psql','-X','-U','operator','-d','business','-v','ON_ERROR_STOP=1'],{input:'REVOKE SELECT ON starter_tunnel_agents FROM app;'})
   const failed=page.waitForResponse(r=>new URL(r.url()).pathname.endsWith('/sites/'+site.site.id+'/agents'));await page.getByRole('button',{name:'刷新详情',exact:true}).click();assert.equal((await failed).status(),503)
   await page.waitForFunction(()=>document.querySelector('.tunnel-editor')?.closest('[inert]'))
   const save=page.locator('.tunnel-editor').getByRole('button',{name:'保存应用',exact:true});assert.equal(await save.isDisabled(),true);await page.keyboard.press('Enter');await page.locator('.tunnel-editor').dispatchEvent('submit');assert.deepEqual(localWrites,[])
   assert.equal(await page.getByRole('button',{name:/^(生成注册码|轮换注册)$/}).count(),0)
   this.steps.push({step:'actual fixture SELECT failure503 retains global unavailable lock and no stale credential action',passed:true})
  }finally{await this.resources.exec(ownPG,['psql','-X','-U','operator','-d','business','-v','ON_ERROR_STOP=1'],{input:'GRANT SELECT ON starter_tunnel_agents TO app;'});page.off('request',observeLocal)}
  await page.getByRole('button',{name:'刷新权限',exact:true}).click();await page.waitForFunction(()=>[...document.querySelectorAll('.tunnel-editor button')].some(b=>b.textContent.trim()==='保存应用'&&!b.disabled));await page.locator('.tunnel-editor').getByRole('button',{name:'取消',exact:true}).click()
  await this.checkpoint('before real frontend502 with healthy context')
  await appCard.getByRole('button',{name:'编辑应用',exact:true}).click();await page.getByRole('textbox',{name:'应用名称',exact:true}).fill(app.title+' 本地快照失败草稿')
  const fingerprint=await page.evaluate(async()=>{const r=await fetch('/api/starter/capabilities',{headers:{'x-token':localStorage.getItem('token')||''}});return (await r.json()).data.fingerprint})
  const controller=this.d.tunnel.containers.find(ref=>ref.key==='starter-control'),readCDP=await this.context.newCDPSession(page),paused=[],attempted=[],recordAttempt=request=>{if(['POST','PATCH','DELETE'].includes(request.method())&&new URL(request.url()).pathname.startsWith('/api/starter/tenants/alpha/tunnel/'))attempted.push('write')}
  let bothPaused,stopAttempted=false,continuedReads=false;const readsHeld=new Promise(resolve=>{bothPaused=resolve})
  readCDP.on('Fetch.requestPaused',event=>{paused.push(event.requestId);if(paused.length===2)bothPaused()});page.on('request',recordAttempt)
  await readCDP.send('Fetch.enable',{patterns:['agents','applications'].map(kind=>({urlPattern:base+'/api/starter/tenants/alpha/tunnel/sites/'+site.site.id+'/'+kind+'*',requestStage:'Request'}))})
  let stopProof
  try{
   await page.getByRole('button',{name:'刷新详情',exact:true}).click();await bounded(readsHeld,'owned child requests after site snapshot')
   const before=await this.resources.inspectContainer(controller);assert.equal(before.State.Running,true);stopAttempted=true
   await run('docker',['stop','--time','10',controller.id]);const stopped=await this.resources.inspectContainer(controller);assert.equal(stopped.State.Running,false);assert.equal(stopped.State.ExitCode,0)
   stopProof={containerId:controller.id,beforeStartedAt:before.State.StartedAt,stoppedAt:stopped.State.FinishedAt,pid1Exit:stopped.State.ExitCode,oom:stopped.State.OOMKilled}
   await run('docker',['start',controller.id]);await this.resources.inspectContainer(controller);await this.resources.endpoints(controller)
   await this.resources.exec(controller,['test','!','-e','/tmp/start-app']) // Actual original gate is closed; own NIC is live, no listener.
   const responses=['agents','applications'].map(kind=>page.waitForResponse(r=>new URL(r.url()).pathname.endsWith('/sites/'+site.site.id+'/'+kind)))
   continuedReads=true;for(const requestId of paused)await readCDP.send('Fetch.continueRequest',{requestId})
   assert.deepEqual(await Promise.all(responses.map(async p=>(await p).status())),[502,502])
  }finally{
   if(stopAttempted){const current=await this.resources.inspectContainer(controller);if(!current.State.Running)await run('docker',['start',controller.id]);await this.resources.exec(controller,['touch','/tmp/start-app'])}
   if(!continuedReads)for(const requestId of paused)await readCDP.send('Fetch.continueRequest',{requestId})
   await readCDP.send('Fetch.disable');await readCDP.detach()
  }
  try{
   const readyDeadline=Date.now()+10000
   await bounded((async()=>{while(Date.now()<readyDeadline){const ready=await page.evaluate(async remaining=>{try{return (await fetch('/readyz',{cache:'no-store',signal:AbortSignal.timeout(remaining)})).status===200}catch{return false}},Math.max(1,readyDeadline-Date.now()));if(ready)return;await page.waitForTimeout(Math.min(250,Math.max(1,readyDeadline-Date.now())))}throw new Error('restarted controller did not become ready')})(),'actual restarted controller readiness')
   const healthy=await page.evaluate(async()=>{const [me,caps]=await Promise.all(['/api/starter/me','/api/starter/capabilities'].map(async path=>{const r=await fetch(path,{headers:{'x-token':localStorage.getItem('token')||''}});return {status:r.status,body:r.headers.get('content-type')?.includes('application/json')?await r.json():null}}));return {me,caps}})
   assert.equal(healthy.me.status,200);assert.equal('gva:'+healthy.me.body.data.account.id,this.c.subjects.control.alice);assert.equal(healthy.caps.status,200);assert.equal(healthy.caps.body.data.fingerprint,fingerprint)
   assert.equal(await page.getByRole('button',{name:'刷新详情',exact:true}).isDisabled(),false);assert.equal(await page.locator('.tunnel-editor').evaluate(el=>!!el.closest('[inert]')),false)
   const save=page.locator('.tunnel-editor').getByRole('button',{name:'保存应用',exact:true});assert.equal(await save.isDisabled(),true);const box=await save.boundingBox();assert.ok(box);await page.mouse.click(box.x+box.width/2,box.y+box.height/2);await page.getByRole('textbox',{name:'应用名称',exact:true}).press('Enter');await page.locator('.tunnel-editor').dispatchEvent('submit');assert.deepEqual(attempted,[])
   this.steps.push({step:'real front502 child reads leave local snapshot locked after own controller restarts with healthy me/caps unchanged',passed:true,stopProof})
  }finally{page.off('request',recordAttempt)}
  await page.getByRole('button',{name:'刷新详情',exact:true}).click();await page.waitForFunction(()=>[...document.querySelectorAll('.tunnel-editor button')].some(b=>b.textContent.trim()==='保存应用'&&!b.disabled));await page.locator('.tunnel-editor').getByRole('button',{name:'取消',exact:true}).click()
  await this.checkpoint('before confirmed tenant transition')
  await appCard.getByRole('button',{name:'编辑应用',exact:true}).click();await page.getByRole('textbox',{name:'应用名称',exact:true}).fill(app.title+' 未保存租户草稿')
  const tenantSelect=page.getByRole('combobox',{name:'当前空间',exact:true});await tenantSelect.focus()
  if(await tenantSelect.evaluate(element=>element.tagName==='SELECT'))await tenantSelect.selectOption('beta')
  else{await tenantSelect.press('ArrowDown');await page.getByRole('option',{name:'beta',exact:true}).click()}
  await page.getByRole('dialog',{name:'离开页面',exact:true}).getByRole('button',{name:'离开',exact:true}).click()
  await page.waitForURL(u=>new URLSearchParams(u.hash.split('?')[1]).get('tenant')==='beta');assert.equal(await page.locator('.tunnel-editor').count(),0)
  this.steps.push({step:'confirmed tenant change unmounts the old unsaved tunnel editor',passed:true})
  await page.goto(base+'/#/starter/tunnel/sites/'+site.site.id+'?tenant=alpha');await appCard.getByRole('button',{name:'编辑应用',exact:true}).click();await page.getByRole('textbox',{name:'应用名称',exact:true}).fill(app.title+' 未保存授权草稿')
  const administrative=await this.browser.newContext({locale:'zh-CN'})
  try{
   await configureTunnelPresentation(administrative,this.c.origins)
   const admin=Object.assign(new TunnelBrowser(),this,{context:administrative,page:await administrative.newPage(),owned:[]})
   administrative.setDefaultTimeout(10000);await this.checkpoint('before audited role fingerprint transition')
   await admin.login('governor')
   const changeRole=remove=>changeTunnelRole(admin,'tunnel.applications.update',remove)
   assert.deepEqual(await changeRole(true),{stage:'apply',status:200})
   const refreshed=page.waitForResponse(r=>new URL(r.url()).pathname==='/api/starter/capabilities');await page.evaluate(()=>window.dispatchEvent(new Event('focus')));await refreshed
   await page.locator('.tunnel-editor').waitFor({state:'detached'});assert.equal(await page.getByRole('button',{name:'编辑应用',exact:true}).count(),0)
   const denied=await page.evaluate(async({id,version,app})=>{const r=await fetch('/api/starter/tenants/alpha/tunnel/applications/'+id,{method:'PATCH',headers:{'Content-Type':'application/json','x-token':localStorage.getItem('token')||''},body:JSON.stringify({version,title:'must be denied',enabled:true,publicHost:app.publicHost,targetURL:app.targetURL})});return r.status},{id:app.id,version:app.version,app})
   assert.equal(denied,403)
   assert.deepEqual(await changeRole(false),{stage:'apply',status:200});const restored=page.waitForResponse(r=>new URL(r.url()).pathname==='/api/starter/capabilities');await page.getByRole('button',{name:'刷新权限',exact:true}).click();await restored
   await appCard.getByRole('button',{name:'编辑应用',exact:true}).waitFor();assert.equal(await page.locator('.tunnel-editor').count(),0)
   this.steps.push({step:'real audited role change confirms new fingerprint, removes draft and denies original write; restore does not revive draft',passed:true})
  }finally{await administrative.close()}
  await this.checkpoint('before real session expiry')
  await appCard.getByRole('button',{name:'编辑应用',exact:true}).click();await page.getByRole('textbox',{name:'应用名称',exact:true}).fill(app.title+' 过期会话草稿')
  const uuid=this.c.subjects.control.alice.slice(4);assert.match(uuid,/^[a-f0-9-]{36}$/)
  const local=this.c.authentication==='local'
  const token=local?await page.evaluate(()=>localStorage.getItem('token')):(await this.context.cookies(base)).find(cookie=>cookie.name==='__Host-starter_oidc')?.value
  assert.match(token,/^[A-Za-z0-9_-]{43}$/)
  const sessionHash=createHash('sha256').update(token).digest('hex'),kind=local?'local':'oidc'
  const pg=this.d.tunnel.containers.find(ref=>ref.key==='pg-control'),expired=Number((await this.resources.exec(pg,['psql','-X','-U','operator','-d','business','-At','-v','ON_ERROR_STOP=1'],{input:`WITH changed AS (UPDATE starter_sessions SET absolute_expires_at=statement_timestamp()-interval '1 second', expires_at=statement_timestamp()-interval '1 second' WHERE account_id='${uuid}' AND token_hash='${sessionHash}' AND kind='${kind}'${local?'':" AND auth_profile='control'"} RETURNING 1) SELECT count(*) FROM changed;`})).toString().trim())
  assert.equal(expired,1);await page.evaluate(()=>window.dispatchEvent(new Event('focus')));await page.waitForURL(u=>u.hash.startsWith('#/login'));assert.equal(await page.locator('.tunnel-editor').count(),0)
  assert.equal(await page.evaluate(async()=>{const r=await fetch('/api/starter/tenants/alpha/tunnel/sites',{headers:{'x-token':localStorage.getItem('token')||''}});return r.status}),401)
  this.steps.push({step:'fault-injected live DB session expiry preserves global identity lock and removes editor; no fallback',passed:true,expiredSessions:expired})
 }
 async isolation(){
  const ref=key=>this.d.tunnel.containers.find(v=>v.key===key),ips={},inventory={networks:[],components:[],checks:[],runtimeIdentity:{processes:this.d.tunnel.processIdentityProofs,preStart:this.d.tunnel.preflights.map(p=>({component:p.component,containerId:p.containerId,...p.runtimeIdentity,files:p.files.map(({name,uid,gid,mode})=>({name,uid,gid,mode}))}))}}
  for(const n of this.d.tunnel.networks){const actual=await this.resources.inspectNetwork(n);inventory.networks.push({id:n.id,key:n.key,internal:actual.Internal,ipv6:actual.EnableIPv6,driver:actual.Driver})}
  for(const component of this.d.tunnel.containers){const actual=await this.resources.inspectContainer(component),endpoints=await this.resources.endpoints(component);ips[component.key]=endpoints.map(e=>e.ipv4);inventory.components.push({key:component.key,id:component.id,endpoints,published:Object.entries(actual.NetworkSettings.Ports||{}).filter(([,v])=>v!==null).map(([port,bindings])=>({port,bindings}))})}
  const targets=[];for(const key of ['a','b'])for(const [role,port]of [['starter-',8080],['edge-tls-',8444],['echo-',8081],['pg-',5432]])for(const ip of ips[role+key])targets.push(ip+':'+port)
  const probe=async(component,targets,expect)=>{const p=JSON.parse(await this.resources.exec(ref(component),['/release/tunnel-fixture','-probe-stdin'],{input:JSON.stringify({mode:'probe',targets})}));inventory.checks.push({component,expect,...p});assert.ok(p.probes.every(v=>v.connected===expect))}
  await probe('browser',targets,false);await probe('starter-control',targets,false)
  for(const key of ['a','b']){const edge=this.d.tunnel.networks.find(n=>n.key==='edge-'+key),egress=this.d.tunnel.networks.find(n=>n.key==='egress-'+key),other=key==='a'?'b':'a';await probe('agent-'+key,[this.resources.ip(edge,9)+':8444',this.resources.ip(edge,6)+':8081',this.resources.ip(egress,2)+':8443',...(this.c.authentication==='local'?[]:[this.resources.ip(egress,7)+':8443'])],true);await probe('agent-'+key,[...ips['edge-tls-'+other].map(ip=>ip+':8444'),...ips.browser.map(ip=>ip+':9223')],false);await probe('starter-'+key,[this.resources.ip(egress,3)+':8080'],false)}
  await write(join(this.evidence,'tunnel-interface-proof.json'),inventory);this.steps.push({step:'all actual edge NIC/ports isolated; only own target/control/IdP positive',passed:true})
 }
}
