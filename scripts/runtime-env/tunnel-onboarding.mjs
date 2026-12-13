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
 let committed,original,posts=0
 await page.route(root+path,async route=>{
  if(route.request().method()!=='POST'){await route.continue();return}
  posts++;original=route.request().postDataJSON()
  const response=await route.fetch();assert.equal(response.status(),200)
  committed=(await response.json()).data
  await route.abort('failed')
 })
 try{
  await page.getByRole('button',{name:'保存接入配置',exact:true}).click()
  await page.getByRole('button',{name:'刷新权限',exact:true}).waitFor()
  assert.ok(committed?.setup?.id)
 }finally{await page.unroute(root+path)}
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
