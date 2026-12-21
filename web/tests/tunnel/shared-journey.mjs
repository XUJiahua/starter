import { configureTunnelPresentation } from '../../../scripts/runtime-env/tunnel-login.mjs'
import { enterLocalTunnelLogin, humanRequest } from '../../../scripts/runtime-env/tunnel-local.mjs'
import * as https from 'node:https'
import { chromium } from '@playwright/test'
import { strict as assert } from 'node:assert'
import { readFileSync, writeFileSync } from 'node:fs'

import { fileURLToPath } from 'node:url'
import { resolve } from 'node:path'

export async function sharedJourney(input, harness) {
let stage = 'browser'
let browser
const navigation=[]
try {
  if (!harness) browser = await chromium.launch({ args: [`--ignore-certificate-errors-spki-list=${input.pin}`] })
  const context = harness?.context ?? await browser.newContext()
  if (!harness) context.setDefaultTimeout(4500)
  await configureTunnelPresentation(context,{control:input.console})
  const control=harness?.page ?? await context.newPage()
  context.on('response',response=>{
    const u=new URL(response.url())
    if(u.origin===input.origin && ['/_starter/entry','/','/_starter/cancel-login'].includes(u.pathname)) {
      navigation.push({path:u.pathname,status:response.status()})
      if(navigation.length>32)navigation.shift()
    }
  })
  const origin=input.origin
  const fixture={c:{origins:{control:input.console},people:{alice:{username:input.username,password:input.password}}}}
  let foreign = false
  context.on('request', req => { if (![origin,input.console].includes(new URL(req.url()).origin)) foreign = true })
  stage='control-login'
  if (!harness) await enterLocalTunnelLogin(fixture,control,'alice')
  const launch=async (i,verify)=>{
    const d=input.deployments[i]
    stage='select-'+i
    await control.getByRole('combobox',{name:'当前空间',exact:true}).selectOption(d.tenant)
    if(verify){
      stage='verify-'+i
      const result=await humanRequest(control,'/api/starter/tenants/'+d.tenant+'/tunnel/agents/'+d.agent+'/verify','POST',{agentVersion:d.version,approvalVersion:0})
      assert.equal(result.status,200)
      assert.equal(result.body.data.state,'admitted')
    }
    stage='site-'+i
    await control.goto(input.console+'/#/starter/tunnel/sites/'+d.site+'?tenant='+d.tenant)
    const card=control.locator('.tunnel-card').filter({has:control.getByRole('heading',{name:input.names[i],exact:true})})
    const button=card.getByRole('button',{name:'打开应用',exact:true})
    await button.waitFor()
    stage='launch-'+i
    const [page]=await Promise.all([context.waitForEvent('page'),button.click()])
    await page.waitForURL(u=>u.origin===origin&&u.pathname==='/')
    assert.equal(await page.title(),input.names[i]+' · '+d.tenant+' · 事项')
    return page
  }
  const pages=[]
  for (const i of [0,1]) {
    const p=await launch(i,true)
    pages.push(p)
  }
  const [a,b]=pages
  stage='local-relay'
  // Stop at both real 303s, then visit the two callbacks in reverse.
  // Keep all capability-bearing URLs inside this process.
  const callbacks=await Promise.all(pages.map(async(p,i)=>{
    await p.getByLabel('演示口令').fill(input.passwords[i])
    const [response]=await Promise.all([
      p.waitForResponse(r=>new URL(r.url()).pathname==='/relay'),
      p.evaluate(async()=>{
        const form=document.querySelector('form')
        await fetch(form.action,{method:'POST',body:new URLSearchParams(new FormData(form)),redirect:'manual'})
      })
    ])
    assert.equal(response.status(),303)
    const callback=new URL(await response.headerValue('location'),origin)
    assert.equal(callback.origin,origin)
    assert.equal(callback.pathname,'/callback')
    return callback
  }))
  const wrong=new URL(callbacks[0])
  wrong.searchParams.set('state',callbacks[1].searchParams.get('state'))
  const callbackStatus=url=>a.evaluate(async url=>{
    const response=await fetch(url,{redirect:'error',cache:'no-store'})
    await response.body?.cancel()
    return response.status
  },url.href)
  stage='wrong-state'
  assert.equal(await callbackStatus(wrong),403)
  for(const i of [1,0]){
    stage='callback-'+i
    await pages[i].goto(callbacks[i].href)
    await pages[i].getByText(input.names[i]+' · 核对接入').waitFor()
    assert.equal(await callbackStatus(callbacks[i]),403)
  }
  const add = async (p,title) => {
    await p.getByLabel('事项名称').fill(title)
    await p.getByRole('button',{name:'新增事项'}).click()
    await p.getByText(title,{exact:true}).waitFor()
  }
  stage='cross-write'
  await add(a,'甲的交付')
  await add(b,'乙的交付')
  await a.getByRole('button',{name:'完成',exact:true}).first().click()
  await a.getByText('#1 · 已完成').waitFor()
  await b.reload()
  await b.getByText('#1 · 待处理').waitFor()
  assert.equal(await b.getByText('甲的交付').count(),0)
  const pageCookies=await context.cookies(origin)
  assert.equal(pageCookies.filter(c=>c.name==='__Host-starter_gateway').length,1)
  assert.equal(pageCookies.filter(c=>c.name.startsWith('__Host-starter_page_')).length,2)
  assert.ok(pageCookies.every(c=>c.name==='__Host-starter_gateway'||c.name.startsWith('__Host-starter_page_')))
  assert.ok(pageCookies.every(c=>c.httpOnly&&c.secure&&c.sameSite==='Lax'))
  stage='target-authorization'
  const submit=async(p,path,fields,csrf)=>p.evaluate(async({path,fields,csrf})=>{
    const url=new URL(location.href)
    url.pathname=path
    const body=new URLSearchParams({...fields,csrf:csrf||document.querySelector('[name=csrf]').value})
    return (await fetch(url,{method:'POST',body,redirect:'error'})).status
  },{path,fields,csrf})
  const bCSRF=await b.locator('[name=csrf]').first().inputValue()
  assert.equal(await submit(a,'/issues',{title:'不应新增'},bCSRF),403)
  assert.equal(await submit(a,'/delete',{id:'1',version:'1'}),409)
  const reader=await launch(0,false)
  stage='reader-target-login'
  await reader.getByLabel('演示口令').fill('incorrect-fixture')
  await reader.getByRole('button',{name:'登录',exact:true}).click()
  await reader.getByRole('heading',{name:'操作未完成'}).waitFor()
  await reader.getByRole('link',{name:'返回事项应用'}).click()
  await reader.getByLabel('演示口令').fill(input.readers[0])
  await reader.getByRole('button',{name:'登录',exact:true}).click()
  await reader.getByText('只读访问').waitFor()
  assert.equal(await submit(reader,'/issues',{title:'只读写入'}),403)
  await reader.getByRole('button',{name:'退出应用'}).click()
  await reader.getByText(/已退出/).waitFor()
  await reader.close()
  stage='independent-browser-page-proof'
  const isolated=await (browser??harness.browser).newContext()
  try{
    const d=input.deployments[0]
    const fresh=await humanRequest(control,'/api/starter/tenants/'+d.tenant+'/tunnel/applications/'+d.application+'/launch','POST',{version:d.applicationVersion})
    assert.equal(fresh.status,200)
    const separate=await isolated.newPage()
    await separate.goto(fresh.body.data.entryURL)
    await separate.getByLabel('演示口令').waitFor()
    assert.equal((await separate.goto(a.url())).status(),401)
    await separate.goto(origin)
    assert.equal(await separate.getByRole('link',{name:'甲站 · alpha'}).count(),1)
    await separate.getByRole('link',{name:'甲站 · alpha'}).click()
    await separate.getByLabel('演示口令').waitFor()
    await separate.getByRole('button',{name:'取消登录',exact:true}).click()
    if(input.cancelAuditFailure){
      await separate.getByRole('heading',{name:'请确认取消结果',exact:true}).waitFor()
      await separate.getByRole('button',{name:'重试确认取消',exact:true}).click()
    }
    await separate.getByRole('heading',{name:'已取消登录',exact:true}).waitFor()
  }finally{await isolated.close()}
  stage='explicit-cancel-abandoned-callback'
  const abandoned=await launch(0,false)
  await abandoned.getByLabel('演示口令').fill(input.passwords[0])
  const [pending]=await Promise.all([
    abandoned.waitForResponse(r=>new URL(r.url()).pathname==='/relay'),
    abandoned.evaluate(async()=>{const f=document.querySelector('form');await fetch(f.action,{method:'POST',body:new URLSearchParams(new FormData(f)),redirect:'manual'})})
  ])
  assert.equal(pending.status(),303)
  const abandonedCallback=new URL(await pending.headerValue('location'),origin)
  await abandoned.getByRole('button',{name:'取消登录',exact:true}).click()
  await abandoned.getByRole('heading',{name:'已取消登录',exact:true}).waitFor()
  if(input.evidence)await abandoned.screenshot({path:input.evidence+'/cancelled-login.png'})
  assert.equal((await abandoned.goto(abandonedCallback.href)).status(),401)
  await abandoned.close()
  await b.reload()
  await b.getByText('乙的交付',{exact:true}).waitFor()
  stage='negative binding'
  const denied=await context.newPage()
  await denied.setExtraHTTPHeaders({'X-Test-Rejected':'1'})
  const current=new URL(a.url())
  const other=new URL(b.url())
  for (const [key,value] of [['ctx',other.searchParams.get('ctx')],['deployment',other.searchParams.get('deployment')],['ctx',null],['ctx','invalid']]) {
    const candidate=new URL(current)
    if(value===null) candidate.searchParams.delete(key)
    else candidate.searchParams.set(key,value)
    assert.equal((await denied.goto(candidate.href)).status(),401)
  }
  for(const suffix of ['&extra=1','&ctx='+current.searchParams.get('ctx'),'&deployment='+current.searchParams.get('deployment')]){
    assert.equal((await denied.goto(current.href+suffix)).status(),401)
  }
  for(const path of ['/api/issues','/events','/download','/callback','/unknown'+current.search]){
    assert.equal((await denied.goto(origin+path)).status(),401)
  }
  stage='copy'
  const copy=await context.newPage()
  await copy.goto(a.url())
  await copy.getByText('甲的交付',{exact:true}).waitFor()
  for (const width of [320,390,1440]) {
    await copy.setViewportSize({width,height:850})
    assert.ok(await copy.evaluate(()=>document.documentElement.scrollWidth<=innerWidth))
    if(input.evidence)await copy.screenshot({path:input.evidence+'/issues-'+width+'.png'})
  }
  stage='check-connection'
  await copy.getByRole('button',{name:'检查实时连接'}).click()
  await copy.getByText(input.names[0]+'连接正常，共 2 项。',{exact:true}).waitFor()
  stage='delete'
  await a.getByRole('button',{name:'删除'}).last().click()
  await a.getByText('甲的交付',{exact:true}).waitFor({state:'detached'})
  await copy.getByRole('button',{name:'删除'}).last().click()
  await copy.getByText(/事项已更新或删除/).waitFor()
  await copy.getByRole('link',{name:'返回事项应用'}).click()
  assert.equal(await copy.getByText('甲的交付',{exact:true}).count(),0)
  await a.reload()
  assert.equal(await a.getByText('甲的交付',{exact:true}).count(),0)
  await b.reload()
  await b.getByText('乙的交付',{exact:true}).waitFor()
  await add(a,'甲的交付')
  stage='chooser'
  const selection=await context.newPage()
  await selection.goto(origin)
  if(input.evidence)await selection.screenshot({path:input.evidence+'/chooser.png'})
  selection.setDefaultTimeout(8000)
  await selection.getByRole('link',{name:'甲站 · alpha'}).focus()
  await selection.keyboard.press('Enter')
  await selection.getByText('甲的交付',{exact:true}).waitFor()
  // CDP can restore a document from history without a new load event.
  // Require the actual history entry and its visible UI in both directions.
  stage='history-back'
  const opened=selection.url()
  assert.ok(opened===a.url())
  await selection.evaluate(()=>history.back())
  await selection.getByRole('link',{name:'乙站 · beta'}).waitFor({timeout:5000})
  assert.equal(selection.url(),origin+'/')
  stage='history-forward'
  await selection.evaluate(()=>history.forward())
  await selection.getByText('甲的交付',{exact:true}).waitFor({timeout:5000})
  assert.ok(selection.url()===opened)
  stage='attachment-control'
  await selection.getByText('共享附件').click()
  await selection.locator('input[type=file]').setInputFiles({name:'a.bin',mimeType:'application/octet-stream',buffer:Buffer.from('alpha')})
  await selection.getByRole('button',{name:'上传并替换'}).click()
  await selection.getByText('上传完成，共 5 字节。').waitFor()
  await selection.close()
  stage='streams'
  await harness?.checkpoint('shared live WS and SSE')
  const second=await context.newPage()
  await second.goto(b.url())
  const attachStreams=async (p,index)=>{
    await p.evaluate(() => {
      const links=document.querySelector('details').dataset
      const socketURL=new URL(links.ws,location.origin)
      socketURL.protocol='wss:'
      const socket=new WebSocket(socketURL)
      const events=new EventSource(links.events)
      window.proof={socket,events,received:0}
      socket.onopen=()=>socket.send('确认')
      socket.onmessage=event=>{window.proof.answer=event.data;window.proof.echoes=(window.proof.echoes||0)+1}
      const timer=setInterval(()=>{if(socket.readyState===1)socket.send('确认')},1000)
      socket.onclose=()=>clearInterval(timer)
      events.onmessage=event=>{window.proof.caption=event.data;window.proof.received++}
      events.onerror=()=>events.close()
    })
    await p.waitForFunction(name=>window.proof.caption===name&&window.proof.answer===name+' · 确认',input.names[index],{timeout:8000})
  }
  await attachStreams(copy,0)
  await attachStreams(second,1)
  if (!harness) {
    stage='shared-capacity'
    // Chromium limits HTTP/1.1 connections per origin. Keep the genuine
    // browser WS/SSE consumers active and use independent TLS sockets to
    // measure contention for the same exact URL, cookie and certificate.
    const browserCookies=await context.cookies(origin)
    const api=p=>new URL('/api/issues'+new URL(p.url()).search,origin)
    const options={ca:input.ca,agent:false,headers:{Cookie:browserCookies.map(c=>c.name+'='+c.value).join('; ')}}
    const probe=p=>new Promise((resolve,reject)=>{
      const start=performance.now()
      const request=https.get(api(p),{...options,signal:AbortSignal.timeout(5000)},res=>{
        res.resume()
        res.on('error',reject)
        res.on('end',()=>resolve({status:res.statusCode,ms:performance.now()-start,stage:res.headers['x-starter-tunnel-stage']}))
      })
      request.on('error',reject)
    })
    const occupy=async p=>{
      await p.evaluate(async()=>{
        const u=new URL(document.querySelector('details').dataset.ws,location.origin)
        u.protocol='wss:'
        window.held=[]
        for(let i=0;i<6;i++){
          const ws=new WebSocket(u)
          window.held.push(ws)
          await new Promise((resolve,reject)=>{
            ws.onopen=()=>ws.send('容量')
            ws.onmessage=event=>event.data.endsWith(' · 容量')?resolve():reject(new Error('echo'))
            ws.onerror=()=>reject(new Error('open'))
          })
        }
      })
    }
    await occupy(copy)
    const [fullA,freeB]=await Promise.all([probe(a),probe(b)])
    stage=fullA.stage==='edge_admission'?'edge-admission':'unexpected-admission'
    assert.equal(fullA.status,429)
    assert.equal(fullA.stage,'edge_admission')
    assert.ok(fullA.ms>=1800 && fullA.ms<3500)
    assert.equal(freeB.status,200)
    await occupy(second)
    stage='global-admission'
    const waiting=await Promise.all(Array.from({length:17},(_,i)=>probe(pages[i%2])))
    assert.ok(waiting.every(r=>r.status===429 && r.stage==='global_admission' && r.ms<3500))
    assert.equal(waiting.filter(r=>r.ms>=1800).length,16)
    assert.equal(waiting.filter(r=>r.ms<1000).length,1)
    for(const p of [copy,second]){
      await p.evaluate(()=>window.held.forEach(ws=>ws.close()))
      await p.waitForFunction(()=>window.held.every(ws=>ws.readyState===3))
    }
    assert.equal((await probe(a)).status,200)
    stage='slow-upload'
    const uploadURL=new URL('/upload'+new URL(a.url()).search,origin)
    const csrf=await a.locator('[name=csrf]').first().inputValue()
    const headers={...options.headers,Origin:origin,'X-Issues-CSRF':csrf}
    const over=await new Promise((resolve,reject)=>{
      const req=https.request(uploadURL,{...options,method:'POST',headers:{...headers,'Content-Length':32*1024*1024+1},signal:AbortSignal.timeout(5000)},res=>{
        res.resume()
        resolve(res.statusCode)
      })
      req.on('error',reject)
      req.flushHeaders()
    })
    assert.equal(over,413)
    const slow=https.request(uploadURL,{...options,method:'POST',headers:{...headers,Expect:'100-continue','Content-Length':32*1024*1024},signal:AbortSignal.timeout(8000)})
    try{
      await new Promise((resolve,reject)=>{
        slow.once('error',reject)
        slow.once('continue',resolve)
        slow.flushHeaders()
      })
      slow.write(Buffer.from('partial'))
      assert.equal((await probe(b)).status,200)
      await second.waitForFunction(n=>window.proof.received>n,await second.evaluate(()=>window.proof.received))
    }finally{
      const closed=new Promise(resolve=>slow.once('close',resolve))
      slow.destroy()
      await closed
    }
  }
  stage='transfer'
  const transfer=async(p,index)=> {
    const proof=await p.evaluate(async marker=>{
      const links=document.querySelector('details').dataset
      const data=new Uint8Array(1048576+marker).fill(marker)
      const digest=async bytes=>Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',bytes)),v=>v.toString(16).padStart(2,'0')).join('')
      const upload=await fetch(links.upload,{method:'POST',headers:{'X-Issues-CSRF':document.querySelector('[name=csrf]').value},body:data})
      const receipt=await upload.json()
      const download=await fetch(document.querySelector('details a').href)
      const bytes=await download.arrayBuffer()
      const hash=await digest(data)
      return {caption:receipt.deployment,match:receipt.bytes===data.length&&receipt.sha256===hash&&download.headers.get('X-Issues-SHA256')===hash&&await digest(bytes)===hash}
    },index+1)
    assert.equal(proof.caption,input.names[index])
    assert.equal(proof.match,true)
  }
  await Promise.all([transfer(a,0),transfer(b,1)])
  if(harness){
    stage='managed-capacity'
    const {sharedCapacity}=await import('../../../scripts/runtime-env/tunnel-capacity.mjs')
    await sharedCapacity(harness,a,b,[copy,second])
    stage='agent-reconnect'
    const {restart}=await import('../../../scripts/runtime-env/tunnel-reconnect.mjs')
    const began=Date.now()
    await restart(harness,'agent-a')
    await copy.waitForFunction(()=>window.proof.socket.readyState===3&&window.proof.events.readyState===2,null,{timeout:10000})
    assert.ok(Date.now()-began<=10000)
    await add(b,'甲站断线后乙仍可写')
    const statusPath='/api/starter/tenants/alpha/tunnel/agents/'+input.deployments[0].agent+'/status'
    const deadline=Date.now()+10000
    for(;;){
      const result=await humanRequest(control,statusPath)
      assert.equal(result.status,200)
      if(result.body.data.state==='admitted')break
      if(Date.now()>deadline)throw new Error('reconnection deadline')
      await control.waitForTimeout(200)
    }
    await copy.reload()
    await copy.getByText('甲的交付',{exact:true}).waitFor()
    await attachStreams(copy,0)
  }
  stage='logout'
  const began=Date.now()
  await a.getByRole('button',{name:'退出应用'}).click()
  await a.getByText(/已退出/).waitFor()
  await copy.waitForFunction(()=>window.proof.socket.readyState===3&&window.proof.events.readyState===2,null,{timeout:10000})
  assert.ok(Date.now()-began<=10000)
  const count=await second.evaluate(()=>window.proof.received)
  await second.waitForFunction(n=>window.proof.received>n&&window.proof.socket.readyState===1,count)
  assert.equal((await copy.reload()).status(),401)
  await add(b,'退出后仍可写')
  const reopened=await launch(0,false)
  await reopened.getByLabel('演示口令').fill(input.passwords[0])
  await reopened.getByRole('button',{name:'登录',exact:true}).click()
  await reopened.getByText('甲的交付',{exact:true}).waitFor()
  await attachStreams(reopened,0)
  stage='withdrawal'
  const agent=input.deployments[0]
  const path='/api/starter/tenants/alpha/tunnel/agents/'+agent.agent
  const start=Date.now()
  const withdrawn=await humanRequest(control,path+'/unapprove','POST',{version:1})
  assert.equal(withdrawn.status,200)
  await reopened.waitForFunction(()=>window.proof.socket.readyState===3&&window.proof.events.readyState===2,null,{timeout:10000})
  assert.ok(Date.now()-start<=10000)
  stage='reapproval'
  const fresh=await humanRequest(control,path+'/verify','POST',{agentVersion:agent.version,approvalVersion:2})
  assert.equal(fresh.status,200)
  assert.equal(fresh.body.data.state,'admitted')
  assert.equal((await denied.goto(reopened.url())).status(),401)
  await add(b,'撤销甲后乙仍可写')
  stage='other-session'
  const old=b.url()
  await enterLocalTunnelLogin(fixture,control,'alice')
  const another=await launch(0,false)
  await another.getByLabel('演示口令').waitFor()
  await b.setExtraHTTPHeaders({'X-Test-Rejected':'1'})
  assert.equal((await b.goto(old)).status(),401)
  stage='source-logout'
  const anotherB=await launch(1,false)
  const end=await humanRequest(control,'/api/starter/auth/logout','POST')
  assert.equal(end.status,200)
  for(const active of [another,anotherB])assert.equal((await denied.goto(active.url())).status(),401)
  const last=await second.evaluate(()=>window.proof.received)
  await second.waitForFunction(n=>window.proof.received>n&&window.proof.socket.readyState===1,last)
  if(harness){
    stage='disabled-account'
    const {administrator,disableAccount}=await import('../../../scripts/runtime-env/tunnel-revocation.mjs')
    const admin=await administrator(harness,'operator')
    try{
      const start=Date.now()
      await disableAccount(harness,admin)
      await second.waitForFunction(()=>window.proof.socket.readyState===3&&window.proof.events.readyState===2,null,{timeout:10000})
      assert.ok(Date.now()-start<=10000)
    }finally{await admin.context.close()}
  }
  assert.equal(foreign,false)
} catch (error) {
  if(input.evidence)writeFileSync(input.evidence+'/finite-browser-result.json',JSON.stringify({stage,errorClass:error.name,operation:String(error.message).match(/^[A-Za-z.]+(?=:)/)?.[0]??null,networkCode:String(error.message).match(/(?:net::)?ERR_[A-Z0-9_]+/)?.[0]??null,navigation},{},2),{mode:0o600})
  const category=error instanceof assert.AssertionError?'assertion':error.name==='TimeoutError'?'timeout':'browser'
  const status=typeof error.actual==='number' && error.actual>=100 && error.actual<=599?error.actual:null
  throw new Error([stage,category,status].filter(Boolean).join(' '),{cause:error})
} finally {
  await browser?.close()
}
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    await sharedJourney(JSON.parse(readFileSync(0, 'utf8')))
  } catch (error) {
    console.error(error.message)
    process.exitCode=1
  }
}
