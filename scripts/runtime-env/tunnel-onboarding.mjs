// The original local-core UI case now also exercises the real onboarding slice.
// No mock auth, new manager, fixture HTTP seed, or KC dependency.
import assert from 'node:assert/strict'
import {humanRequest} from './tunnel-local.mjs'
// Hold only the first matching *real* response in the fixture browser. Later
// background reads still reach the server; no auth/body is supplied by the test.
async function heldResponse(h,method,pathname,start,during,lose=false){
 const cdp=await h.context.newCDPSession(h.page)
 let paused,resolve,reject,timer
 const entered=new Promise((yes,no)=>{resolve=yes;reject=no})
 cdp.on('Fetch.requestPaused',event=>{
  if(paused||event.request.method!==method||new URL(event.request.url).pathname!==pathname){void cdp.send('Fetch.continueRequest',{requestId:event.requestId}).catch(reject);return}
  paused=event.requestId;resolve()
 })
 await cdp.send('Fetch.enable',{patterns:[{urlPattern:h.c.origins.control+pathname+'*',requestStage:'Response'}]})
 try{
  timer=setTimeout(()=>reject(new Error('bounded onboarding response pause unavailable')),10000)
  await start();await entered;clearTimeout(timer);await during()
 }finally{
  clearTimeout(timer)
  if(paused)await cdp.send(lose?'Fetch.failRequest':'Fetch.continueRequest',{requestId:paused,...(lose?{errorReason:'Aborted'}:{})})
  await cdp.send('Fetch.disable');await cdp.detach()
 }
}
async function backgroundRefresh(h,expect,trigger=()=>h.page.evaluate(()=>window.dispatchEvent(new Event('focus')))){
 const page=h.page,capabilities=page.waitForResponse(r=>new URL(r.url()).pathname==='/api/starter/capabilities')
 const lists=page.waitForResponse(r=>new URL(r.url()).pathname==='/api/starter/tenants/alpha/tunnel/setups'&&r.request().method()==='GET')
 await trigger()
 const caps=await (await capabilities).json();assert.equal(caps.data.fingerprint,h.onboardingFingerprint)
 await (await lists).finished()
 await expect(page.getByText('正在核对接入记录…',{exact:true})).toHaveCount(0)
}
async function reloadPage(page){
 const accept=dialog=>dialog.accept();page.on('dialog',accept)
 try{await page.reload()}finally{page.off('dialog',accept)}
 await page.getByRole('heading',{name:/保存应用接入|接入配置已保存/,exact:true}).first().waitFor()
}
export async function onboarding(h,expect){
 const page=h.page,root=h.c.origins.control,path='/api/starter/tenants/alpha/tunnel/setups'
 h.onboardingFingerprint=(await humanRequest(page,'/api/starter/capabilities')).body.data.fingerprint
 const failures=[]
 const check=async(name,work)=>{
  try{await work();h.steps.push({step:name,passed:true})}
  catch(error){failures.push({name,message:error.message});h.steps.push({step:name,passed:false,diagnostic:error.message.slice(0,300)})}
 }
 await page.goto(root+'/#/starter/tunnel/onboarding?tenant=alpha')
 await page.getByRole('heading',{name:'保存应用接入',exact:true}).waitFor()
 await page.getByRole('textbox',{name:'应用名称（必填）',exact:true}).fill('接入保存恢复事项')
 await page.getByRole('textbox',{name:'内网应用地址（必填）',exact:true}).fill('http://private.example:8080')
 await page.getByRole('combobox',{name:'已批准业务入口（必填）',exact:true}).selectOption(h.c.onboardingEntry.id)
 await check('onboarding held selectSite survives same-fingerprint refresh without permanent busy or mutation',async()=>{
  const button=page.getByRole('button',{name:'保存接入配置',exact:true})
  let writes=0
  const record=r=>{if(r.method()==='POST'&&new URL(r.url()).pathname===path)writes++};page.on('request',record)
  try{
   await heldResponse(h,'GET','/api/starter/tenants/alpha/tunnel/sites/'+h.sites.a.site.id+'/agents',()=>page.getByRole('combobox',{name:'接入位置',exact:true}).selectOption(h.sites.a.site.id),async()=>{await backgroundRefresh(h,expect);assert.equal(await button.isDisabled(),true)})
   await expect(button).toBeEnabled({timeout:2000});assert.equal(writes,0)
   await expect(page.getByText('复用已有设备：'+h.sites.a.agent.title,{exact:true})).toBeVisible()
  }finally{page.off('request',record)}
 })
 // Explicitly discard this selection-only fixture draft before the original
 // new-site save. This also lets one red run record both independent findings.
 await reloadPage(page)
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
 await check('onboarding background refresh preserves saved-setup draft, focus and dirty navigation guard',async()=>{
  const title=page.getByRole('textbox',{name:'应用名称（必填）',exact:true}),target=page.getByRole('textbox',{name:'内网应用地址（必填）',exact:true})
  await title.fill('未提交名称草稿');await target.fill('http://draft.example:8080')
  await backgroundRefresh(h,expect)
  assert.equal(await title.inputValue(),'未提交名称草稿');assert.equal(await target.inputValue(),'http://draft.example:8080')
  await heldResponse(h,'GET',path,async()=>{
   const caps=page.waitForResponse(r=>new URL(r.url()).pathname==='/api/starter/capabilities')
   await page.evaluate(()=>window.dispatchEvent(new Event('focus')))
   assert.equal((await (await caps).json()).data.fingerprint,h.onboardingFingerprint)
  },async()=>{await expect(target).toBeEnabled();await title.fill('刷新读取期间的新草稿');await target.fill('http://newer-draft.example:8080')})
  await expect(page.getByText('正在核对接入记录…',{exact:true})).toHaveCount(0)
  assert.equal(await title.inputValue(),'刷新读取期间的新草稿');assert.equal(await target.inputValue(),'http://newer-draft.example:8080')
  assert.equal(await target.evaluate(el=>el===document.activeElement),true)
  await page.getByRole('link',{name:'返回应用接入与站点管理',exact:true}).click()
  await page.locator('.el-message-box').getByRole('button',{name:'继续编辑',exact:true}).click()
  assert.ok(new URL(page.url()).hash.includes('/onboarding'));assert.equal(await title.inputValue(),'刷新读取期间的新草稿')
 })
 await check('onboarding explicit saved reload owns its busy lock across background refresh',async()=>{
  const button=page.getByRole('button',{name:'重新读取已保存配置',exact:true})
  await heldResponse(h,'GET',path+'/'+committed.setup.id,()=>button.click(),async()=>{await backgroundRefresh(h,expect);assert.equal(await button.isDisabled(),true)})
  await expect(button).toBeEnabled({timeout:2000})
  assert.equal(await page.getByRole('textbox',{name:'内网应用地址（必填）',exact:true}).inputValue(),'https://edited.example:8443')
 })
 await reloadPage(page)
 await check('onboarding committed edit response survives background refresh, unlocks once and never replays mutation',async()=>{
  const button=page.getByRole('button',{name:'保存应用修改',exact:true});let writes=0
  const record=r=>{if(r.method()==='PATCH'&&new URL(r.url()).pathname===path+'/'+committed.setup.id)writes++};page.on('request',record)
  await page.getByRole('textbox',{name:'应用名称（必填）',exact:true}).fill('后台刷新期间保存')
  try{
   await heldResponse(h,'PATCH',path+'/'+committed.setup.id,()=>button.click(),async()=>{await backgroundRefresh(h,expect);assert.equal(await button.isDisabled(),true)})
   await expect(button).toBeEnabled({timeout:2000});assert.equal(writes,1)
   const found=await humanRequest(page,path+'/'+committed.setup.id)
   assert.equal(found.body.data.application.title,'后台刷新期间保存')
   await expect(page.getByText('已保存。设备上线和目标可达仍需后续确认。',{exact:true})).toBeVisible()
  }finally{page.off('request',record)}
 })
 await reloadPage(page)
 await check('onboarding committed edit lost during refresh remains unknown until explicit read, with one mutation',async()=>{
  const button=page.getByRole('button',{name:'保存应用修改',exact:true});let writes=0
  const record=r=>{if(r.method()==='PATCH'&&new URL(r.url()).pathname===path+'/'+committed.setup.id)writes++};page.on('request',record)
  await page.getByRole('textbox',{name:'应用名称（必填）',exact:true}).fill('已提交但响应未知')
  try{
   await heldResponse(h,'PATCH',path+'/'+committed.setup.id,()=>button.click(),async()=>{await backgroundRefresh(h,expect);assert.equal(await button.isDisabled(),true)},true)
   await expect(page.getByText('保存结果尚不明确。请先核对原请求；不会自动重放写入或生成新注册材料。',{exact:true})).toBeVisible()
   await backgroundRefresh(h,expect,()=>page.getByRole('button',{name:'刷新权限',exact:true}).click())
   assert.equal(await button.isDisabled(),true)
   assert.equal(await page.getByRole('textbox',{name:'应用名称（必填）',exact:true}).inputValue(),'已提交但响应未知')
   await page.getByRole('button',{name:'重新读取已保存配置',exact:true}).click()
   await expect(button).toBeEnabled();assert.equal(writes,1)
   assert.equal((await humanRequest(page,path+'/'+committed.setup.id)).body.data.application.title,'已提交但响应未知')
  }finally{page.off('request',record)}
 })
 await reloadPage(page)
 const recoveryPage=await h.context.newPage(),recovery={...h,page:recoveryPage}
 try{
  await recoveryPage.goto(root+'/#/starter/tunnel/onboarding?tenant=alpha&request='+crypto.randomUUID())
  await recoveryPage.getByRole('button',{name:'核对原请求',exact:true}).waitFor()
  await check('onboarding explicit request confirmation survives background refresh and remains retryable without writes',async()=>{
   const request=new URLSearchParams(new URL(recoveryPage.url()).hash.split('?')[1]).get('request'),button=recoveryPage.getByRole('button',{name:'核对原请求',exact:true});let writes=0
   const record=r=>{if(['POST','PATCH'].includes(r.method())&&new URL(r.url()).pathname.startsWith(path))writes++};recoveryPage.on('request',record)
   try{
    await heldResponse(recovery,'GET','/api/starter/tenants/alpha/tunnel/setup-requests/'+request,()=>button.click(),async()=>{await backgroundRefresh(recovery,expect);assert.equal(await button.isDisabled(),true)})
    await expect(button).toBeEnabled({timeout:2000});assert.equal(writes,0)
    await expect(recoveryPage.getByRole('alert').filter({hasText:'未找到当前可见的原请求'})).toBeVisible()
   }finally{recoveryPage.off('request',record)}
  })
 }finally{await recoveryPage.close()}
 for(const width of [1440,390,320]){
  await page.setViewportSize({width,height:1000})
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false)
  await page.screenshot({path:h.evidence+'/onboarding-'+width+'.png',fullPage:true})
 }
 assert.deepEqual(failures,[],'onboarding review regressions')
}
