// Real Chromium and two owned loopback HTTP servers; no IdP/authentication claim.
import test from 'node:test'
import assert from 'node:assert/strict'
import http from 'node:http'
import {chromium} from '@playwright/test'
import {callbackBarrier} from '../../scripts/runtime-env/tunnel-shared-callback-barrier.mjs'
import {nativeBrowserProcessGone} from './native-browser-process.mjs'
import {identity} from '../../scripts/runtime-env/core.mjs'

test('native callback barrier captures a subsequent redirect before the target receives it',{timeout:30000},async t=>{
 let browserServer,browser,barrier,pid,callbackHits=0,businessOrigin,providerOrigin
 const business=http.createServer((request,response)=>{
  if(request.url.startsWith('/_starter/oidc/callback/site-a?')){callbackHits++;response.end('owned callback target')}
  else if(request.url==='/signin'){response.setHeader('Content-Type','text/html');response.end('<form action="'+providerOrigin+'/login"><button>begin</button></form><form method="post" action="/cancelled"><button>cancel</button></form>')}
  else if(request.url==='/cancelled')response.end('cancelled')
  else{response.writeHead(404);response.end()}
 })
 const provider=http.createServer((request,response)=>{
  if(new URL(request.url,'http://owned.test').pathname==='/login'){response.writeHead(302,{Location:businessOrigin+'/_starter/oidc/callback/site-a?state=synthetic-canary'});response.end()}
  else{response.writeHead(404);response.end()}
 })
 t.after(async()=>{
  try{await barrier?.close()}
  finally{
   await browser?.close();await browserServer?.close()
   for(const server of [provider,business])if(server.listening)await new Promise(resolve=>server.close(resolve))
  }
  assert.ok(pid&&await nativeBrowserProcessGone(pid),'owned redirect browser did not exit')
  assert.equal(provider.listening||business.listening,false)
  console.log(JSON.stringify({classification:'owned HTTP redirect and real Chromium only',cleanup:{browser:'exited',servers:'closed'}}))
 })
 for(const server of [business,provider])await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve))
 businessOrigin='http://127.0.0.1:'+business.address().port;providerOrigin='http://127.0.0.1:'+provider.address().port
 browserServer=await chromium.launchServer({host:'127.0.0.1',headless:true,timeout:10000,...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE?{executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE}:{})})
 pid=browserServer.process().pid;assert.ok(await identity(pid))
 browser=await chromium.connect(browserServer.wsEndpoint(),{timeout:10000})
 const context=await browser.newContext(),page=await context.newPage();page.setDefaultTimeout(5000)
 barrier=await callbackBarrier(context,businessOrigin,{pages:[page],setTimer:work=>setTimeout(work,3000),clearTimer:clearTimeout})
 const pending=barrier.next('site-a'),navigation=page.goto('http://127.0.0.1:'+provider.address().port+'/login').then(()=>true,()=>false)
 const held=await barrier.wait(pending)
 assert.equal(callbackHits,0,'redirect callback reached target before release')
 await barrier.release(held);assert.equal(await navigation,true)
 assert.equal(callbackHits,1)
 assert.equal(await page.textContent('body'),'owned callback target')
 // A real native cancel form supersedes the paused redirect. Its obsolete
 // callback must remain absent at the target and its CDP handle must close.
 await page.goto(businessOrigin+'/signin')
 const cancel=await page.getByRole('button',{name:'cancel',exact:true}).boundingBox();assert.ok(cancel)
 const late=barrier.next('site-a'),began=page.getByRole('button',{name:'begin',exact:true}).click().then(()=>true,()=>false)
 const paused=await barrier.wait(late)
 // A locator waits for the already-paused navigation before clicking. A real
 // user can still click this visible native form in the uncommitted document.
 await page.mouse.click(cancel.x+cancel.width/2,cancel.y+cancel.height/2)
 await page.getByText('cancelled',{exact:true}).waitFor()
 assert.equal(await page.textContent('body'),'cancelled')
 await barrier.abort(paused);await began
 assert.equal(callbackHits,1,'cancelled redirect reached its target')
})
