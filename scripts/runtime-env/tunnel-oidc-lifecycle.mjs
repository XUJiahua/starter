// Only the current disposable Realm, its three registered clients and a synthetic user.
import assert from 'node:assert/strict'
import {randomUUID} from 'node:crypto'
import {readFile} from 'node:fs/promises'
import {join} from 'node:path'
import {observedResult} from './tunnel-attribution.mjs'
import {realmOperator} from './tunnel-keycloak-actions.mjs'
import {humanRequest} from './tunnel-local.mjs'
import {acceptJITPersona} from './tunnel-personas.mjs'
import {signIn} from './tunnel-standard-oidc.mjs'

const me='/api/starter/me',logout='/api/starter/auth/logout',projects='/api/starter/tenants/alpha/projects'
const edges=['a','b']

async function expectStatus(page,expected){
 const status=await page.evaluate(async path=>(await fetch(path,{redirect:'error'})).status,me)
 assert.equal(status,expected)
}

async function permissions(h,pages){
 for(const key of edges){
  assert.equal((await humanRequest(pages[key],projects)).status,200)
  const write=await humanRequest(pages[key],projects,'POST',{title:'Lifecycle '+key})
  assert.equal(write.status,key==='a'?200:403)
  if(key==='a')assert.equal(write.body.data.ownerId,h.c.subjects.a.alice)
 }
}

async function rotateSecret(h,pages,key){
 await h.checkpoint('secret-mismatch-'+key)
 const request=await realmOperator(h),client=h.c.clients[key],path='/clients/'+client.id
 const current=await request(path)
 assert.ok(current.status===200&&current.body.id===client.id&&current.body.enabled&&current.body.clientId===client.clientId)
 const rotated=await request(path+'/client-secret',{method:'POST'})
 assert.ok(rotated.status===200&&rotated.body.value&&rotated.body.value!==client.secret)
 await expectStatus(pages[key],503)
 if(key!=='control'){
  await expectStatus(pages.control,200)
  await expectStatus(pages[key==='a'?'b':'a'],200)
 }
 await h.checkpoint('secret-repair-'+key)
 const component='starter-'+key,ref=h.d.tunnel.containers.find(r=>r.key===component)
 const {ssrf}=JSON.parse(await readFile(join(h.d.root,'private/tunnel-components',component,'oidc.json'),'utf8'))
 const saved=JSON.parse(await h.resources.exec(ref,['/release/tunnel-fixture','-identity-stdin'],{
  environment:{FIXTURE_OPERATOR_PASSWORD:h.c.fixtureOperators[key].password,FIXTURE_CLIENT_SECRET:rotated.body.value},
  input:JSON.stringify({mode:'identity',identity:{action:'rotate-provider',component:key,issuer:h.c.issuer,clientId:client.clientId,providerId:client.providerId,policy:ssrf}})
 }))
 assert.ok(saved.providerId===client.providerId&&saved.checkMode==='introspection')
 await expectStatus(pages[key],401)
 if(key==='control')await returnToControl(h,pages,false)
 else{
  await pages[key].goto(client.origin+'/')
  await signIn(h,key,pages[key])
 }
 await permissions(h,pages)
 h.steps.push({step:key+' stale secret denied, provider replaced in place, fresh sign-in and original grants',passed:true})
}

// Keep browser cookies. A new control session must obtain new gateway entries.
// Only after re-entry can we distinguish edge RP denials from gateway denials.
async function returnToControl(h,pages,remoteLogout){
 for(const key of edges)await expectStatus(pages[key],401)
 await h.page.goto('about:blank')
 await h.page.goto(h.c.origins.control+'/#/login')
 await h.page.getByRole('button',{name:'使用 本任务 Keycloak 登录',exact:true}).click()
 if(remoteLogout){
  await h.page.locator('#username').waitFor()
  assert.equal(new URL(h.page.url()).origin,h.c.origins.idp)
  await h.page.locator('#username').fill(h.c.people.alice.username)
  await h.page.locator('#password').fill(h.c.people.alice.password)
  await h.page.locator('#kc-login').click()
 }
 await h.controlCallback()
 await acceptJITPersona(h,'control','alice',h.page)
 for(const key of edges){
  const page=pages[key]=await h.launch(key,false,{probe:false})
  if(remoteLogout){
   await expectStatus(page,401)
   await signIn(h,key,page)
  }else{
   await acceptJITPersona(h,key,'alice',page)
  }
 }
}

// Only the bounded observations enter the public report. Keep the original
// execution rejection even if retiring the temporary resource also fails.
export async function withLifecycleCleanup(h,phase,execute,restore){
 assert.ok(['signing-key-retirement','remote-user-restore'].includes(phase))
 const row={phase}
 h.attribution.push(row)
 const execution=await observedResult(Promise.resolve().then(execute),row,'execution')
 const cleanup=await observedResult(Promise.resolve().then(restore),row,'cleanup')
 if(execution.status==='rejected')throw execution.error
 if(cleanup.status==='rejected')throw new Error(phase+' cleanup failed ('+row.cleanup.error.name+')')
}

async function signingKey(h,pages){
 await h.checkpoint('signing-rollover')
 const request=await realmOperator(h),name='acceptance-'+randomUUID()
 const type='org.keycloak.keys.KeyProvider'
 const keys=async()=>{
  const result=await request('/keys')
  assert.ok(result.status===200&&result.body.active.RS256)
  return result.body
 }
 const original=(await keys()).active.RS256
 async function ownedComponent(){
  const list=await request('/components?type='+type+'&name='+name)
  assert.equal(list.status,200)
  const matches=list.body.filter(c=>c.name===name)
  assert.ok(matches.length<=1)
  const c=matches[0]
  if(c)assert.ok(c.parentId===h.c.realmId&&c.providerId==='rsa-generated'&&c.providerType===type&&/^[a-f0-9-]{36}$/.test(c.id))
  return c
 }
 assert.ok(!await ownedComponent())
 let temporary
 await withLifecycleCleanup(h,'signing-key-retirement',async()=>{
  const body={name,parentId:h.c.realmId,providerType:type,providerId:'rsa-generated',
   config:{priority:['1000'],enabled:['true'],active:['true'],algorithm:['RS256'],keySize:['2048']}}
  assert.equal((await request('/components',{method:'POST',body:JSON.stringify(body)})).status,201)
  const created=await ownedComponent(),during=await keys()
  temporary=during.active.RS256
  assert.ok(temporary!==original&&during.keys.some(k=>k.providerId===created.id&&k.kid===temporary))
  assert.equal((await humanRequest(pages.a,logout,'POST')).status,200)
  await pages.a.goto(h.c.origins.a+'/')
  await signIn(h,'a',pages.a)
  await permissions(h,pages)
  await h.checkpoint('signing-retirement')
 },async()=>{
  const created=await ownedComponent()
  if(created)assert.equal((await request('/components/'+created.id,{method:'DELETE'})).status,204)
 })
 const restored=await keys()
 assert.ok(restored.active.RS256===original&&!restored.keys.some(k=>k.kid===temporary))
 await expectStatus(pages.a,401)
 await expectStatus(pages.b,200)
 await expectStatus(h.page,200)
 await h.checkpoint('signing-recovery')
 await pages.a.goto(h.c.origins.a+'/')
 await signIn(h,'a',pages.a)
 await permissions(h,pages)
 h.steps.push({step:'RS256 overlap, premature retirement denies A, original B and control live, A recovered',passed:true})
}

async function remoteRevocation(h,pages,mode){
 await h.checkpoint('remote-'+mode)
 const request=await realmOperator(h),person=h.c.people.alice,path='/users/'+person.sub
 const user=await request(path)
 assert.ok(user.status===200&&user.body.id===person.sub&&user.body.username===person.username&&user.body.enabled)
 async function sessions(){
  const result=await request(path+'/sessions')
  assert.equal(result.status,200)
  return result.body
 }
 const before=await sessions()
 assert.equal(before.length,1)
 async function setEnabled(enabled){
  assert.equal((await request(path,{method:'PUT',body:JSON.stringify({enabled})})).status,204)
  const updated=await request(path)
  assert.ok(updated.status===200&&updated.body.id===person.sub&&updated.body.enabled===enabled)
 }
 async function revoke(){
  const started=Date.now()
  if(mode==='disable')await setEnabled(false)
  else assert.equal((await request(path+'/logout',{method:'POST'})).status,204)
  await expectStatus(h.page,401)
  const observedMs=Date.now()-started
  for(const key of edges)await expectStatus(pages[key],401)
  const remaining=await sessions()
  h.steps.push({step:'Keycloak user '+mode+' denied control on next request',observedMs,remainingSessions:remaining.length,passed:true})
  if(mode==='disable'){
   // A disabled user can still have a listed SSO session on this patch.
   // Explicitly terminate it before re-enabling the account.
   assert.ok(remaining.length===1&&remaining[0].id===before[0].id)
   assert.equal((await request(path+'/logout',{method:'POST'})).status,204)
   assert.equal((await sessions()).length,0)
  }else assert.equal(remaining.length,0)
 }
 if(mode==='disable')await withLifecycleCleanup(h,'remote-user-restore',revoke,()=>setEnabled(true))
 else await revoke()
 await h.checkpoint('remote-return-'+mode)
 await expectStatus(h.page,401)
 await returnToControl(h,pages,true)
 await permissions(h,pages)
 h.steps.push({step:mode+' with explicit user logout, old application sessions denied after re-entry, fresh login and original grants',passed:true})
}

export async function oidcLifecycle(h){
 const pages={control:h.page}
 await h.login()
 await h.seedEdges()
 for(const key of edges){
  pages[key]=await h.launch(key,false)
  await signIn(h,key,pages[key])
 }
 await permissions(h,pages)
 for(const key of [...edges,'control'])await rotateSecret(h,pages,key)
 await h.checkpoint('control-local-logout')
 assert.equal((await humanRequest(h.page,logout,'POST')).status,200)
 await expectStatus(h.page,401)
 await returnToControl(h,pages,false)
 await permissions(h,pages)
 h.steps.push({step:'local control logout ends gateway entry, explicit SSO return retains independent RP sessions',passed:true})
 for(const mode of ['logout','disable'])await remoteRevocation(h,pages,mode)
 await signingKey(h,pages)
}
