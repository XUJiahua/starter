import {test} from 'node:test'
import assert from 'node:assert/strict'
import {registerHooks} from 'node:module'
import {randomUUID} from 'node:crypto'

// These tests drive the real journey functions. Only their external browser /
// IdP adapters are replaced; they are not receipts of real authentication.
async function entry(file,stubs,work){
 const url=new URL('./runtime-env/'+file,import.meta.url),key='starter.auth-contract.'+randomUUID(),prefix='starter-auth-contract:'+key+'/'
 globalThis[Symbol.for(key)]=stubs
 const hooks=registerHooks({
  resolve(name,context,next){
   if(context.parentURL?.startsWith(url.href)&&Object.hasOwn(stubs,name))return {url:prefix+name,shortCircuit:true}
   return next(name,context)
  },
  load(target,context,next){
   if(!target.startsWith(prefix))return next(target,context)
   const name=target.slice(prefix.length),exports=Object.keys(stubs[name]).map(symbol=>'export const '+symbol+'=stub['+JSON.stringify(symbol)+'];').join('\n')
   return {format:'module',source:'const stub=globalThis[Symbol.for('+JSON.stringify(key)+')]['+JSON.stringify(name)+'];\n'+exports,shortCircuit:true}
  }
 })
 try{await work(await import(url.href+'?contract='+randomUUID()))}
 finally{hooks.deregister();delete globalThis[Symbol.for(key)]}
}

test('native compatibility authenticates once and still rejects implicit local membership',async t=>{
 t.mock.timers.enable({apis:['Date'],now:44000})
 for(const fault of ['none','unauthenticated','implicit-membership','allowed-business']){
  let login=0,callbacks=0,form=0;const requests=[],actions=[],steps=[]
  const page={locator:selector=>({
   waitFor:async()=>{},getAttribute:async()=>['kc-passwd-update-form','kc-totp-settings-form'][form],
   fill:async()=>{assert.ok(['#username','#password','#password-new','#password-confirm','#totp','#userLabel'].includes(selector),'unexpected credential policy step')},
   inputValue:async()=>{assert.equal(selector,'#totpSecret');return 'synthetic-worker-only'},
   click:async()=>{actions.push(selector);if(['#kc-submit','#saveTOTPBtn'].includes(selector))form++}
  })}
  const h={page,context:{},c:{people:{unbound:{username:'owned',password:'synthetic'}},origins:{control:'https://control.invalid'}},checkpoint:async()=>{},steps}
  await entry('tunnel-keycloak-actions.mjs',{
   './tunnel-login.mjs':{enterTunnelLogin:async()=>{login++},waitForTunnelControlCallback:async()=>{callbacks++}},
   './tunnel-idp-operator.mjs':{operatorIdPRequest:async()=>assert.fail('no IdP policy/admin queries in callback compatibility')},
   './tunnel-local.mjs':{humanRequest:async(_,path)=>{
    requests.push(path)
    if(path==='/api/starter/me')return {status:fault==='unauthenticated'?401:200}
    if(path==='/api/starter/capabilities')return {body:{data:{spaces:fault==='implicit-membership'?['foreign']:[]}}}
    return {status:fault==='allowed-business'?200:403}
   }}
  },async({nativeCallbackCompatibility})=>{
   if(fault==='none')await nativeCallbackCompatibility(h)
   else await assert.rejects(nativeCallbackCompatibility(h),{code:'ERR_ASSERTION'})
  })
  assert.equal(login,1);assert.equal(callbacks,1)
  assert.deepEqual(actions,['#kc-login','#kc-submit','#saveTOTPBtn'])
  if(fault==='none'){assert.equal(requests.length,3);assert.equal(steps.length,1)}
 }
})

test('remote disable accepts IdP session retention changes but requires project denial and recovery',async()=>{
 for(const retained of [0,1,2])for(const deny of [true,false]){
  let enabled=true,revoked=false,recovered=false,logouts=0;const before=[{id:'original'}],calls=[],statuses=[]
  const makePage=()=>{const page={
   authenticated:false,
   evaluate:async()=>{const status=recovered?(page.authenticated?200:401):revoked&&deny?401:200;statuses.push(status);return status},
   goto:async()=>{},getByRole:()=>({click:async()=>{}}),url:()=> 'https://idp.invalid/',
   locator:()=>({waitFor:async()=>{},fill:async()=>{},click:async()=>{}})
  };return page}
  const pages={a:makePage(),b:makePage()},h={page:makePage(),steps:[],attribution:[],checkpoint:async()=>{},
   c:{people:{alice:{sub:'owned-user',username:'owned',password:'synthetic'}},origins:{control:'https://control.invalid',idp:'https://idp.invalid'},subjects:{a:{alice:'owner'}}},
   controlCallback:async()=>{recovered=true},launch:async()=>makePage()}
  await entry('tunnel-oidc-lifecycle.mjs',{
   './tunnel-keycloak-actions.mjs':{realmOperator:async()=>async(path,options={})=>{
    calls.push({path,method:options.method||'GET'})
    if(path.endsWith('/logout')){logouts++;return {status:204}}
    if(path.endsWith('/sessions'))return {status:200,body:!revoked?before:logouts?[]:Array.from({length:retained},(_,n)=>({id:'idp-retained-'+n}))}
    if(options.method==='PUT'){enabled=JSON.parse(options.body).enabled;if(!enabled)revoked=true;return {status:204}}
    return {status:200,body:{id:'owned-user',username:'owned',enabled}}
   }},
   './tunnel-personas.mjs':{acceptJITPersona:async()=>{}},'./tunnel-standard-oidc.mjs':{signIn:async(_,key,page)=>{page.authenticated=true}},
   './tunnel-local.mjs':{humanRequest:async(page,path,method)=>({status:method==='POST'&&page===pages.b?403:200,body:{data:{ownerId:'owner'}}})}
  },async({remoteRevocation})=>{
   // returnToControl replaces the edge page objects; preserve their role in the stub.
   const originalLaunch=h.launch;h.launch=async key=>{const p=await originalLaunch();if(key==='b')pages.b=p;return p}
   if(deny)await remoteRevocation(h,pages,'disable')
   else await assert.rejects(remoteRevocation(h,pages,'disable'),{code:'ERR_ASSERTION'})
  })
  assert.equal(enabled,true,'owned account restoration must survive assertion failure')
  if(deny){assert.equal(logouts,1);assert.ok(recovered);assert.ok(statuses.includes(401));assert.equal(h.steps.at(-1).passed,true)}
  else{assert.equal(recovered,false);assert.equal(h.steps.length,0)}
  assert.ok(calls.every(call=>call.path.startsWith('/users/owned-user')))
 }
})
