import {strict as assert} from 'node:assert'
import {finiteBrowserError} from '../../../scripts/runtime-env/tunnel-attribution.mjs'
import {deploySharedSite} from './shared-sites.mjs'
import {humanRequest} from '../../../scripts/runtime-env/tunnel-local.mjs'
import {submitFixtureOTP,realmOperator} from '../../../scripts/runtime-env/tunnel-keycloak-actions.mjs'

import {observeSharedNative} from '../../../scripts/runtime-env/tunnel-shared-native-observer.mjs'

async function seedSharedNativeSites(h){
 const pg=h.d.tunnel.containers.find(ref=>ref.key==='pg-control')
 const result=JSON.parse(await h.resources.exec(pg,['/release/tunnel-fixture','-identity-stdin'],{environment:{STARTER_DATABASE_DSN:h.c.databases.control.ownerDSN},input:JSON.stringify({mode:'identity',identity:{action:'shared-native-sites',component:'control',entryId:h.c.sharedEntry.id,issuer:h.c.issuer,externalSubject:h.c.people.alice.sub}})}))
 assert.ok(result.postJIT===true&&result.owner===h.c.subjects.control.alice,'owned sites require real post-JIT subject')
 for(const route of h.c.sharedEntry.shared.routes)assert.ok(result.sites[route.tenant]===route.siteId,'reserved site differs from approved entry')
 h.steps.push({step:'real control JIT then explicit owned site seed for fixed offline-approved IDs',passed:true})
}

async function prepare(h){
 await h.login()
 await seedSharedNativeSites(h)
 const deployed=[]
 for(const [i,key]of ['a','b'].entries()){
  const d=await deploySharedSite(h,key,h.c.sharedEntry.shared.routes[i])
  await h.page.getByRole('combobox',{name:'当前空间',exact:true}).selectOption(d.tenant)
  const verified=await humanRequest(h.page,'/api/starter/tenants/'+d.tenant+'/tunnel/agents/'+d.agent+'/verify','POST',{agentVersion:d.version,approvalVersion:0})
  assert.equal(verified.status,200)
  assert.equal(verified.body.data.state,'admitted')
  deployed.push(d)
 }
 return deployed
}

async function open(h,d,key){
 await h.page.getByRole('combobox',{name:'当前空间',exact:true}).selectOption(d.tenant)
 await h.page.goto(h.c.origins.control+'/#/starter/tunnel/sites/'+d.site+'?tenant='+d.tenant)
 const card=h.page.locator('.tunnel-card').filter({has:h.page.getByRole('heading',{name:h.c.issues[key].caption,exact:true})})
 const pending=h.context.waitForEvent('page').then(value=>({value}),()=>({failed:true}))
 const clicked=await card.getByRole('button',{name:'打开应用',exact:true}).click().then(()=>true,()=>false)
 const opened=await pending
 assert.ok(clicked&&!opened.failed,'shared native application launch failed')
 const page=opened.value;h.owned.push(page)
 await page.getByRole('button',{name:'使用组织账号登录',exact:true}).waitFor()
 assert.equal(await page.getByLabel('演示口令').count(),0)
 assert.ok(new URL(page.url()).origin===h.c.origins.shared,'shared entry origin changed')
 return page
}

async function organizationLogin(page){
 await page.getByRole('button',{name:'使用组织账号登录',exact:true}).click()
 await page.getByRole('button',{name:'退出应用',exact:true}).waitFor()
}

async function permissions(a,b){
 await a.getByRole('textbox',{name:'事项名称',exact:true}).fill('共享原生认证验收')
 await a.getByRole('button',{name:'新增事项',exact:true}).click()
 await a.getByText('共享原生认证验收',{exact:true}).waitFor()
 await b.getByText('只读访问',{exact:true}).waitFor()
 assert.equal(await b.getByRole('button',{name:'新增事项',exact:true}).count(),0)
 const denied=await b.evaluate(async()=>{
  const csrf=document.querySelector('input[name="csrf"]')?.value
  const r=await fetch('/issues'+location.search,{method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:new URLSearchParams({csrf,title:'must be rejected'}),redirect:'manual'})
  return r.status
 })
 assert.equal(denied,403)
 for(const [page,count]of [[a,2],[b,1]]){
  const caption=await page.locator('[data-check]').getAttribute('data-check')
  await page.getByRole('button',{name:'检查实时连接',exact:true}).click()
  await page.locator('#connection').getByText(caption+'连接正常，共 '+count+' 项。',{exact:true}).waitFor()
 }
}

// Test-only callback barriers exercise ordering without changing any RP/IdP
// policy or production deadline. The ordinary SSO case never installs routes.
async function callbackBarrier(h){
 const held=new Set(),waiters=new Map(),pattern=h.c.origins.shared+'/_starter/oidc/callback/**'
 const handler=route=>{
  const request=route.request(),site=new URL(request.url()).pathname.split('/').at(-1),waiter=waiters.get(site)
  if(request.isNavigationRequest()&&waiter){waiters.delete(site);clearTimeout(waiter.timer);held.add(route);waiter.resolve(route);return}
  return route.continue()
 }
 await h.context.route(pattern,handler)
 return {
  next(site){
   const promise=new Promise((resolve,reject)=>{
    assert.ok(!waiters.has(site),'duplicate callback barrier')
    const timer=setTimeout(()=>{waiters.delete(site);reject(Error('native callback barrier not reached'))},10000)
    waiters.set(site,{resolve,reject,timer})
   })
   promise.catch(()=>{}) // Preserve rejection for the awaited caller during cleanup.
   return promise
  },
  async release(route){held.delete(route);await route.continue()},
  async abort(route){held.delete(route);await route.abort('aborted')},
  async close(){
   for(const waiter of waiters.values()){clearTimeout(waiter.timer);waiter.reject(Error('native callback barrier closed'))}
   for(const route of held)await route.abort('aborted').catch(()=>{})
   await h.context.unroute(pattern,handler)
  }
 }
}
async function interleaved(h,deployments,a,b){
 const barrier=await callbackBarrier(h)
 const start=page=>page.getByRole('button',{name:'使用组织账号登录',exact:true}).click().then(()=>true,()=>false)
 const rejected=async(page,url)=>page.evaluate(async target=>(await fetch(target,{redirect:'manual'})).status,url)
 try{
  const first=barrier.next(deployments[0].site),aClick=start(a),aRoute=await first
  const second=barrier.next(deployments[1].site),bClick=start(b),bRoute=await second
  // B completes first while A's distinct real code remains held.
  await barrier.release(bRoute);assert.ok(await bClick)
  await b.getByRole('button',{name:'退出应用',exact:true}).waitFor()
  const aURL=aRoute.request().url(),cross=new URL(aURL)
  cross.pathname='/_starter/oidc/callback/'+deployments[1].site
  assert.equal(await rejected(b,cross.href),401)
  await barrier.release(aRoute);assert.ok(await aClick)
  await a.getByRole('button',{name:'退出应用',exact:true}).waitFor()
  assert.equal(await rejected(b,aURL),401)
  await permissions(a,b)
  // A third real flow is cancelled before its held callback can be forwarded.
  const cancelled=await open(h,deployments[0],'a')
  const late=barrier.next(deployments[0].site),cancelClick=start(cancelled),lateRoute=await late
  const lateURL=lateRoute.request().url()
  await cancelled.getByRole('button',{name:'取消登录',exact:true}).click()
  await cancelled.getByRole('heading',{name:'已取消登录',exact:true}).waitFor()
  await barrier.abort(lateRoute);await cancelClick
  assert.equal(await rejected(b,lateURL),401)
  await b.reload();await b.getByRole('button',{name:'退出应用',exact:true}).waitFor()
 }finally{await barrier.close()}
}

async function beginRequired(page,person){
 await page.getByRole('button',{name:'使用组织账号登录',exact:true}).click()
 await page.locator('#username').fill(person.username);await page.locator('#password').fill(person.password);await page.locator('#kc-login').click()
 await page.locator('#kc-passwd-update-form, #kc-totp-settings-form').waitFor()
}
async function completeRequired(page,person){
 const actions=new Set(['kc-passwd-update-form','kc-totp-settings-form'])
 while(actions.size){
  const form=page.locator('#kc-passwd-update-form, #kc-totp-settings-form');await form.waitFor();const id=await form.getAttribute('id');assert.ok(actions.delete(id),'unexpected required action')
  if(id==='kc-passwd-update-form'){
   const password=person.password+'-changed'
   await page.locator('#password-new').fill(password);await page.locator('#password-confirm').fill(password);await page.locator('button[type="submit"], input[type="submit"]').click()
  }else{const secret=await page.locator('#totpSecret').inputValue();await submitFixtureOTP(page,secret)}
 }
 await page.getByRole('button',{name:'退出应用',exact:true}).waitFor()
}

async function expectedNativeSubjects(h,expected,requiredActions=false){
 // Read only this new owned Realm. The result is projected to finite booleans;
 // no token, subject, response body or new production observer is published.
 const request=await realmOperator(h),checks={}
 for(const key of ['a','b']){
  const response=await request('/clients/'+h.c.sharedOIDC.clients[key].id+'/user-sessions?first=0&max=4')
  checks[key+'SubjectExpected']=response.status===200&&Array.isArray(response.body)&&response.body.length===1&&response.body.every(session=>session.userId===expected)
 }
 if(requiredActions){
  const person=await request('/users/'+expected),credentials=await request('/users/'+expected+'/credentials')
  checks.accountActionsComplete=person.status===200&&Array.isArray(person.body.requiredActions)&&person.body.requiredActions.length===0
  checks.oneOTPCredential=credentials.status===200&&Array.isArray(credentials.body)&&credentials.body.filter(credential=>credential.type==='otp').length===1
 }
 assert.ok(Object.values(checks).every(Boolean),'accepted native client subject/actions do not match the owned persona')
 return checks
}

export async function sharedNativeJourney(h,mode){
 const observer=observeSharedNative(h.context,h.c)
 let phase='control-and-sites'
 try{
  const deployments=await prepare(h)
  phase='shared-native-pages'
  const a=await open(h,deployments[0],'a'),b=await open(h,deployments[1],'b')
  if(mode==='standard'){
   phase='a-native-sso';await organizationLogin(a)
   phase='b-native-sso';await organizationLogin(b)
   phase='local-permissions';await permissions(a,b)
   const subjects=await expectedNativeSubjects(h,h.c.people.alice.sub)
   const cookies=await h.context.cookies(h.c.origins.shared)
   assert.ok(cookies.filter(c=>c.name.startsWith('__Host-starter_page_')).length===2&&cookies.every(c=>!c.name.startsWith('issues_')),'RP jar leaked into browser')
   phase='a-local-logout';await a.getByRole('button',{name:'退出应用',exact:true}).click()
   await b.reload();await b.getByRole('button',{name:'退出应用',exact:true}).waitFor()
   const fresh=await open(h,deployments[0],'a');await organizationLogin(fresh)
   const cancel=await open(h,deployments[0],'a');await cancel.getByRole('button',{name:'取消登录',exact:true}).click()
   await cancel.getByRole('heading',{name:'已取消登录',exact:true}).waitFor()
   const result=observer.summary();assert.ok(result.passwordSubmits===1&&result.otpSubmits===0&&result.flows.length===4&&result.flows.every(f=>f.valid&&f.callbackObserved),'normal native SSO did not preserve independent code flows/one password')
   h.steps.push({step:'control native login once; shared A/B independent code flows, A-write/B-deny, local logout and explicit page cancellation',passed:true,...subjects,...result})
  }else if(mode==='interleaved'){
   phase='interleaved-native-callbacks';await interleaved(h,deployments,a,b)
   const subjects=await expectedNativeSubjects(h,h.c.people.alice.sub)
   const result=observer.summary();assert.ok(result.passwordSubmits===1&&result.otpSubmits===0&&result.flows.length===4&&result.flows.every(f=>f.valid&&f.callbackObserved),'interleaved native flow boundaries were not observed')
   h.steps.push({step:'real A/B callbacks complete in reverse order; cross-client/replay/late-cancel rejected; B remains usable',passed:true,...subjects,...result})
  }else if(mode==='required-actions'){
   phase='private-synthetic-required-actions'
   await h.context.clearCookies({domain:new URL(h.c.origins.idp).hostname})
   // One browser owns one Realm SSO identity. Required actions are account-
   // scoped: B completes them once, and native Keycloak may automatically
   // finish A. Hold only A's business callback to prove reverse RP completion.
   const barrier=await callbackBarrier(h)
   try{
    await beginRequired(a,h.c.people.unbound)
    await beginRequired(b,h.c.people.unbound)
    const pendingA=barrier.next(deployments[0].site)
    h.steps.push({step:'A/B native required actions overlap before B completion',passed:true})
    phase='required-actions-b-before-a';await completeRequired(b,h.c.people.unbound)
    const aRoute=await pendingA
    assert.equal(await a.getByRole('button',{name:'退出应用',exact:true}).count(),0)
    phase='required-actions-a-native-completion';await barrier.release(aRoute)
    await a.getByRole('button',{name:'退出应用',exact:true}).waitFor()
   }finally{await barrier.close()}
   const subjects=await expectedNativeSubjects(h,h.c.people.unbound.sub,true)
   const freshB=await open(h,deployments[1],'b');await organizationLogin(freshB)
   await freshB.getByText('只读访问',{exact:true}).waitFor()
   await permissions(a,b)
   const result=observer.summary();assert.ok(result.passwordSubmits===3&&result.otpSubmits===1&&result.flows.length===4&&result.flows.every(f=>f.valid&&f.callbackObserved),'native required-action binding/SSO was not observed')
   h.steps.push({step:'overlapping native required actions; B completes account MFA once, A finishes by native SSO; reverse independent RP completion and expected subjects; fresh B reuses Realm SSO with local readonly role',passed:true,simulatedOTP:true,...subjects,...result})
  }else{throw Error('unknown shared native journey')}
 }catch(error){
  h.attribution.push({case:'shared-native-'+mode,phase,status:'failed',error:finiteBrowserError(error),...observer.summary()})
  throw Error('shared native OIDC journey failed at '+phase)
 }finally{observer.close()}
}
