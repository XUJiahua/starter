// Protocol values remain private in this closure. Only bounded booleans/counts
// and approved client names are exposed to ordinary evidence on either outcome.
export function observeSharedNative(context,c){
 const clients=[...Object.values(c.clients),...Object.values(c.sharedOIDC.clients)]
 const seen=new Set(),flows=[]
 let passwords=0,otp=0
 const listener=request=>{
  const u=new URL(request.url()),q=u.searchParams
  if(request.method()==='POST'&&(u.origin+u.pathname).startsWith(c.issuer+'/login-actions/')){
   const form=new URLSearchParams(request.postData()||'')
   if(form.has('password'))passwords++
   if(form.has('otp')||form.has('totp'))otp++
  }
  if(!request.isNavigationRequest())return
  if(u.origin+u.pathname===c.issuer+'/protocol/openid-connect/auth'){
   const client=clients.find(item=>item.clientId===q.get('client_id'))
   const callback=client?.callback||client?.origin+'/api/starter/auth/oidc/'+client?.providerId+'/callback'
   const fresh=['state','nonce','code_challenge'].every(key=>{const value=q.get(key);if(!value||seen.has(value))return false;seen.add(value);return true})
   const valid=!!client&&fresh&&q.get('redirect_uri')===callback&&q.get('response_type')==='code'&&q.get('scope')==='openid profile email'&&q.get('code_challenge_method')==='S256'&&!q.has('prompt')
   flows.push({clientId:client?.clientId||'unapproved',state:q.get('state'),callback,valid,callbackObserved:false})
  }else if(u.pathname.includes('/callback')){
   const flow=flows.find(item=>item.state===q.get('state'))
   if(!flow||flow.callbackObserved||u.origin+u.pathname!==flow.callback||!q.get('code'))flows.push({clientId:'unapproved',valid:false,callbackObserved:false})
   else flow.callbackObserved=true
  }
 }
 context.on('request',listener)
 return {summary:()=>({passwordSubmits:passwords,otpSubmits:otp,flows:flows.map(f=>({clientId:f.clientId,valid:f.valid,callbackObserved:f.callbackObserved}))}),close:()=>context.off('request',listener)}
}


// Interpret only fixed Playwright call-log markers, never publish raw messages.
export function nativeActionFailure(error){
 const message=String(error?.message||'').slice(0,32768)
 return {clicked:message.includes('click action done'),navigationWait:message.includes('waiting for scheduled navigations to finish'),elementWait:message.includes('waiting for locator('),navigationObserved:message.includes('navigated to')}
}
