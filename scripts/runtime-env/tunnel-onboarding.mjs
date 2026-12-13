// The original local-core UI case now also exercises the real onboarding slice.
// No mock auth, new manager, fixture HTTP seed, or KC dependency.
import assert from 'node:assert/strict'
import {humanRequest} from './tunnel-local.mjs'
export async function onboarding(h){
 const page=h.page,root=h.c.origins.control,path='/api/starter/tenants/alpha/tunnel/setups'
 await page.goto(root+'/#/starter/tunnel/onboarding?tenant=alpha')
 await page.getByRole('heading',{name:'保存应用接入',exact:true}).waitFor()
 await page.getByRole('textbox',{name:'应用名称（必填）',exact:true}).fill('接入保存恢复事项')
 await page.getByRole('textbox',{name:'内网应用地址（必填）',exact:true}).fill('http://private.example:8080')
 await page.getByRole('combobox',{name:'已批准业务入口（必填）',exact:true}).selectOption(h.c.onboardingEntry.id)
 // Intercept the response in the actual trusted browser network. route.fetch()
 // would dial from the host Playwright driver, outside this isolated topology.
 let committed,original,posts=0,resolveLost,rejectLost,timer
 const lost=new Promise((yes,no)=>{resolveLost=yes;rejectLost=no}),cdp=await h.context.newCDPSession(page)
 const record=request=>{if(request.method()==='POST'&&new URL(request.url()).pathname===path){posts++;original=request.postDataJSON()}}
 page.on('request',record)
 cdp.on('Fetch.requestPaused',event=>{void(async()=>{
  if(event.request.method!=='POST'){await cdp.send('Fetch.continueRequest',{requestId:event.requestId});return}
  try{
   assert.equal(event.responseStatusCode,200)
   const raw=await cdp.send('Fetch.getResponseBody',{requestId:event.requestId})
   const body=JSON.parse(raw.base64Encoded?Buffer.from(raw.body,'base64').toString():raw.body)
   assert.equal(body.code,0);committed=body.data
   await cdp.send('Fetch.failRequest',{requestId:event.requestId,errorReason:'Aborted'});resolveLost()
  }catch(error){await cdp.send('Fetch.failRequest',{requestId:event.requestId,errorReason:'Aborted'}).catch(()=>{});rejectLost(error)}
 })()})
 await cdp.send('Fetch.enable',{patterns:[{urlPattern:root+path,requestStage:'Response'}]})
 try{
  timer=setTimeout(()=>rejectLost(new Error('bounded committed setup response unavailable')),10000)
  await page.getByRole('button',{name:'保存接入配置',exact:true}).click()
  await lost
  await page.getByRole('button',{name:'刷新权限',exact:true}).waitFor()
  assert.ok(committed?.setup?.id)
 }finally{clearTimeout(timer);page.off('request',record);await cdp.send('Fetch.disable');await cdp.detach()}
 await page.getByRole('button',{name:'刷新权限',exact:true}).click()
 await page.getByRole('heading',{name:'接入配置已保存',exact:true}).waitFor()
 assert.equal(posts,1)
 assert.equal(await page.getByRole('textbox',{name:'应用名称（必填）',exact:true}).inputValue(),'接入保存恢复事项')
 await page.reload();await page.getByRole('heading',{name:'接入配置已保存',exact:true}).waitFor()
 await page.getByRole('textbox',{name:'应用名称（必填）',exact:true}).fill('接入事项修改后')
 await page.getByRole('textbox',{name:'内网应用地址（必填）',exact:true}).fill('https://edited.example:8443')
 await page.getByRole('button',{name:'保存应用修改',exact:true}).click()
 await page.getByText('已保存。设备上线和目标可达仍需后续确认。',{exact:true}).waitFor()
 await page.reload();await page.getByRole('heading',{name:'接入配置已保存',exact:true}).waitFor()
 assert.equal(await page.getByRole('textbox',{name:'内网应用地址（必填）',exact:true}).inputValue(),'https://edited.example:8443')
 const recovered=await humanRequest(page,path,'POST',original)
 assert.equal(recovered.status,200);assert.equal(recovered.body.data.replayed,true)
 assert.equal(recovered.body.data.setup.id,committed.setup.id)
 assert.equal(recovered.body.data.application.targetURL,'https://edited.example:8443')
 const stale=await humanRequest(page,path+'/'+committed.setup.id,'PATCH',{title:'stale',targetURL:'http://wrong.example:80',version:1,applicationVersion:1})
 assert.equal(stale.status,409)
 const bad=await humanRequest(page,path,'POST',{...original,publicHost:'forged.example'})
 assert.equal(bad.status,400)
 h.steps.push({step:'real atomic application-first save; lost committed response recovered without duplicate or material; reload edit and original confirmation do not replay old target; stale version and forged host refused',passed:true,postCount:posts,setupVersion:recovered.body.data.setup.version,applicationVersion:recovered.body.data.application.version})
 for(const width of [1440,390,320]){
  await page.setViewportSize({width,height:1000})
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false)
  await page.screenshot({path:h.evidence+'/onboarding-'+width+'.png',fullPage:true})
 }
}
