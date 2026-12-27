import {copyRegistration, registerAgent} from './tunnel-registration.mjs'
// The original local-core UI case now also exercises the real onboarding slice.
// No mock auth, new manager, fixture HTTP seed, or KC dependency.
import assert from 'node:assert/strict'
import {linuxTarget,native} from './platform.mjs'
import {humanRequest} from './tunnel-local.mjs'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {hash,write} from './core.mjs'
import {restart} from './tunnel-reconnect.mjs'
import {healthSequence} from './tunnel-health.mjs'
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
async function enterFromSite(h){
 const page=h.page
 await page.goto(h.c.origins.control+'/#/starter/tunnel/sites/'+h.sites.a.site.id+'?tenant=alpha')
 await page.getByRole('link',{name:'在此站点接入应用',exact:true}).click()
 await page.getByRole('heading',{name:'保存应用接入',exact:true}).waitFor()
 await page.getByText('复用已有设备：'+h.sites.a.agent.title,{exact:true}).waitFor()
}
async function editConfiguration(page){
 const drawer=page.getByRole('dialog',{name:'修改接入配置',exact:true})
 // A closing animation may remain visible. Click the real trigger instead of
 // mistaking that outgoing DOM for an open editor.
 await page.getByRole('button',{name:'修改配置',exact:true}).click()
 await drawer.getByRole('textbox',{name:'应用名称（必填）',exact:true}).waitFor()
 return drawer
}
export async function onboarding(h,expect){
 const page=h.page,root=h.c.origins.control,path='/api/starter/tenants/alpha/tunnel/setups'
 h.onboardingFingerprint=(await humanRequest(page,'/api/starter/capabilities')).body.data.fingerprint
 const failures=[]
 const check=async(name,work)=>{
  try{await work();h.steps.push({step:name,passed:true})}
  catch(error){failures.push({name,message:error.message});h.steps.push({step:name,passed:false,diagnostic:error.message.slice(0,300)})}
 }
 await enterFromSite(h)
 await page.getByRole('combobox',{name:'接入位置',exact:true}).selectOption('')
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
 await page.getByText('复用已有设备：'+h.sites.a.agent.title,{exact:true}).waitFor()
 await page.getByRole('combobox',{name:'接入位置',exact:true}).selectOption('')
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
 await editConfiguration(page)
 assert.equal(await page.getByRole('textbox',{name:'应用名称（必填）',exact:true}).inputValue(),'接入保存恢复事项')
 await page.getByRole('button',{name:'取消',exact:true}).click()
 await page.reload();await page.getByRole('heading',{name:'接入配置已保存',exact:true}).waitFor()
 await editConfiguration(page)
 await page.getByRole('textbox',{name:'应用名称（必填）',exact:true}).fill('接入事项修改后')
 await page.getByRole('textbox',{name:'内网应用地址（必填）',exact:true}).fill('https://edited.example:8443')
 await page.getByRole('button',{name:'保存应用修改',exact:true}).click()
 await page.getByText('配置已保存。',{exact:true}).waitFor()
 await page.reload();await page.getByRole('heading',{name:'接入配置已保存',exact:true}).waitFor()
 await editConfiguration(page)
 assert.equal(await page.getByRole('textbox',{name:'内网应用地址（必填）',exact:true}).inputValue(),'https://edited.example:8443')
 await page.getByRole('button',{name:'取消',exact:true}).click()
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
  await editConfiguration(page)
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
  // Browser Back is reachable while a modal editor owns focus; a background
  // link is intentionally inert. The existing route dirty guard must still win.
  await page.goBack()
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
  await editConfiguration(page)
  const button=page.getByRole('button',{name:'保存应用修改',exact:true});let writes=0
  const record=r=>{if(r.method()==='PATCH'&&new URL(r.url()).pathname===path+'/'+committed.setup.id)writes++};page.on('request',record)
  await page.getByRole('textbox',{name:'应用名称（必填）',exact:true}).fill('后台刷新期间保存')
  try{
   await heldResponse(h,'PATCH',path+'/'+committed.setup.id,()=>button.click(),async()=>{await backgroundRefresh(h,expect);assert.equal(await button.isDisabled(),true)})
   await expect(page.getByRole('dialog',{name:'修改接入配置',exact:true})).toBeHidden({timeout:2000});await expect(page.getByRole('button',{name:'修改配置',exact:true})).toBeEnabled();assert.equal(writes,1)
   const found=await humanRequest(page,path+'/'+committed.setup.id)
   assert.equal(found.body.data.application.title,'后台刷新期间保存')
   await expect(page.getByText('配置已保存。',{exact:true})).toBeVisible()
  }finally{page.off('request',record)}
 })
 await reloadPage(page)
 await check('onboarding committed edit lost during refresh remains unknown until explicit read, with one mutation',async()=>{
  await editConfiguration(page)
  const button=page.getByRole('button',{name:'保存应用修改',exact:true});let writes=0
  const record=r=>{if(r.method()==='PATCH'&&new URL(r.url()).pathname===path+'/'+committed.setup.id)writes++};page.on('request',record)
  await page.getByRole('textbox',{name:'应用名称（必填）',exact:true}).fill('已提交但响应未知')
  try{
   await heldResponse(h,'PATCH',path+'/'+committed.setup.id,()=>button.click(),async()=>{await backgroundRefresh(h,expect);assert.equal(await button.isDisabled(),true)},true)
   await expect(page.getByText('保存结果尚不明确。先重新读取当前版本核对，不会再次提交原修改。',{exact:true})).toBeVisible()
   await backgroundRefresh(h,expect,()=>page.getByRole('dialog',{name:'修改接入配置',exact:true}).getByRole('button',{name:'刷新权限',exact:true}).click())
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
  const requestDisclosure=recoveryPage.locator('.tunnel-request > summary')
  await requestDisclosure.focus();await recoveryPage.keyboard.press('Enter')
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
 await continueAgentSetup(h,expect,committed.setup.id)
 const reviewPage=h.page
 for(const width of [1440,390,320]){
  await reviewPage.setViewportSize({width,height:1000})
  await reviewPage.bringToFront()
  assert.equal(await reviewPage.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false)
  await reviewPage.screenshot({path:h.evidence+'/onboarding-'+width+'.png',fullPage:true})
 }
 assert.deepEqual(failures,[],'onboarding review regressions')
}


// Extends the original UI case and its unchanged 180s budget, not its inventory.
// Native service installation is a separate runner requirement. Here the real
// standalone container retains the fixture's previously local-approved full ACL.
async function continueAgentSetup(h,expect,oldSetup){
 let page=h.page
 const root=h.c.origins.control,path='/api/starter/tenants/alpha/tunnel'
 const previous=await humanRequest(page,path+'/setups/'+oldSetup);assert.equal(previous.status,200)
 assert.equal((await humanRequest(page,path+'/applications/'+previous.body.data.application.id,'DELETE',{version:previous.body.data.application.version})).status,200)
 await page.goto('about:blank');await enterFromSite(h)
 await page.getByRole('heading',{name:'保存应用接入',exact:true}).waitFor()
 await page.getByRole('textbox',{name:'应用名称（必填）',exact:true}).fill('P2 真实下载注册准入')
 await page.getByRole('textbox',{name:'内网应用地址（必填）',exact:true}).fill('http://echo-a.internal:8081')
 await page.getByRole('combobox',{name:'已批准业务入口（必填）',exact:true}).selectOption(h.c.onboardingEntry.id)
 await page.getByRole('combobox',{name:'接入位置',exact:true}).selectOption(h.sites.a.site.id)
 await page.getByText('复用已有设备：'+h.sites.a.agent.title,{exact:true}).waitFor()
 const saving=page.waitForResponse(r=>new URL(r.url()).pathname===path+'/setups'&&r.request().method()==='POST')
 await page.getByRole('button',{name:'保存接入配置',exact:true}).click()
 const saved=await (await saving).json();assert.equal(saved.code,0)
 await page.getByRole('heading',{name:'接入配置已保存',exact:true}).waitFor()
 await prepareHandoffPersonas(h)
 // The installer is a separate operator, not the browser target/context used
 // by the completed response-loss/fence injections above. Keep the original
 // login, permissions, download/SHA assertions and finite budgets unchanged.
 h.controllerObserver.close()
 await h.context.close()
 await h.openController()
 page=h.page
 await h.login('preparer');await page.goto(root+'/#/starter/tunnel/onboarding?tenant=alpha&setup='+saved.data.setup.id)
 await page.getByRole('heading',{name:'接入配置已保存',exact:true}).waitFor()
 const section=page.locator('.tunnel-onboarding-steps'),state=join(h.d.root,'private/tunnel-data/agent-a')
 await section.getByText(/^部署信息 ·/).click()
 const fingerprint=section.locator('.tunnel-deployment .entity-id').filter({hasText:h.d.build.manifest.files.starteredge.slice(0,8)})
 await fingerprint.locator('summary').click()
 await section.getByText(h.d.build.manifest.files.starteredge,{exact:true}).waitFor()
 await page.getByRole('button',{name:'查看安装步骤',exact:true}).click()
 assert.equal(h.d.build.manifest.target,linuxTarget)
 await section.getByText('安装目标为 Linux/'+native.arch+'，请先确认 Agent 主机架构与此构建一致。',{exact:true}).waitFor()
 const commands=await section.locator('.tunnel-install code').textContent()
 let last=-1
 for(const part of ['set -eu','test "$(uname -sm)" = "Linux '+native.machine+'"','test "$(dpkg --print-architecture)" = "'+native.arch+'"',h.d.build.manifest.files.starteredge,'sha256sum --check -','sudo ./starteredge service-install -instance '+h.sites.a.agent.id]){
  const at=commands.indexOf(part);assert.ok(at>last,'ordered local Agent installation guard: '+part);last=at
 }
 let pending=page.waitForEvent('download');await section.getByRole('button',{name:'下载并校验 Agent',exact:true}).click()
 const binary=join(state,'wizard-approved-starteredge');await (await pending).saveAs(binary)
 assert.equal(hash(await fs.readFile(binary)),h.d.build.manifest.files.starteredge);await fs.unlink(binary)
 await section.getByText('浏览器已核对下载字节与本构建 SHA256；请在 Agent 主机继续校验并安装。',{exact:true}).waitFor()
 // Inspect the actual command before any enrollment material is issued.
 const install=section.locator('.tunnel-install')
 await install.locator('summary').click()
 await expect(install.getByRole('button',{name:'复制安装命令',exact:true})).toBeEnabled()
 await install.screenshot({path:join(h.evidence,'agent-install.png')})
 await install.locator('summary').click()
 const approved=h.d.tunnel.networks.find(r=>r.key==='edge-a').subnet
 await section.getByLabel('允许 Agent 访问的内网地址（必填）',{exact:true}).fill(approved)
 await section.getByLabel('我会在 Agent 主机核对并明确批准这份规则，不扩大其他规则',{exact:true}).check()
 pending=page.waitForEvent('download');await section.getByRole('button',{name:'下载非秘密配置',exact:true}).click()
 const configFile=join(state,'wizard-config.json');await (await pending).saveAs(configFile)
 const config=JSON.parse(await fs.readFile(configFile,'utf8'));assert.equal(config.rules[0].cidr,approved);assert.equal(config.rules[0].host,'echo-a.internal');assert.deepEqual(config.rules[0].ports,[8081]);await fs.unlink(configFile)
 // The operator fixture already prepared this same target in /fixture/edge.json.
 // Confirm that exact full ACL, not merely the downloaded single-target sample.
 const ref=h.d.tunnel.containers.find(r=>r.key==='agent-a')
 const local=JSON.parse(await h.resources.exec(ref,['/release/starteredge','diagnose','-config','/fixture/edge.json','-target','http://echo-a.internal:8081']))
 assert.equal(local.reachable,true)
 await section.getByRole('button',{name:'下一步：注册与上线',exact:true}).click()
 assert.equal(await section.getByRole('button',{name:/^(生成注册码|轮换注册)$/}).count(),0)
 const agentRecord=await humanRequest(page,path+'/agents/'+h.sites.a.agent.id);assert.equal(agentRecord.status,200)
 assert.equal((await humanRequest(page,path+'/agents/'+h.sites.a.agent.id+'/rotate','POST',{version:agentRecord.body.data.version})).status,403)
 await h.login('registrar');await page.goto(root+'/#/starter/tunnel/onboarding?tenant=alpha&setup='+saved.data.setup.id)
 await page.getByRole('heading',{name:'接入配置已保存',exact:true}).waitFor()
 assert.equal(await section.getByRole('button',{name:'下载并校验 Agent',exact:true}).count(),0)
 assert.equal((await humanRequest(page,path+'/agents/'+h.sites.a.agent.id+'/artifact')).status,403)
 await page.getByRole('button',{name:'查看安装步骤',exact:true}).click()
 await section.getByRole('button',{name:'下一步：注册与上线',exact:true}).click()
 const issue=section.getByRole('button',{name:/^(生成注册码|轮换注册)$/})
 assert.equal(await issue.isDisabled(),true)
 await section.getByRole('button',{name:'返回下载与本机准备',exact:true}).click()
 const confirmation=section.getByLabel('我已核对本人或有权同事完成本机下载校验、CA、ACL 与运行准备',{exact:true})
 assert.equal(await confirmation.isChecked(),false);await confirmation.check()
 await section.getByRole('button',{name:'下一步：注册与上线',exact:true}).click()
 await expect(section.getByRole('heading',{name:'注册与上线',exact:true})).toBeFocused()
 // Inspect both languages at the real handoff. Capture only the empty step,
 // before a code exists, and exercise the actual narrow-screen keyboard flow.
 const viewport=page.viewportSize()
 const switchLanguage=async locale=>{
  await page.locator('.account-trigger').click()
  await page.locator('.starter-language select').selectOption(locale)
  await page.keyboard.press('Escape')
  await expect(page.locator('html')).toHaveAttribute('lang',locale)
 }
 await switchLanguage('en-US')
 await page.setViewportSize({width:390,height:844})
 const registrationStep=section.getByRole('region',{name:'Application setup wizard',exact:true})
 await expect(registrationStep.getByRole('heading',{name:'Register and connect',exact:true})).toBeVisible()
 await expect(registrationStep.getByRole('button',{name:'Check registration',exact:true})).toBeEnabled()
 await expect(section.locator('dialog.tunnel-material[open]')).toHaveCount(0)
 assert.ok(await registrationStep.evaluate(node=>node.scrollWidth<=node.clientWidth+1))
 await registrationStep.screenshot({path:join(h.evidence,'registration-step-english-390.png')})
 const rotate=page.waitForResponse(r=>new URL(r.url()).pathname===path+'/agents/'+h.sites.a.agent.id+'/rotate'&&r.request().method()==='POST')
 await registrationStep.getByRole('button',{name:'Rotate credential',exact:true}).press('Enter')
 await page.locator('.el-message-box').getByRole('button',{name:'Confirm',exact:true}).click()
 assert.equal((await rotate).status(),200)
 const material=await copyRegistration(h,h.sites.a.agent.id,h.sites.a.site.id,'en-US')
 await page.setViewportSize(viewport)
 await switchLanguage('zh-CN')
 const old=join(state,'credential.json'),oldCredential=JSON.parse(await fs.readFile(old,'utf8'))
 assert.ok(material.generation>oldCredential.generation)
 await restart(h,'agent-a',()=>registerAgent(h,ref,h.sites.a.agent.id,material.code))
 await section.getByRole('button',{name:'核对注册记录',exact:true}).click()
 await section.getByText(/注册记录：服务器注册已完成/).waitFor()
 const deadline=Date.now()+10000
 for(;;){
  await section.getByRole('button',{name:'刷新接入状态',exact:true}).click()
  const current=await humanRequest(page,path+'/agents/'+h.sites.a.agent.id+'/status');assert.equal(current.status,200)
  if(current.body.data.online)break
  if(Date.now()>=deadline)assert.fail('wizard real compatible agent did not connect')
 }
 await section.getByRole('button',{name:'下一步：指定验证',exact:true}).click()
 assert.equal(await section.getByRole('button',{name:'指定验证并准入',exact:true}).count(),0)
 assert.equal(await section.getByRole('button',{name:'打开应用',exact:true}).count(),0)
 await h.login('alice');await page.goto(root+'/#/starter/tunnel/onboarding?tenant=alpha&setup='+saved.data.setup.id)
 await page.getByRole('heading',{name:'接入配置已保存',exact:true}).waitFor()
 await section.getByRole('button',{name:'查看安装步骤',exact:true}).click()
 await section.getByRole('button',{name:'3. 指定验证与访问',exact:true}).click()
 const verify=page.waitForResponse(r=>new URL(r.url()).pathname===path+'/agents/'+h.sites.a.agent.id+'/verify'&&r.request().method()==='POST')
 await section.getByRole('button',{name:'指定验证并准入',exact:true}).click()
 const result=await verify;assert.equal(result.status(),200);assert.equal((await result.json()).data.state,'admitted')
 await section.getByText(/当前连接已验证/).waitFor()
 const wizard=section.getByRole('region',{name:'应用接入向导',exact:true})
 await wizard.getByRole('button',{name:'查看分层诊断',exact:true}).click()
 await wizard.getByText('诊断详情与标识',{exact:true}).click()
 await wizard.getByText(/诊断：target_reachable/).waitFor()
 // A is healthy, but a different enabled app B is now outside the Agent's
 // locally approved port. The complete-set result must point at B, never A.
 const waitForScope=async()=>expect.poll(async()=>{
  const r=await humanRequest(page,path+'/agents/'+h.sites.a.agent.id+'/status')
  return r.status===200 && r.body.data.online && r.body.data.state==='pending'
 },{timeout:10000}).toBe(true)
 const broken=h.sites.a.applications.find(app=>!app.transport)
 const existing=await humanRequest(page,path+'/applications/'+broken.id);assert.equal(existing.status,200)
 const input={title:existing.body.data.title,enabled:true,publicHost:existing.body.data.publicHost,targetURL:'http://app-a.internal:8081',version:existing.body.data.version}
 const changed=await humanRequest(page,path+'/applications/'+broken.id,'PATCH',input);assert.equal(changed.status,200)
 await waitForScope()
 await section.getByRole('button',{name:'刷新接入状态',exact:true}).click()
 let failure=page.waitForResponse(r=>new URL(r.url()).pathname===path+'/agents/'+h.sites.a.agent.id+'/verify'&&r.request().method()==='POST')
 await section.getByRole('button',{name:'指定验证并准入',exact:true}).click()
 const failed=await (await failure).json();assert.equal(failed.data.state,'pending');assert.equal(failed.data.failureApplicationId,broken.id)
 const failedIdentity=section.getByRole('group',{name:'失败应用',exact:true})
 // EntityId keeps the complete reference in its native closed disclosure.
 await failedIdentity.locator('summary').focus();await page.keyboard.press('Enter')
 await failedIdentity.getByText(broken.id,{exact:true}).waitFor()
 const diagnostic=page.waitForResponse(r=>new URL(r.url()).pathname===path+'/applications/'+broken.id+'/diagnostics')
 await section.getByRole('button',{name:'查看失败应用诊断',exact:true}).click()
 const diagnosed=(await (await diagnostic).json()).data
 assert.equal(diagnosed.scope,'approved-application');assert.equal(diagnosed.online,true)
 assert.equal(diagnosed.reachable,false);assert.equal(diagnosed.healthy,null);assert.equal(diagnosed.httpStatus,undefined)
 // Remote CONNECT is asynchronous. The fixed ACL rejection reaches HTTP
 // Write or Read; show that exact finite result, not a guessed TCP stage.
 assert.equal(diagnosed.stage,'target_http')
 assert.ok(['target_unreachable','target_http_unavailable'].includes(diagnosed.code))
 await wizard.getByText('诊断详情与标识',{exact:true}).click()
 await wizard.getByText(new RegExp('诊断：'+diagnosed.code+' / '+diagnosed.stage)).waitFor()
 // An explicitly authorized disable removes B from the complete enabled set.
 assert.equal((await humanRequest(page,path+'/applications/'+broken.id,'PATCH',{...input,enabled:false,version:changed.body.data.version})).status,200)
 await waitForScope()
 await section.getByRole('button',{name:'刷新接入状态',exact:true}).click()
 failure=page.waitForResponse(r=>new URL(r.url()).pathname===path+'/agents/'+h.sites.a.agent.id+'/verify'&&r.request().method()==='POST')
 await section.getByRole('button',{name:'指定验证并准入',exact:true}).click()
 assert.equal((await (await failure).json()).data.state,'admitted')
 await section.getByText(/当前连接已验证/).waitFor()

 pending=h.context.waitForEvent('page');await section.getByRole('button',{name:'打开应用',exact:true}).click()
 const target=await pending;h.owned.push(target);await target.waitForURL(h.c.origins.onboarding+'/**')
 await target.getByRole('heading',{name:'已访问内网示例应用',exact:true}).waitFor()
 const access=await target.evaluate(async()=>{const r=await fetch('/one-kib');return {status:r.status,edge:r.headers.get('x-tunnel-fixture-edge'),size:(await r.arrayBuffer()).byteLength}})
 assert.deepEqual(access,{status:200,edge:'a',size:1024})
 await section.getByRole('button',{name:'1. 下载与本机准备',exact:true}).click()
 await section.getByText('Ubuntu 24.04 / systemd 本机安装步骤',{exact:true}).click()
 h.steps.push({step:'P2 real wizard: approved immutable download SHA/local explicit ACL preparation, one-time UI material/private CLI registration, current connection admission, read-only diagnosis and actual gateway target access',passed:true,nativeSystemd:'not-exercised',handoff:'complementary actual preparer and registrar; no automatic permissions or confirmation',failedTarget:'other enabled app reference and explicit authorized disable before complete verification',generation:material.generation,binarySHA256:h.d.build.manifest.files.starteredge})
 await healthSequence(h,expect,saved.data)
}

// Delayed explicit private fixture governance for two finite local personas.
// Their password logins and all UI/API operations remain real canonical auth.
async function prepareHandoffPersonas(h){
 assert.equal(h.c.authentication,'local')
 const pg=h.d.tunnel.containers.find(ref=>ref.key==='pg-control')
 for(const name of ['preparer','registrar']){
  assert.equal(h.c.subjects.control[name],undefined)
  const result=JSON.parse(await h.resources.exec(pg,['/release/tunnel-fixture','-identity-stdin'],{environment:{STARTER_DATABASE_DSN:h.c.databases.control.ownerDSN,FIXTURE_OPERATOR_PASSWORD:h.c.fixtureOperators.control.password,FIXTURE_PERSONA_PASSWORD:h.c.people[name].password},input:JSON.stringify({mode:'identity',identity:{action:'local-persona',component:'control',name}})}))
  assert.match(result.subject,/^gva:[a-f0-9-]{36}$/);h.c.subjects.control[name]=result.subject
 }
 await write(join(h.d.root,'private/tunnel/config.json'),h.c)
}
