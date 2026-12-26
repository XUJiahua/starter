// Bounded real load and conservative process measurements on one owned topology.
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import * as http from 'node:http'
import {join} from 'node:path'
import {createHash} from 'node:crypto'
import {identity,alive,run,write} from './core.mjs'
import {observeTunnelPage} from './tunnel-attribution.mjs'
import {configureTunnelPresentation} from './tunnel-login.mjs'
import {enterLocalTunnelLogin,humanRequest} from './tunnel-local.mjs'

const wait=ms=>new Promise(resolve=>setTimeout(resolve,ms))
const digest=createHash('sha256').update(Buffer.alloc(1024,120)).digest('hex')
const percentile=values=>[...values].sort((a,b)=>a-b)[Math.ceil(values.length*.95)-1]
async function protectedGoCount(h,ref){
 const network=h.d.tunnel.networks.find(r=>r.key==='control'),peer=(await h.resources.endpoints(ref)).find(r=>r.networkId===network.id)
 assert.ok(peer)
 const body=await new Promise((resolve,reject)=>{
  const request=http.request({host:peer.ipv4,port:8080,path:'/metrics',headers:{Host:new URL(h.c.origins.control).host,'X-Starter-Observe-Token':h.c.runtimeEnvironments.control.STARTER_OBSERVE_TOKEN},signal:AbortSignal.timeout(1000)},response=>{
   const chunks=[];let size=0
   response.on('data',chunk=>{size+=chunk.length;if(size>256*1024)request.destroy(new Error('finite metrics limit'));else chunks.push(chunk)})
   response.on('end',()=>response.statusCode===200?resolve(Buffer.concat(chunks).toString()):reject(new Error('protected resource observation unavailable')))
   response.on('error',()=>reject(new Error('resource response unavailable')))
  });request.on('error',()=>reject(new Error('resource request unavailable')));request.end()
 })
 const match=body.match(/^starter_go_goroutines (\d+)$/m);assert.ok(match);return {at:Date.now(),goroutines:Number(match[1])}
}
async function processSample(h,ref,fence){
 const before=await h.resources.inspectContainer(ref)
 assert.equal(before.State.Running,true);assert.equal(before.State.Pid,fence.process.pid);assert.equal(before.State.StartedAt,fence.startedAt);assert.equal(await alive(fence.process),true)
 const raw=await fs.readFile('/proc/'+fence.process.pid+'/status','utf8'),read=name=>{const m=raw.match(new RegExp('^'+name+':\\s+(\\d+) kB$','m'));assert.ok(m);return Number(m[1])*1024}
 let sockets=0
 for(const fd of await fs.readdir('/proc/'+fence.process.pid+'/fd')){try{if((await fs.readlink('/proc/'+fence.process.pid+'/fd/'+fd)).startsWith('socket:['))sockets++}catch(e){if(e.code!=='ENOENT')throw e}}
 const memory={at:Date.now(),rssBytes:read('VmRSS'),hwmBytes:read('VmHWM'),sockets}
 let go
 if(ref.key==='starter-control')go=await protectedGoCount(h,ref)
 else{
  const started=Date.now();await run('docker',['kill','--signal=USR1',ref.id])
  for(let i=0;i<10;i++){
   const log=await run('docker',['logs','--since',String(Math.floor(started/1000)),'--tail','20',ref.id],{combined:true})
   for(const line of log.toString().split('\n')){let row;try{row=JSON.parse(line)}catch{continue};if(row.status==='resources'&&Number.isSafeInteger(row.at)&&row.at>=started&&Number.isSafeInteger(row.goroutines)&&row.goroutines>0&&row.goroutines<10000)go={at:row.at,goroutines:row.goroutines}}
   if(go)break;await wait(50)
  }
  assert.ok(go,'owned Agent did not emit its finite resource sample')
 }
 assert.equal(await alive(fence.process),true)
 return {key:ref.key,containerId:ref.id,pid:fence.process.pid,...memory,...{goAt:go.at,goroutines:go.goroutines}}
}
async function startSampling(h){
 const refs=['starter-control','agent-a','agent-b'].map(key=>h.d.tunnel.containers.find(r=>r.key===key)),fences=new Map(),rows=[]
 for(const ref of refs){const actual=await h.resources.inspectContainer(ref),process=await identity(actual.State.Pid);assert.ok(process);const args=(await fs.readFile('/proc/'+process.pid+'/cmdline')).toString().split('\0');assert.equal(args[0],ref.key==='starter-control'?'/release/starterd':'/release/starteredge');fences.set(ref.key,{process,startedAt:actual.State.StartedAt})}
 let stopping=false,failure
 const sample=async()=>{const started=Date.now(),processes=[];for(const ref of refs)processes.push(await processSample(h,ref,fences.get(ref.key)));rows.push({started,ended:Date.now(),processes,rssBytes:processes.reduce((sum,r)=>sum+r.rssBytes,0),conservativePeakBytes:processes.reduce((sum,r)=>sum+r.hwmBytes,0),observedGoroutines:processes.reduce((sum,r)=>sum+r.goroutines,0)})}
 await sample()
 const loop=(async()=>{try{while(!stopping){await wait(500);if(!stopping)await sample()}}catch(error){failure=error}})()
 return {rows,async stop(){stopping=true;await loop;if(failure)throw failure;return rows}}
}
async function gatewaySamples(page,shared=false){
 return page.evaluate(async shared=>{
  if(shared){performance.clearResourceTimings();performance.setResourceTimingBufferSize(512)}
  const samples=[]
  for(let i=0;i<220;i++){
   const url=shared?document.querySelector('details a').href:location.origin+'/one-kib?capacity-sample='+i,start=performance.now(),r=await fetch(url,{cache:'no-store'}),body=await r.arrayBuffer(),milliseconds=performance.now()-start
   const timing=performance.getEntriesByName(url).at(-1),sha256=[...new Uint8Array(await crypto.subtle.digest('SHA-256',body))].map(n=>n.toString(16).padStart(2,'0')).join('')
   if(i>=20)samples.push({milliseconds,status:r.status,bytes:body.byteLength,protocol:timing?.nextHopProtocol||'unknown',sha256})
   if(r.status!==200||body.byteLength!==1024)break
  }
  return {warmups:20,samples}
 },shared)
}
function requireSamples(batch){assert.equal(batch.warmups,20);assert.equal(batch.samples.length,200);for(const r of batch.samples){assert.equal(r.status,200);assert.equal(r.bytes,1024);assert.equal(r.sha256,digest);assert.ok(['HTTP/1.1','h2','http/1.1'].includes(r.protocol));assert.ok(Number.isFinite(r.milliseconds)&&r.milliseconds>=0)}}

async function counters(h){return Promise.all(h.streams.map(async({key,page})=>({key,...await page.evaluate(()=>{const s=window.tunnelStreams;return {at:Date.now(),wsCount:s.wsCount,sseCount:s.sseCount,wsClosed:s.wsClosed,sseErrors:s.sseErrors}})})))}
function requireProgress(previous,current){for(const row of current){assert.ok(!row.wsClosed&&!row.sseErrors);const old=previous?.find(r=>r.key===row.key);if(old){assert.ok(row.wsCount>=old.wsCount&&row.sseCount>=old.sseCount);if(row.at-old.at>=1000)assert.ok(row.wsCount>old.wsCount&&row.sseCount>old.sseCount,'both WS and SSE must actually advance during load')}}}
async function workloadWitness(h,probeId){
 const rows=[];let stopped=false,error,chain=Promise.resolve()
 const observe=phase=>{const operation=chain.then(async()=>{
  assert.ok(rows.length<160,'finite workload observation limit')
  let timer
  const edges=await Promise.race([Promise.all(h.streams.map(async({key,page})=>({key,...await page.evaluate(async({key,probeId})=>{const s=window.tunnelStreams;let lifecycle;if(key==='a'){const r=await fetch('/large-state?capacityRun='+probeId,{cache:'no-store',signal:AbortSignal.timeout(1500)});if(r.status!==200)throw Error('lifecycle read unavailable');lifecycle=await r.json()}return {at:Date.now(),wsCount:s.wsCount,sseCount:s.sseCount,wsClosed:s.wsClosed,sseErrors:s.sseErrors,lifecycle}},{key,probeId})}))),new Promise((_,reject)=>{timer=setTimeout(()=>reject(new Error('finite workload observation unavailable')),2000)})]).finally(()=>clearTimeout(timer))
  requireProgress(rows.at(-1)?.edges,edges)
  const lifecycle=edges.find(r=>r.key==='a').lifecycle
  if(lifecycle.known){assert.equal(lifecycle.state.id,probeId);assert.ok(lifecycle.state.startedAt>0&&lifecycle.state.bytesWritten>=0&&lifecycle.state.bytesWritten<=32*1024**2);assert.ok(['active','completed','request_cancelled','write_error'].includes(lifecycle.state.reason))}
  const row={phase,at:Date.now(),edges,lifecycle};rows.push(row);return row
 });chain=operation.catch(()=>{});return operation}
 await observe('before workload')
 const loop=(async()=>{let last=Date.now();const deadline=last+120000;try{while(!stopped){await wait(250);if(stopped)break;if(Date.now()>deadline)throw Error('finite workload observation deadline');if(Date.now()-last>=5000){await observe('during workload');last=Date.now()}}}catch(e){error=e}})()
 return {rows,observe,async stop(){stopped=true;await loop;await chain;if(error)throw error;return rows}}
}

// Browser-side. Each slot has a distinct, non-cacheable request. A response
// that finishes before cancellation no longer proves an occupied stream.
export function startHeldRequests(){
 const state={rows:[],controllers:[],pending:[]}
 window.capacityHeld=state
 for(let slot=0;slot<6;slot++){
  const controller=new AbortController(),start=performance.now()
  state.controllers.push(controller)
  const record=(status,edge,reason)=>{
   const row={slot,status,edge,reason,milliseconds:Math.round(performance.now()-start),open:status===200}
   state.rows.push(row)
   return row
  }
  const request=fetch('/held?slot='+slot,{cache:'no-store',redirect:'error',signal:controller.signal})
  state.pending.push(request.then(async response=>{
   const edge=response.headers.get('x-tunnel-fixture-edge'),code=response.headers.get('x-starter-tunnel-error')
   const reason=response.status===200?'response':['gateway_capacity','gateway_authentication','gateway_agent_unavailable'].includes(code)?code:'other_http'
   const row=record(response.status,['a','b'].includes(edge)?edge:null,reason)
   try{await response.text()}catch{/* closed or explicitly cancelled */}finally{row.open=false}
  },()=>{record(0,null,'fetch_failed')}))
 }
}

export function requireHeldRequests(key,rows){
 assert.deepEqual(rows.map(r=>r.slot).sort(),[0,1,2,3,4,5])
 assert.deepEqual(rows.map(r=>r.status),[200,200,200,200,200,200])
 assert.ok(rows.every(r=>r.edge===key&&r.open===true),'wrong edge or response ended before cancellation')
}

export async function capacity(h){
 await h.startStreams()
 const a=h.streams.find(r=>r.key==='a').page,b=h.streams.find(r=>r.key==='b').page,agent=h.d.tunnel.containers.find(r=>r.key==='agent-a'),browser=h.d.tunnel.containers.find(r=>r.key==='browser'),front=h.d.tunnel.containers.find(r=>r.key==='front')
 const edge=h.d.tunnel.networks.find(r=>r.key==='edge-a'),publicNet=h.d.tunnel.networks.find(r=>r.key==='public'),endpoint=(await h.resources.endpoints(front)).find(r=>r.networkId===publicNet.id)
 const cookies=await h.context.cookies(h.c.origins.streamA),cookie=cookies.find(c=>c.name==='__Host-starter_gateway');assert.ok(cookie)
 const sampling=await startSampling(h)
 let witness,stoppedSampling=false,stoppedWitness=false,slow,slowResult,slowError
 try{
  witness=await workloadWitness(h,h.d.allocationId)
  await h.checkpoint('capacity slow reader and dual-edge workload')
  slow=h.resources.exec(browser,['/release/tunnel-fixture','-request-stdin'],{input:JSON.stringify({mode:'slow-client',targets:[endpoint.ipv4+':8443'],hosts:['stream-a.tunnel.test'],cookie:cookie.name+'='+cookie.value,probeId:h.d.allocationId})}).then(raw=>{slowResult=JSON.parse(raw)},error=>{slowError={class:'fixture_command_failed',exit:Number.isInteger(error.exitCode)?error.exitCode:null};try{const detail=JSON.parse(String(error.cause));if(detail.format==='starter-tunnel-measurement-failure/v1'&&detail.mode==='slow-client'&&['request','response','nonreading'].includes(detail.phase)&&['network_or_tls','http_status','unverified_tls','short_first_chunk','deadline'].includes(detail.code))Object.assign(slowError,{phase:detail.phase,code:detail.code,httpStatus:detail.httpStatus,readBytes:detail.readBytes})}catch{}})
  const uploads=Promise.all([a,b].map(page=>page.evaluate(async()=>{let remaining=32*1024*1024;const body=new ReadableStream({pull(controller){if(!remaining){controller.close();return}const size=Math.min(65536,remaining);controller.enqueue(new Uint8Array(size));remaining-=size}},{highWaterMark:1,size:()=>1});const r=await fetch('/upload?capacity',{method:'POST',body,duplex:'half'});const result=await r.json(),protocol=performance.getEntriesByName(location.origin+'/upload?capacity').at(-1)?.nextHopProtocol||'unknown';return {status:r.status,body:result,protocol,chunkBytes:65536,generatedBytes:32*1024*1024-remaining}}))).then(value=>({value}),()=>({failed:true}))
  const direct=JSON.parse(await h.resources.exec(agent,['/release/tunnel-fixture','-request-stdin'],{input:JSON.stringify({mode:'measure',targets:[h.resources.ip(edge,6)+':8081']})})),gateway=await gatewaySamples(a)
  requireSamples(direct);requireSamples(gateway)
  const directP95=percentile(direct.samples.map(r=>r.milliseconds)),gatewayP95=percentile(gateway.samples.map(r=>r.milliseconds)),addedP95=gatewayP95-directP95
  await write(join(h.evidence,'tunnel-capacity-latency.json'),{source:h.d.source,buildId:h.d.build.buildId,direct,gateway,directP95,gatewayP95,addedP95,method:'nearest-rank ceil(0.95*n)-1; gateway p95 minus direct p95; same 1KiB payload/target; browser HTTPS/public front versus own-Agent HTTP/private target; both edges WS/SSE and concurrent workload'})
  assert.ok(addedP95<=100,'frozen100ms added HTTP p95 exceeded')
  const zero=createHash('sha256');for(let i=0;i<512;i++)zero.update(Buffer.alloc(65536));const expectedUpload=zero.digest('hex')
  const uploadedBatch=await uploads;assert.equal(uploadedBatch.failed,undefined)
  for(const uploaded of uploadedBatch.value){assert.equal(uploaded.status,200);assert.equal(uploaded.protocol,'h2');assert.equal(uploaded.generatedBytes,32*1024*1024);assert.equal(uploaded.body.bytes,32*1024*1024);assert.equal(uploaded.body.sha256,expectedUpload)}
  await witness.observe('after latency and dual uploads')
  await slow;assert.equal(slowError,undefined);assert.equal(slowResult.status,200);assert.equal(slowResult.verifiedTLS,true);assert.equal(slowResult.readBytes,1024);assert.ok(slowResult.milliseconds>=60000);assert.ok(slowResult.receiveBufferEffectiveBytes>0&&slowResult.receiveBufferEffectiveBytes<=64*1024)
  const clientFinished=Date.now(),releaseDeadline=clientFinished+10000
  let ended
  do{ended=await witness.observe('after slow client cancellation');if(ended.lifecycle.known&&ended.lifecycle.state.endedAt>0)break;await wait(100)}while(Date.now()<releaseDeadline)
  assert.ok(ended.lifecycle.known&&ended.lifecycle.state.endedAt>=ended.lifecycle.state.startedAt&&ended.lifecycle.state.endedAt<=releaseDeadline,'actual slow target did not end within10s of client close')
  assert.ok(witness.rows.filter(r=>r.phase==='during workload').length>=8)
  const lifecycle=ended.lifecycle.state
  const witnessRows=await witness.stop();stoppedWitness=true
  await write(join(h.evidence,'tunnel-capacity-stream-lifecycle.json'),{source:h.d.source,buildId:h.d.build.buildId,probeId:h.d.allocationId,client:slowResult,clientFinished,lifecycle,rows:witnessRows,classification:'client non-reading60s; upstream lifecycle independently observed, including early close if any; client sleep is not active-transfer duration'})
  h.steps.push({step:'both edges actual incremental WS/SSE progress during dual32MiB uploads, HTTP p95 and60s malicious slow reader; target lifecycle ends within10s of client cancel',passed:true,directP95,gatewayP95,addedP95,slow:slowResult,lifecycle,upstreamMilliseconds:lifecycle.endedAt-lifecycle.startedAt})
  const beforeSaturation=await counters(h);requireProgress(witnessRows.at(-1).edges,beforeSaturation)
  await h.checkpoint('capacity exact16 active plus bounded pending saturation')
  const held={step:'six distinct held responses per edge until explicit cancellation',passed:false,edges:[]}
  h.steps.push(held)
  assert.deepEqual(h.streams.map(s=>s.key).sort(),['a','b'])
  const observers=h.streams.map(({key,page})=>{
   const observer=observeTunnelPage(page,key==='a'?h.c.origins.streamA:h.c.origins.streamB)
   const edge={key,network:observer.row,rows:[]}
   held.edges.push(edge)
   return {observer,edge,page}
  })
  try{
   for(const page of [a,b])await page.evaluate(startHeldRequests)
   for(const {edge,page} of observers){
    await page.waitForFunction(()=>window.capacityHeld.rows.length===6)
    edge.rows=await page.evaluate(()=>window.capacityHeld.rows)
   }
  }catch(error){
   // Preserve partial headers on timeout without masking the original failure.
   for(const {edge,page} of observers)try{edge.rows=await page.evaluate(()=>window.capacityHeld?.rows||[])}catch{/* target closed */}
   throw error
  }finally{for(const {observer} of observers)observer.close()}
  for(const {key,rows} of held.edges)requireHeldRequests(key,rows)
  const overflow=await a.evaluate(async()=>{const results=await Promise.all(Array.from({length:32},(_,i)=>fetch('/held?overflow='+i).then(async r=>{await r.body.cancel();return {status:r.status,code:r.headers.get('x-starter-tunnel-error')}})));return results})
  assert.equal(overflow.length,32);assert.ok(overflow.every(r=>r.status===429&&r.code==='gateway_capacity'))
  for(const {key,page} of h.streams){
   const rows=await page.evaluate(async()=>{
    const {rows,controllers,pending}=window.capacityHeld,snapshot=structuredClone(rows)
    for(const controller of controllers)controller.abort()
    await Promise.all(pending)
    return snapshot
   })
   requireHeldRequests(key,rows)
  }
  held.passed=true
  for(const page of [a,b])assert.equal(await page.evaluate(async()=>{const r=await fetch('/one-kib');await r.body.cancel();return r.status}),200)
  const afterSaturation=await counters(h);requireProgress(beforeSaturation,afterSaturation)
  h.steps.push({step:'16 active with12 confirmed held HTTP plus4 WS/SSE,32 overflow requests rejected429; cancellation releases slots and both edges still advance',passed:true,overflow,beforeSaturation,afterSaturation})
  for(const {key,page}of h.streams){const metrics=await page.evaluate(()=>{const s=window.tunnelStreams;return {milliseconds:performance.now()-s.start,wsCount:s.wsCount,sseCount:s.sseCount,wsClosed:s.wsClosed,sseErrors:s.sseErrors}});assert.ok(metrics.milliseconds>=60000&&!metrics.wsClosed&&!metrics.sseErrors);h.steps.push({step:'existing '+key+' WS/SSE progress throughout capacity workload',passed:true,metrics})}
  const samples=await sampling.stop();stoppedSampling=true
  const rss=Math.max(...samples.map(r=>r.rssBytes)),peak=Math.max(...samples.map(r=>r.conservativePeakBytes)),go=Math.max(...samples.map(r=>r.observedGoroutines))
  await write(join(h.evidence,'tunnel-capacity-resources.json'),{source:h.d.source,buildId:h.d.build.buildId,method:'actual fenced owned PID1 /proc VmRSS/VmHWM; sum lifetime HWM conservative upper bound; total process Go count sampled (not continuous peak); desired interval500ms plus observation cost; static bounded worker lifecycle and join tests also required',samples,maxAbsoluteRSSBytes:rss,conservativePeakBytes:peak,maxObservedTotalGoCount:go})
  assert.ok(samples.length>=30);assert.ok(rss<=256*1024**2,'frozen steady RSS budget exceeded');assert.ok(peak<=512*1024**2,'frozen peak RSS budget exceeded');assert.ok(go<=384,'frozen observed worker budget exceeded')
  h.steps.push({step:'whole controller plus2agents absolute RSS/HWM and observed Go counts within original256/512MiB/384 budgets',passed:true,samples:samples.length,rssBytes:rss,conservativePeakBytes:peak,maxObservedGoCount:go})
  // Real shutdown, not merely closing the browser's local stream objects.
  const control=h.d.tunnel.containers.find(r=>r.key==='starter-control');const before=await h.resources.inspectContainer(control),started=Date.now()
  await run('docker',['stop','--time','10',control.id]);const after=await h.resources.inspectContainer(control)
  assert.equal(after.State.Running,false);assert.equal(after.State.ExitCode,0);assert.equal(after.State.OOMKilled,false);assert.equal(after.State.StartedAt,before.State.StartedAt);assert.ok(Date.now()-started<=10000)
  for(const {page}of h.streams)await page.waitForFunction(()=>window.tunnelStreams.wsClosed&&window.tunnelStreams.sseErrors>0,null,{timeout:Math.max(1,started+10000-Date.now())})
  h.steps.push({step:'actual owned controller Drain exits0 and closes both edge WS/SSE within10s',passed:true,milliseconds:Date.now()-started,containerId:control.id})
 }finally{
  if(witness&&!stoppedWitness){try{const rows=await witness.stop();await write(join(h.evidence,'tunnel-capacity-stream-lifecycle-failed.json'),{source:h.d.source,buildId:h.d.build.buildId,rows})}catch{await write(join(h.evidence,'tunnel-capacity-stream-lifecycle-failed.json'),{source:h.d.source,buildId:h.d.build.buildId,status:'observation failed'})}}
  try{if(slow)await slow}finally{if(!stoppedSampling){try{const samples=await sampling.stop();await write(join(h.evidence,'tunnel-capacity-resources-failed.json'),{source:h.d.source,buildId:h.d.build.buildId,samples})}catch{await write(join(h.evidence,'tunnel-capacity-resources-failed.json'),{source:h.d.source,buildId:h.d.build.buildId,status:'observation failed'})}}}
 }
}

// Browser contexts can disappear without a logout. Their authenticated
// pages must still occupy the pool until retirement or the absolute TTL.
async function fillSharedPages(h, original) {
 const app=h.sites.a.application
 const path='/api/starter/tenants/alpha/tunnel/applications/'+app.id+'/launch'
 // Two original pages plus 7 * 4 + 2. The last source is below its own
 // limit, so its next rejection can only be the global page bound.
 for(let i=0;i<8;i++){
  const context=await h.browser.newContext({locale:'zh-CN'})
  let retained=false
  try{
   context.setDefaultTimeout(10000)
   await configureTunnelPresentation(context,h.c.origins)
   const control=await context.newPage()
   await enterLocalTunnelLogin(h,control,i%2===0?'connector':'alice')
   const tab=await context.newPage()
   const enter=async()=>{
    const response=await humanRequest(control,path,'POST',{version:app.version})
    assert.equal(response.status,200)
    const url=new URL(response.body.data.entryURL)
    assert.ok(url.origin===h.c.origins.shared && url.pathname==='/_starter/entry')
    return tab.goto(url.href)
   }
   const count=i===7?2:4
   for(let n=0;n<count;n++){
    assert.equal((await enter()).status(),200)
    await tab.getByLabel('演示口令').fill(h.c.issues.a.reader)
    await tab.getByRole('button',{name:'登录',exact:true}).click()
    await tab.getByText('只读访问').waitFor()
    if(i===0 && n===0)assert.equal((await tab.goto(original.url())).status(),401)
   }
   if(i===0 || i===7){
    const denied=await enter()
    assert.equal(denied.status(),429)
    assert.equal(await denied.headerValue('x-starter-tunnel-error'),'gateway_capacity')
   }
   if(i===7){
    retained=true
    return async()=>{
     try{assert.equal((await humanRequest(control,'/api/starter/auth/logout','POST')).status,200)}
     finally{await context.close()}
    }
   }
  }finally{if(!retained)await context.close()}
 }
}

// Observe execution and parsing immediately, before a later workload assertion
// can obscure the first failure. Let the caller release held uploads while
// joining a still-running command if the workload fails first.
export async function withSharedSlowReader(command, workload) {
 const reader=command.then(raw=>JSON.parse(raw))
 const work=Promise.resolve().then(()=>workload(reader))
 try {
  return await Promise.all([reader,work])
 } catch (first) {
  // If the reader failed first, the workload may still be using the pages.
  await Promise.allSettled([work])
  throw first
 }
}

// Use the same manager process fences, PID1 samples and nearest-rank calculation.
// The gateway batch reads the previous 1 KiB attachment during replacement.
// The absolute gateway threshold is also enforced, so the direct echo baseline
// cannot mask added time by being slower than the private download endpoint.
export async function sharedCapacity(h, a, b, consumers) {
 const sampling=await startSampling(h)
 const ref=key=>h.d.tunnel.containers.find(c=>c.key===key)
 const network=key=>h.d.tunnel.networks.find(n=>n.key===key)
 const target=ref('issues-a')
 const process=await h.resources.inspectContainer(target)
 const fileCount=async()=>{
  const current=await h.resources.inspectContainer(target)
  assert.ok(current.State.Running && current.State.Pid===process.State.Pid && current.State.StartedAt===process.State.StartedAt)
  const dir='/proc/'+current.State.Pid+'/fd'
  let files=0
  for(const fd of await fs.readdir(dir)){
   try{if(/^\/tmp\/issues-\d+ \(deleted\)$/.test(await fs.readlink(join(dir,fd))))files++}
   catch(error){if(error.code!=='ENOENT')throw error}
  }
  return files
 }
 const transfer=async(page,size,hold=false)=>page.evaluate(async({size,hold})=>{
  const details=document.querySelector('details')
  let sent=0
  const body=new ReadableStream({async pull(controller){
   if(sent===size){controller.close();return}
   if(hold&&sent===1048576)await new Promise(resolve=>{window.completeUpload=resolve})
   const count=Math.min(size-sent,65536)
   controller.enqueue(new Uint8Array(count).fill(120))
   sent+=count
  }})
  const response=await fetch(details.dataset.upload,{method:'POST',body,duplex:'half',redirect:'error',headers:{'X-Issues-CSRF':document.querySelector('[name=csrf]').value}})
  const receipt=await response.json()
  return {status:response.status,bytes:receipt.bytes,sent,sha256:receipt.sha256,protocol:performance.getEntriesByName(response.url).at(-1)?.nextHopProtocol}
 },{size,hold})
 const size=32*1024**2
 const hash=createHash('sha256').update(Buffer.alloc(size,120)).digest('hex')
 const checkUpload=(row,n)=>assert.deepEqual(row,{status:200,bytes:n,sent:n,sha256:n===1024?digest:hash,protocol:'h2'})
 const checkPages=async expected=>{
  const input='SELECT count(*) FROM starter_tunnel_sessions WHERE expires_at > now()'
  const result=await h.resources.exec(ref('pg-control'),['psql','-X','-U','operator','-d','business','-At','-v','ON_ERROR_STOP=1'],{input})
  assert.equal(Number(result),expected)
 }
 let slow,uploads,releasePages,stopped=false
 try {
  await h.checkpoint('shared capacity authenticated page limits')
  await checkPages(2)
  releasePages=await fillSharedPages(h,a)
  await checkPages(32)
  await h.checkpoint('shared capacity initial private files')
  checkUpload(await transfer(a,size),size)
  checkUpload(await transfer(b,1024),1024)
  assert.equal(await fileCount(),1)
  const publicPeer=(await h.resources.endpoints(ref('front'))).find(p=>p.networkId===network('public').id)
  const cookies=await h.context.cookies(h.c.origins.shared)
  const q=new URL(a.url()).searchParams
  const input=JSON.stringify({mode:'slow-client',targets:[publicPeer.ipv4+':8443'],hosts:['issues.tunnel.test'],cookie:['__Host-starter_gateway','__Host-starter_page_'+q.get('ctx')].map(name=>{const c=cookies.find(c=>c.name===name);assert.ok(c);return c.name+'='+c.value}).join('; '),probeId:h.d.allocationId,pageContext:q.get('ctx'),deployment:q.get('deployment')})
  await h.checkpoint('shared slow reader and two streamed uploads')
  slow=h.resources.exec(ref('browser'),['/release/tunnel-fixture','-request-stdin'],{input})
  const [read,{gatewayP95,addedP95}]=await withSharedSlowReader(slow,async reader=>{
   // The old file is pinned by the reader across the atomic replacement.
   await wait(1000)
   uploads=Promise.all([transfer(a,size,true),transfer(b,size,true)]).then(rows=>({rows}),error=>({error}))
   for(const page of [a,b])await page.waitForFunction(()=>typeof window.completeUpload==='function')
   const direct=JSON.parse(await h.resources.exec(ref('agent-b'),['/release/tunnel-fixture','-request-stdin'],{input:JSON.stringify({mode:'measure',targets:[h.resources.ip(network('edge-b'),6)+':8081']})}))
   const gateway=await gatewaySamples(b,true)
   requireSamples(direct);requireSamples(gateway)
   const directP95=percentile(direct.samples.map(r=>r.milliseconds)),gatewayP95=percentile(gateway.samples.map(r=>r.milliseconds)),addedP95=gatewayP95-directP95
   await write(join(h.evidence,'tunnel-capacity-latency.json'),{source:h.d.source,buildId:h.d.build.buildId,direct,gateway,directP95,gatewayP95,addedP95,method:'shared private download versus same-edge direct echo, identical 1 KiB payload, 20 warmups then 200 samples, nearest rank. Also require absolute gateway p95 <=100ms.'})
   assert.ok(gatewayP95<=100 && addedP95<=100)
   await Promise.all([a,b].map(page=>page.evaluate(()=>window.completeUpload())))
   const finished=await uploads
   if(finished.error)throw finished.error
   finished.rows.forEach(row=>checkUpload(row,size))
   await h.checkpoint('shared slow reader release')
   assert.equal(await fileCount(),2)
   const progress=()=>Promise.all(consumers.map(p=>p.evaluate(()=>({ws:window.proof.echoes,sse:window.proof.received,open:window.proof.socket.readyState===1&&window.proof.events.readyState===1}))))
   let previous=await progress()
   const finishedSlow=reader.then(()=>true)
   while(!await Promise.race([finishedSlow,wait(5000).then(()=>false)])){
    const current=await progress()
    current.forEach((row,i)=>assert.ok(row.open && row.ws>previous[i].ws && row.sse>previous[i].sse))
    previous=current
   }
   return {gatewayP95,addedP95}
  })
  assert.ok(read && read.status===200 && read.verifiedTLS && read.readBytes===1024 && read.milliseconds>=60000 && read.receiveBufferEffectiveBytes>0 && read.receiveBufferEffectiveBytes<=65536)
  const start=Date.now()
  while(await fileCount()!==1){assert.ok(Date.now()-start<10000);await wait(100)}
  await checkPages(32)
  const samples=await sampling.stop();stopped=true
  const rss=Math.max(...samples.map(r=>r.rssBytes)),peak=Math.max(...samples.map(r=>r.conservativePeakBytes)),go=Math.max(...samples.map(r=>r.observedGoroutines))
  await write(join(h.evidence,'tunnel-capacity-resources.json'),{source:h.d.source,buildId:h.d.build.buildId,samples,maxAbsoluteRSSBytes:rss,conservativePeakBytes:peak,maxObservedGoCount:go,method:'controller plus both standalone Agents. Target, DB, front and browser excluded as in core.'})
  assert.ok(samples.length>=30 && rss<=256*1024**2 && peak<=512*1024**2 && go<=384)
  const retire=releasePages
  releasePages=null
  await retire()
  await checkPages(30)
  h.steps.push({step:'32 authenticated pages retained through capacity, fifth per source and 33rd global refused, explicit logout freed two',passed:true})
  h.steps.push({step:'shared private download, 60s held old attachment released, dual 32MiB uploads and original budgets',passed:true,rss,peak,go,gatewayP95,addedP95,samples:samples.length})
 } finally {
  // If the body failed, join all outstanding operations without losing
  // the original failure. The manager will always dispose of the dataset.
  if(uploads)await Promise.allSettled([a,b].map(page=>page.evaluate(()=>window.completeUpload?.())))
  await Promise.allSettled([uploads,slow,releasePages?.(),stopped?undefined:sampling.stop()])
 }
}
