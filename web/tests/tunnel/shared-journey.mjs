import { chromium } from '@playwright/test'
import { strict as assert } from 'node:assert'
import { readFileSync } from 'node:fs'

const input = JSON.parse(readFileSync(0, 'utf8'))
let stage = 'browser'
let browser
try {
  browser = await chromium.launch({ args: [`--ignore-certificate-errors-spki-list=${input.pin}`] })
  const context = await browser.newContext()
  context.setDefaultTimeout(4500)
  const [a,b] = await Promise.all([context.newPage(),context.newPage()])
  const origin = new URL(input.urls[0]).origin
  let foreign = false
  context.on('request', req => { if (new URL(req.url()).origin !== origin) foreign = true })
  for (const [i,p] of [a,b].entries()) {
    stage = 'entry-'+i
    const response = await p.goto(input.urls[i])
    assert.equal(response.status(),200)
    assert.equal(await p.title(),input.names[i]+' · 事项')
    stage = 'login-'+i
    await p.getByLabel('演示口令').fill(input.passwords[i])
    await p.getByRole('button',{name:'登录'}).click()
    await p.getByText(input.names[i]+' · 核对接入').waitFor()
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
  assert.deepEqual((await context.cookies()).map(c=>c.name),['__Host-starter_gateway'])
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
  stage='copy'
  const copy=await context.newPage()
  await copy.goto(a.url())
  await copy.getByText('甲的交付',{exact:true}).waitFor()
  for (const width of [320,390,1440]) {
    await copy.setViewportSize({width,height:850})
    assert.ok(await copy.evaluate(()=>document.documentElement.scrollWidth<=innerWidth))
    if(input.evidence)await copy.screenshot({path:input.evidence+'/issues-'+width+'.png'})
  }
  stage='logout'
  await a.getByRole('button',{name:'退出应用'}).click()
  await a.getByText(/已退出/).waitFor()
  assert.equal((await copy.reload()).status(),401)
  await add(b,'退出后仍可写')
  stage='other-session'
  const old=b.url()
  await a.goto(input.urls[2])
  await a.getByLabel('演示口令').waitFor()
  await b.setExtraHTTPHeaders({'X-Test-Rejected':'1'})
  assert.equal((await b.goto(old)).status(),401)
  assert.equal(foreign,false)
} catch (error) {
  console.error(stage,error.name,typeof error.actual==='number'?error.actual:'')
  process.exitCode=1
} finally {
  await browser?.close()
}
