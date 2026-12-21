// One browser context, three public HTTPS origins. Keep protocol values out of reports.
import {clientOutage,nativeCallbackCompatibility} from './tunnel-keycloak-actions.mjs'
import assert from 'node:assert/strict'
import {acceptJITPersona} from './tunnel-personas.mjs'
import {waitForTunnelControlCallback} from './tunnel-login.mjs'
import {humanRequest} from './tunnel-local.mjs'

const projects='/api/starter/tenants/alpha/projects'

function observe(context,{issuer,clients}){
 const flows=[],seen=new Set()
 let passwords=0,otp=0
 function request(r){
  const url=new URL(r.url()),q=url.searchParams
  if(url.href.startsWith(issuer+'/login-actions/')&&r.method()==='POST'){
   const form=new URLSearchParams(r.postData())
   if(form.has('password'))passwords++
   if(form.has('otp'))otp++
  }
  if(!r.isNavigationRequest())return
  if(url.origin+url.pathname===issuer+'/protocol/openid-connect/auth'){
   const client=Object.values(clients).find(c=>c.clientId===q.get('client_id'))
   const fresh=['state','nonce','code_challenge'].every(k=>{
    const v=q.get(k)
    if(!v||seen.has(v))return false
    seen.add(v)
    return true
   })
   const callback=client?.origin+'/api/starter/auth/oidc/'+client?.providerId+'/callback'
   const valid=!!client&&fresh&&q.get('redirect_uri')===callback&&q.get('response_type')==='code'&&
    q.get('scope')==='openid profile email'&&q.get('code_challenge_method')==='S256'&&!q.has('prompt')
   flows.push({client,callback,valid,state:q.get('state'),completed:false})
  }else if(url.pathname.endsWith('/callback')){
   const flow=flows.find(f=>f.state===q.get('state'))
   if(!flow||flow.completed||url.origin+url.pathname!==flow.callback||!q.get('code'))flows.push({valid:false})
   else flow.completed=true
  }
 }
 context.on('request',request)
 return {
  check(keys){
   assert.equal(passwords,1)
   assert.equal(otp,0)
   assert.equal(flows.length,keys.length)
   for(const [i,key] of keys.entries()){
    const flow=flows[i]
    assert.ok(flow.valid&&flow.completed&&flow.client===clients[key],'independent code flow required for '+key)
   }
   return {passwords,otp,clients:keys.map(key=>clients[key].clientId)}
  },
  close(){context.off('request',request)}
 }
}

export async function signIn(h,key,page){
 await page.getByRole('button',{name:'使用 本任务 Keycloak 登录',exact:true}).click()
 await waitForTunnelControlCallback(page,h.c.origins[key])
 page.markAuthenticated()
 return acceptJITPersona(h,key,'alice',page,{readOnly:key==='b'})
}

export async function standardOIDC(h){
 const log=observe(h.context,h.c),pages={}
 try{
  await h.login()
  await h.seedEdges()
  for(const key of ['a','b']){
   await h.checkpoint('standard-login-'+key)
   const page=pages[key]=await h.launch(key,false)
   await signIn(h,key,page)
   assert.equal((await humanRequest(page,projects)).status,200)
   const result=await humanRequest(page,projects,'POST',{title:'Independent '+key})
   assert.equal(result.status,key==='a'?200:403)
   if(key==='a')assert.equal(result.body.data.ownerId,h.c.subjects.a.alice)
  }
  assert.equal(new Set(Object.values(h.c.subjects).map(s=>s.alice)).size,3)
  h.steps.push({step:'A read/write, B read only',passed:true,...log.check(['control','a','b'])})
  await h.checkpoint('standard-local-logout')
  assert.equal((await humanRequest(pages.a,'/api/starter/auth/logout','POST')).status,200)
  assert.equal((await humanRequest(pages.a,projects)).status,401)
  for(const page of [pages.b,h.page])assert.equal((await humanRequest(page,'/api/starter/me')).status,200)
  await pages.a.goto(h.c.origins.a+'/')
  await signIn(h,'a',pages.a)
  assert.equal((await humanRequest(pages.a,projects)).status,200)
  h.steps.push({step:'A local logout and explicit SSO return',passed:true,...log.check(['control','a','b','a'])})
 }finally{log.close()}
 await clientOutage(h,pages.a,pages.b)
 await signIn(h,'a',pages.a)
 assert.equal((await humanRequest(pages.a,projects)).status,200)
 await nativeCallbackCompatibility(h)
}
