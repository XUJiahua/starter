// Private synthetic accounts only. No seed, OTP, session or admin token in results.
import assert from 'node:assert/strict'
import {createHmac,randomBytes} from 'node:crypto'
import {operatorIdPRequest} from './tunnel-idp-operator.mjs'
import {enterTunnelLogin,waitForTunnelControlCallback} from './tunnel-login.mjs'
import {humanRequest} from './tunnel-local.mjs'

// RFC 6238 for the fixed test realm's six-digit, 30-second HmacSHA1 policy.
// Keycloak's registration form carries the raw secret, not its base32 rendering.
function testOTP(secret,step){
 const counter=Buffer.alloc(8)
 counter.writeBigUInt64BE(BigInt(step))
 const digest=createHmac('sha1',secret).update(counter).digest()
 const value=digest.readUInt32BE(digest[19]&15)&0x7fffffff
 return String(value%1000000).padStart(6,'0')
}

// The fixture accepts only the current counter. Leave five seconds for the
// form round trip and never retry a submitted action, even after a rollover.
export async function submitFixtureOTP(page,secret,enrolledStep){
 const registration=enrolledStep===undefined
 const period=30000,margin=5000,now=Date.now()
 const step=Math.max(Math.floor((now+margin)/period),registration?0:enrolledStep+1)
 const earliest=step*period+500
 if(now<earliest){
  await page.waitForTimeout(earliest-now)
  const issuedAt=Date.now()
  assert.ok(issuedAt>=step*period&&issuedAt+margin<(step+1)*period,'fixture TOTP submission window missed')
 }
 await page.locator(registration?'#totp':'#otp').fill(testOTP(secret,step))
 if(registration)await page.locator('#userLabel').fill('Disposable acceptance worker')
 await page.locator(registration?'#saveTOTPBtn':'#kc-login').click()
 return step
}

export async function realmOperator(h){
 const {issuer,idpAdmin,realm,realmId}=h.c
 const post={method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:new URLSearchParams({
  grant_type:'password',client_id:'admin-cli',username:idpAdmin.username,password:idpAdmin.password
 }).toString()}
 const auth=await operatorIdPRequest(h.resources,issuer,'/realms/master/protocol/openid-connect/token',post)
 assert.ok(auth.status===200&&auth.body.access_token)
 const headers={Authorization:'Bearer '+auth.body.access_token,'Content-Type':'application/json'}
 const request=(path,options={})=>operatorIdPRequest(h.resources,issuer,'/admin/realms/'+realm+path,{...options,headers})
 const current=await request('')
 assert.ok(current.status===200&&current.body.id===realmId)
 return request
}

export async function clientOutage(h,a,b){
 await h.checkpoint('standard-client-disabled')
 const request=await realmOperator(h),client=h.c.clients.a,path='/clients/'+client.id
 const current=await request(path)
 assert.ok(current.status===200&&current.body.id===client.id&&current.body.enabled&&current.body.clientId===client.clientId)
 async function setEnabled(enabled){
  const result=await request(path,{method:'PUT',body:JSON.stringify({...current.body,enabled})})
  assert.equal(result.status,204)
  const actual=await request(path)
  assert.ok(actual.status===200&&actual.body.id===client.id&&actual.body.enabled===enabled)
 }
 const projects='/api/starter/tenants/alpha/projects'
 try{
  await setEnabled(false)
  assert.equal((await humanRequest(a,projects)).status,503)
  assert.equal((await humanRequest(b,projects)).status,200)
  assert.equal((await humanRequest(a,'/api/starter/auth/logout','POST')).status,200)
  await a.goto(h.c.origins.a+'/')
  await a.getByRole('button',{name:'使用 本任务 Keycloak 登录',exact:true}).click()
  await a.waitForURL(u=>u.origin===h.c.origins.idp&&u.pathname.endsWith('/protocol/openid-connect/auth'))
  await a.locator('#kc-error-message').waitFor()
 }finally{await setEnabled(true)}
 await a.goto(h.c.origins.a+'/')
 assert.equal((await humanRequest(a,projects)).status,401)
 h.steps.push({step:'disabled A denies introspection and login, B still reads, A logged out before restoration',passed:true})
}

export async function keycloakActions(h){
 const {people,origins}=h.c,page=h.page
 const login=()=>enterTunnelLogin(h.context,page,origins.control+'/#/login')
 async function credentials(person,password){
  await page.locator('#username').fill(person.username)
  await page.locator('#password').fill(password)
  await page.locator('#kc-login').click()
 }
 await h.checkpoint('standard-password-lockout')
 await login()
 const locked=people.nomember
 for(let i=0;i<2;i++){
  await credentials(locked,'invalid-fixture-input')
  await page.locator('#kc-form-login [aria-invalid="true"]').first().waitFor()
 }
 const request=await realmOperator(h)
 const lock=await request('/attack-detection/brute-force/users/'+locked.sub)
 assert.ok(lock.status===200&&lock.body.disabled===true)
 await credentials(locked,locked.password)
 await page.locator('#kc-form-login [aria-invalid="true"]').first().waitFor()
 h.steps.push({step:'incorrect password and temporary lockout including correct password while locked',passed:true})

 await h.checkpoint('standard-required-actions')
 await login()
 const person=people.unbound,password=randomBytes(32).toString('hex')
 await credentials(person,person.password)
 let seed,enrolledStep
 const pending=new Set(['kc-passwd-update-form','kc-totp-settings-form'])
 while(pending.size){
  const action=page.locator('#kc-passwd-update-form, #kc-totp-settings-form')
  await action.waitFor()
  const id=await action.getAttribute('id')
  assert.ok(pending.delete(id),'unexpected or repeated Keycloak required action')
  if(id==='kc-passwd-update-form'){
   await h.checkpoint('standard-update-password')
   await page.locator('#password-new').fill(password)
   await page.locator('#password-confirm').fill(password)
   await page.locator('#kc-submit').click()
  }else{
   await h.checkpoint('standard-configure-totp')
   seed=await page.locator('#totpSecret').inputValue()
   enrolledStep=await submitFixtureOTP(page,seed)
  }
 }
 await h.checkpoint('standard-required-actions-callback')
 await waitForTunnelControlCallback(page,origins.control)
 const first=await humanRequest(page,'/api/starter/me')
 assert.equal(first.status,200)
 assert.deepEqual((await humanRequest(page,'/api/starter/capabilities')).body.data.spaces,[])
 assert.equal((await humanRequest(page,'/api/starter/tenants/alpha/tunnel/sites')).status,403)
 await h.checkpoint('standard-otp-challenge')
 await login()
 await credentials(person,password)
 await page.locator('#otp').fill('invalid')
 await page.locator('#kc-login').click()
 await page.locator('#otp[aria-invalid="true"]').waitFor()
 await submitFixtureOTP(page,seed,enrolledStep)
 await waitForTunnelControlCallback(page,origins.control)
 assert.equal((await humanRequest(page,'/api/starter/me')).body.data.account.id,first.body.data.account.id)
 h.steps.push({step:'UPDATE_PASSWORD, CONFIGURE_TOTP, invalid and valid OTP, external realm role grants no membership',passed:true})
}
