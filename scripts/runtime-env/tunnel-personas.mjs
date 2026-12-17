// Explicit operator-owned governance AFTER real issuer/sub JIT. This module is
// acceptance tooling only; it never manufactures identities or HTTP credentials.
import assert from 'node:assert/strict'
import {join} from 'node:path'
import {write} from './core.mjs'
import {observePersonaRequests,personaFailureView} from './tunnel-attribution.mjs'

export async function acceptJITPersona(h,key,name,page,{readOnly=false}={}){
 if(readOnly)assert.ok(key==='b'&&name==='alice')
 const me=await page.evaluate(async()=>{const r=await fetch('/api/starter/me');return {status:r.status,body:await r.json()}})
 assert.equal(me.status,200);const account=me.body.data.account
 assert.match(account.id,/^[a-f0-9-]{36}$/)
 const subject='gva:'+account.id,known=h.c.subjects[key][name]
 if(known){assert.equal(subject,known);return me.body.data}
 const caps=await page.evaluate(async()=>{const r=await fetch('/api/starter/capabilities');return {status:r.status,body:await r.json()}})
 assert.equal(caps.status,200);assert.equal(caps.body.data.format,'starter-capabilities/v4');assert.deepEqual(caps.body.data.spaces,[])
 const pg=h.d.tunnel.containers.find(ref=>ref.key==='pg-'+key)
 const configured=JSON.parse(await h.resources.exec(pg,['/release/tunnel-fixture','-identity-stdin'],{environment:{STARTER_DATABASE_DSN:h.c.databases[key].ownerDSN},input:JSON.stringify({mode:'identity',identity:{action:'persona',component:key,name:readOnly?'reader':name,issuer:h.c.issuer,externalSubject:h.c.people[name].sub}})}))
 assert.equal(configured.subject,subject);h.c.subjects[key][name]=subject
 await write(join(h.d.root,'private/tunnel/config.json'),h.c)
 h.steps.push({step:'bare JIT then explicit canonical fixture governance '+key+' '+name,passed:true,implicitTenantGrants:false})
 // A hash-only navigation retains the bare account's cached capabilities.
 // Use the same public refresh/space transition as main's joinBare acceptance.
 await page.getByRole('button',{name:'刷新权限',exact:true}).click()
 if(!['nomember','unbound','operator'].includes(name)){
  const space=page.getByRole('combobox',{name:'当前空间',exact:true})
  await space.locator('option[value="alpha"]').waitFor({state:'attached'})
  await space.selectOption('alpha')
 }
 await page.goto(h.c.origins[key]+'/#/starter'+(['nomember','unbound','operator'].includes(name)?'':'?tenant=alpha'))
 await page.getByRole('main').getByRole('heading',{name:'工作台',exact:true}).waitFor()
 const current=await page.evaluate(async()=>{const r=await fetch('/api/starter/me');return {status:r.status,body:await r.json()}})
 assert.equal(current.status,200);assert.equal(current.body.data.account.id,account.id)
 return current.body.data
}

// Populate only the identities needed by the original edge cases, in separate
// contexts before the cold case clears its browser cache and starts its load.
export async function prepareEdgePersonas(h,purpose='cold'){
 assert.ok(['cold','connect'].includes(purpose))
 for(const name of purpose==='cold'?['alice']:['connector']){
  const context=await h.browser.newContext({locale:'zh-CN'})
  let operator,pageKey='control',activePage,requests,closeFailure
  try{
   const {configureTunnelPresentation}=await import('./tunnel-login.mjs');await configureTunnelPresentation(context,h.c.origins);context.setDefaultTimeout(10000)
   operator=Object.assign(new h.constructor(),h,{context,page:await context.newPage(),owned:[],events:[],responseObservers:[],steps:[],attribution:[],privateFailures:[]})
   operator.phase='controller-login-entry';await operator.login(name)
   for(const key of name==='alice'?['a','b']:['a']){
    requests?.detach();activePage=null;requests=null
    pageKey=key+'-application';operator.phase='edge-persona-launch'
    const page=await operator.launch(key,false,{probe:false});activePage=page
    requests=observePersonaRequests(page,h.c.origins[key])
    operator.phase='edge-persona-sso-entry';await page.getByRole('button',{name:'使用 本任务 Keycloak 登录',exact:true}).click()
    operator.phase='edge-persona-callback';await page.waitForURL(u=>u.origin===h.c.origins[key]&&!u.pathname.includes('/callback')&&!u.hash.startsWith('#/login'))
    await page.getByRole('main').getByRole('heading',{name:'工作台',exact:true}).waitFor()
    operator.phase='edge-persona-governance';await acceptJITPersona(operator,key,name,page)
   }
   h.steps.push(...operator.steps.filter(step=>step.implicitTenantGrants===false))
  }catch(error){
   const phase=operator?.phase||'edge-persona-context'
   h.phase=phase
   try{
    if(operator){h.attribution.push(...operator.attribution);(h.events||=[]).push(...operator.events)}
    if(activePage){
     const view=await personaFailureView(activePage,h.c.origins,requests)
     h.attribution.push({case:h.caseKey||'tunnel',pageKey,phase:'edge-persona-failure-view',at:Date.now(),...view})
    }
    h.captureCaseFailure(error,pageKey,phase)
   }catch{/* Observation/publication errors cannot replace the original failure. */}
   throw error
  }finally{
   requests?.detach()
   try{await context.close()}catch(error){
    closeFailure={error}
    try{h.captureCaseFailure(error,pageKey,'edge-persona-close')}catch{/* Close still fails even if attribution is unavailable. */}
   }
  }
  if(closeFailure)throw closeFailure.error
 }
}
