import test from 'node:test'
import assert from 'node:assert/strict'
import {EventEmitter} from 'node:events'
import {observeSharedNative} from './runtime-env/tunnel-shared-native-observer.mjs'

test('native shared OIDC observer exports finite counts and never credentials or navigation URLs',()=>{
 const context=new EventEmitter(),issuer='https://idp.example/realms/business'
 const client={clientId:'issues-a',origin:'https://issues.example',callback:'https://issues.example/_starter/oidc/callback/11111111-1111-4111-8111-111111111111'}
 const c={issuer,clients:{},sharedOIDC:{clients:{a:client}}},observer=observeSharedNative(context,c)
 const canary='private-canary-state',nonce='private-canary-nonce',code='private-canary-code',password='private-canary-password'
 const emit=(url,method='GET',body='',navigation=true)=>context.emit('request',{url:()=>url,method:()=>method,postData:()=>body,isNavigationRequest:()=>navigation})
 emit(issuer+'/protocol/openid-connect/auth?'+new URLSearchParams({client_id:client.clientId,redirect_uri:client.callback,response_type:'code',scope:'openid profile email',state:canary,nonce,code_challenge:'private-canary-verifier',code_challenge_method:'S256'}))
 emit(issuer+'/login-actions/authenticate','POST',new URLSearchParams({password}).toString(),false)
 emit('https://other.example/login-actions/authenticate','POST',new URLSearchParams({password}).toString(),false)
 emit(client.callback+'?'+new URLSearchParams({state:canary,code}))
 const result=observer.summary(),raw=JSON.stringify(result)
 assert.equal(result.passwordSubmits,1);assert.equal(result.otpSubmits,0);assert.equal(result.flows.length,1)
 assert.equal(result.flows[0].valid,true);assert.equal(result.flows[0].callbackObserved,true)
 for(const value of [canary,nonce,code,password,'private-canary-verifier',client.callback,issuer])assert.equal(raw.includes(value),false)
 observer.close();assert.equal(context.listenerCount('request'),0)
})

test('invalid native client and duplicate callback remain finite failures',()=>{
 const context=new EventEmitter(),c={issuer:'https://idp.example/realms/business',clients:{},sharedOIDC:{clients:{}}},o=observeSharedNative(context,c)
 context.emit('request',{url:()=>c.issuer+'/protocol/openid-connect/auth?client_id=private-canary&state=private-canary',method:()=> 'GET',isNavigationRequest:()=>true})
 assert.equal(o.summary().flows[0].valid,false);assert.equal(JSON.stringify(o.summary()).includes('private-canary'),false);o.close()
})

test('native action failure projection retains only fixed call-log flags',async()=>{
 const {nativeActionFailure}=await import('./runtime-env/tunnel-shared-native-observer.mjs')
 const canary='sensitive-canary-state-nonce-password'
 const value=nativeActionFailure(Error('click action done; waiting for scheduled navigations to finish; navigated to https://private.invalid/?code='+canary))
 assert.deepEqual(value,{clicked:true,navigationWait:true,elementWait:false,navigationObserved:true})
 assert.equal(JSON.stringify(value).includes(canary),false)
 assert.deepEqual(nativeActionFailure(Error(canary)),{clicked:false,navigationWait:false,elementWait:false,navigationObserved:false})
})
