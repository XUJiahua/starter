// Real restart/rotation oracle on exactly one fresh task-owned topology.
import assert from 'node:assert/strict'
import {humanRequest} from './tunnel-local.mjs'
import * as fs from 'node:fs/promises'
import * as https from 'node:https'
import {join} from 'node:path'
import {randomBytes} from 'node:crypto'
import {run,write} from './core.mjs'

const wait=ms=>new Promise(resolve=>setTimeout(resolve,ms))
async function management(h,path,method='GET',body){return humanRequest(h.page,'/api/starter/tenants/alpha/tunnel/'+path,method,body)}
async function online(h,key,expected=true,{admitted=true}={}){
 const id=h.sites[key].agent.id,deadline=Date.now()+10000
 for(;;){const result=await management(h,'agents/'+id+'/status');assert.equal(result.status,200);if(result.body.data.online===expected&&(!expected||!admitted||result.body.data.state==='admitted'))return result.body.data;if(Date.now()>=deadline)assert.fail('real device readiness did not reach expected state');await wait(100)}
}
async function read(page,path='/one-kib'){const result=await page.evaluate(async path=>{const response=await fetch(path,{cache:'no-store'});const bytes=await response.arrayBuffer();return {status:response.status,bytes:bytes.byteLength,code:response.headers.get('x-starter-tunnel-error'),edge:response.headers.get('x-tunnel-fixture-edge')}},path);if(result.status===200){const hostname=new URL(page.url()).hostname;assert.ok(['stream-a.tunnel.test','stream-b.tunnel.test'].includes(hostname));assert.equal(result.edge,hostname==='stream-a.tunnel.test'?'a':'b')}const {edge,...publicResult}=result;return publicResult}
export async function restart(h,key){
 const ref=h.d.tunnel.containers.find(r=>r.key===key),before=await h.resources.inspectContainer(ref);assert.equal(before.State.Running,true)
 const expected=key==='starter-control'?'/release/starterd':'/release/starteredge';assert.equal((await fs.readFile('/proc/'+before.State.Pid+'/cmdline')).toString().split('\0')[0],expected)
 const started=Date.now();await run('docker',['stop','--time','10',ref.id]);const stopped=await h.resources.inspectContainer(ref);assert.equal(stopped.State.Running,false);assert.equal(stopped.State.ExitCode,0);assert.equal(stopped.State.OOMKilled,false)
 await run('docker',['start',ref.id]);await h.resources.exec(ref,['touch',key==='starter-control'?'/tmp/start-app':'/tmp/start-agent']);const after=await h.resources.inspectContainer(ref);
 for(const deadline=Date.now()+2000;;){if((await fs.readFile('/proc/'+after.State.Pid+'/cmdline')).toString().split('\0')[0]===expected)break;if(Date.now()>=deadline)assert.fail('owned startup gate did not exec expected release process');await wait(50)}assert.equal(after.State.Running,true);assert.notEqual(after.State.StartedAt,before.State.StartedAt);assert.ok(after.State.Pid>0)
 await h.resources.identity(ref)
 h.steps.push({step:'exact owned process stop/start '+key,passed:true,containerId:ref.id,before:{pid:before.State.Pid,startedAt:before.State.StartedAt},after:{pid:after.State.Pid,startedAt:after.State.StartedAt},stopExit:stopped.State.ExitCode,milliseconds:Date.now()-started})
}
async function readyControl(h){
 const deadline=Date.now()+10000
 for(;;){try{const response=await h.page.evaluate(async()=>{const r=await fetch('/readyz',{cache:'no-store'});await r.body.cancel();return r.status});if(response===200)return}catch{}
  if(Date.now()>=deadline)assert.fail('restarted controller readiness failed');await wait(100)
 }
}
// Operator-only client: normal CA + fixed SNI/public Host with an independently
// verified exact front IP. Device credentials never enter the public browser.
async function machine(h,path,{method='GET',body,secret,upgrade=false}={}){
 assert.ok(['/api/starter/tunnel/agent/enroll','/api/starter/tunnel/agent/connect','/api/starter/me'].includes(path))
 const front=h.d.tunnel.containers.find(r=>r.key==='front'),network=h.d.tunnel.networks.find(r=>r.key==='public'),peer=(await h.resources.endpoints(front)).find(r=>r.networkId===network.id);assert.ok(peer)
 const ca=await fs.readFile(join(h.d.root,'private/tunnel-components/agent-a/tls/ca.crt')),publicURL=new URL(h.c.origins.control),input=body===undefined?undefined:JSON.stringify(body)
 return new Promise((resolve,reject)=>{
  const headers={Host:publicURL.host,...(secret?{Authorization:'Bearer '+secret}:{}),...(input?{'Content-Type':'application/json','Content-Length':Buffer.byteLength(input)}:{}),...(upgrade?{Connection:'Upgrade',Upgrade:'websocket','Sec-WebSocket-Version':'13','Sec-WebSocket-Key':randomBytes(16).toString('base64')}: {})}
  const request=https.request({hostname:peer.ipv4,port:8443,servername:publicURL.hostname,ca,rejectUnauthorized:true,method,path,headers,signal:AbortSignal.timeout(5000)},response=>{
   let bytes=0;const chunks=[];response.on('data',chunk=>{bytes+=chunk.length;if(bytes>16384)request.destroy(new Error('finite machine response exceeded'));else chunks.push(chunk)});response.on('error',()=>reject(new Error('machine response unavailable')));response.on('end',()=>{let value;try{value=JSON.parse(Buffer.concat(chunks))}catch{};resolve({status:response.statusCode,body:value})})
  });request.on('upgrade',(_response,socket)=>{socket.destroy();reject(new Error('rejected machine unexpectedly upgraded'))});request.on('error',()=>reject(new Error('machine proof unavailable')));request.end(input)
 })
}
async function oldGenerationRejected(h,ref,generation,started){
 const deadline=Date.now()+8000
 for(;;){await h.resources.inspectContainer(ref);const raw=await run('docker',['logs','--since',String(Math.floor(started/1000)),'--tail','40',ref.id],{combined:true})
  const rows=raw.toString().split('\n').flatMap(line=>{try{return [JSON.parse(line)]}catch{return []}})
  if(rows.some(r=>r.status==='disconnected'&&r.generation===generation&&r.httpStatus===401))return
  if(Date.now()>=deadline)assert.fail('old generation did not actually receive reconnect401');await wait(100)
 }
}
async function approve(h,{validateRegistration=false}={}){
 const id=h.sites.a.agent.id,current=await management(h,'agents/'+id);assert.equal(current.status,200)
 const started=Date.now(),rotated=await management(h,'agents/'+id+'/rotate','POST',{version:current.body.data.version});assert.equal(rotated.status,200)
 const material=rotated.body.data,agent=h.d.tunnel.containers.find(r=>r.key==='agent-a'),state=join(h.d.root,'private/tunnel-data/agent-a'),old=JSON.parse(await fs.readFile(join(state,'credential.json'),'utf8'))
 assert.ok(material.generation>old.generation)
 await oldGenerationRejected(h,agent,old.generation,started)
 if(validateRegistration){const page=h.streams.find(r=>r.key==='a').page;h.steps.push({step:'credential rotation stops existing real WS and SSE within10s',passed:true,metrics:await endedBy(page,started)})}
 assert.equal((await machine(h,'/api/starter/me',{secret:old.secret})).status,401)
 assert.equal((await machine(h,'/api/starter/tunnel/agent/connect',{secret:old.secret,upgrade:true})).status,401)
 if(validateRegistration){
  const body={tenantId:material.tenantId,siteId:material.siteId,agentId:material.agentId,token:material.token}
  assert.equal((await machine(h,'/api/starter/tunnel/agent/enroll',{method:'POST',body:{...body,tenantId:'beta'}})).status,401)
  assert.equal((await machine(h,'/api/starter/tunnel/agent/enroll',{method:'POST',body:{...body,siteId:h.sites.b.site.id}})).status,401)
 }
 await fs.rename(join(state,'credential.json'),join(state,'credential-old-generation-'+old.generation+'.json'))
 await write(join(state,'enrollment.json'),material)
 const registered=JSON.parse(await h.resources.exec(agent,['/release/starteredge','register','-config','/fixture/edge.json','-enrollment-file','/agent-state/enrollment.json']));assert.equal(registered.status,'registered');await fs.unlink(join(state,'enrollment.json'))
 if(validateRegistration)assert.equal((await machine(h,'/api/starter/tunnel/agent/enroll',{method:'POST',body:{tenantId:material.tenantId,siteId:material.siteId,agentId:material.agentId,token:material.token}})).status,401)
 await restart(h,'agent-a');const pending=await online(h,'a',true,{admitted:false})
 const verified=await management(h,'agents/'+id+'/verify','POST',{agentVersion:pending.agentVersion,approvalVersion:pending.approvalVersion});assert.equal(verified.status,200);assert.equal(verified.body.data.state,'admitted');await online(h,'a')
 // Old run's cancellation has completed; it cannot kill the newly loaded file.
 await wait(2100);await online(h,'a')
 h.steps.push({step:'explicit generation rotation/private CLI registration; old reconnect401 and human API401; new generation survives old cancellation',passed:true,oldGeneration:old.generation,newGeneration:material.generation,registrationParentReplayNegatives:validateRegistration})
 return material.generation
}
async function streamProof(page){
 await page.evaluate(()=>{const previous=window.tunnelStreams;if(previous){clearInterval(previous.timer);previous.ws.close();previous.sse.close()}
  const s={wsCount:0,sseCount:0,wsClosedAt:0,sseClosedAt:0};window.tunnelStreams=s;s.ws=new WebSocket(location.origin.replace('https:','wss:')+'/ws');s.ws.onmessage=()=>s.wsCount++;s.ws.onclose=()=>{s.wsClosedAt=Date.now()};s.timer=setInterval(()=>{if(s.ws.readyState===WebSocket.OPEN)s.ws.send('recovery-proof')},100);s.sse=new EventSource('/sse');s.sse.onmessage=()=>s.sseCount++;s.sse.onerror=()=>{if(!s.sseClosedAt)s.sseClosedAt=Date.now();s.sse.close()}
 })
 await page.waitForFunction(()=>window.tunnelStreams.wsCount>1&&window.tunnelStreams.sseCount>1,null,{timeout:10000})
}
async function endedBy(page,started){
 await page.waitForFunction(()=>{const s=window.tunnelStreams;return s.wsClosedAt&&s.sseClosedAt},null,{timeout:Math.max(1,started+10000-Date.now())})
 const row=await page.evaluate(()=>{const s=window.tunnelStreams;return {wsClosedAt:s.wsClosedAt,sseClosedAt:s.sseClosedAt,wsCount:s.wsCount,sseCount:s.sseCount}})
 assert.ok(row.wsClosedAt>=started&&row.wsClosedAt<=started+10000&&row.sseClosedAt>=started&&row.sseClosedAt<=started+10000)
 return {wsMilliseconds:row.wsClosedAt-started,sseMilliseconds:row.sseClosedAt-started}
}
export async function reconnect(h){
 await h.startStreams()
 const a=h.streams.find(r=>r.key==='a').page,b=h.streams.find(r=>r.key==='b').page
 const initial=JSON.parse(await fs.readFile(join(h.d.root,'private/tunnel-data/agent-a/credential.json'),'utf8'));assert.equal((await machine(h,'/api/starter/me',{secret:initial.secret})).status,401);h.steps.push({step:'valid live device credential cannot authenticate human management API',passed:true})
 const write=await a.evaluate(async()=>{try{const r=await fetch('/write-and-disconnect',{method:'POST',body:'one explicit non-idempotent request'});await r.body.cancel();return {status:r.status}}catch{return {networkFailure:true}}})
 assert.ok(write.networkFailure||write.status===503)
 const writes=async()=>{const value=await a.evaluate(async()=>{const r=await fetch('/write-count');return {status:r.status,body:await r.json()}});assert.equal(value.status,200);assert.equal(value.body.writes,1)}
 await writes();h.steps.push({step:'actual target receives one POST then drops response; no automatic write replay',passed:true,result:write})
 const agent=h.d.tunnel.containers.find(r=>r.key==='agent-a'),egress=h.d.tunnel.networks.find(r=>r.key==='egress-a'),local=h.d.tunnel.networks.find(r=>r.key==='edge-a'),front=h.d.tunnel.containers.find(r=>r.key==='front'),frontIP=(await h.resources.endpoints(front)).find(r=>r.networkId===egress.id).ipv4
 let disconnected=false
 try{
  await h.resources.disconnect(agent,egress);disconnected=true
  const proof=JSON.parse(await h.resources.exec(agent,['/release/tunnel-fixture','-probe-stdin'],{input:JSON.stringify({mode:'probe',targets:[frontIP+':8443',h.resources.ip(local,6)+':8081']})}));assert.deepEqual(proof.probes.map(p=>p.connected),[false,true]);assert.equal((await read(b)).status,200)
  await wait(2000)
  h.steps.push({step:'exact AgentA egress NIC removed: controller TCP unreachable, own target reachable, edgeB new request remains200',passed:true,interfaces:proof.interfaces,probes:proof.probes})
 }finally{if(disconnected)await h.resources.connect(agent,egress,5)}
 await online(h,'a');assert.deepEqual(await read(a),{status:200,bytes:1024,code:null});await writes()
 h.steps.push({step:'restored same egress interface permits new request; short outage may retain original socket',passed:true})
 const before=await management(h,'agents/'+h.sites.a.agent.id);assert.equal(before.status,200)
 await restart(h,'agent-a');await online(h,'a');assert.equal((await management(h,'agents/'+h.sites.a.agent.id)).body.data.generation,before.body.data.generation);assert.equal((await read(a)).status,200);assert.equal((await read(b)).status,200);await writes()
 await restart(h,'starter-control');await readyControl(h);await online(h,'a');await online(h,'b');assert.equal((await read(a)).status,200);assert.equal((await read(b)).status,200);await writes()
 h.steps.push({step:'both outbound agents reconnect after real controller restart; distinct target reads200 and original target write count stays1',passed:true})
 await streamProof(a);await streamProof(b);const bProgress=await b.evaluate(()=>({ws:window.tunnelStreams.wsCount,sse:window.tunnelStreams.sseCount}));await approve(h,{validateRegistration:true});const bAfter=await b.evaluate(()=>({ws:window.tunnelStreams.wsCount,sse:window.tunnelStreams.sseCount,closed:!!window.tunnelStreams.wsClosedAt||!!window.tunnelStreams.sseClosedAt}));assert.ok(!bAfter.closed&&bAfter.ws>bProgress.ws&&bAfter.sse>bProgress.sse);assert.equal((await read(a)).status,200);assert.equal((await read(b)).status,200);await writes()
 await streamProof(a);const row=await management(h,'agents/'+h.sites.a.agent.id);assert.equal(row.status,200)
 const old=JSON.parse(await fs.readFile(join(h.d.root,'private/tunnel-data/agent-a/credential.json'),'utf8')),started=Date.now();assert.equal((await management(h,'agents/'+row.body.data.id+'/revoke','POST',{version:row.body.data.version})).status,200)
 await online(h,'a',false);const revokedStreams=await endedBy(a,started);h.steps.push({step:'credential revoke stops existing real WS and SSE within10s',passed:true,metrics:revokedStreams});await oldGenerationRejected(h,agent,old.generation,started);assert.equal((await machine(h,'/api/starter/tunnel/agent/connect',{secret:old.secret,upgrade:true})).status,401);assert.equal((await read(a)).status,503);assert.equal((await read(b)).status,200)
 h.steps.push({step:'committed credential revoke closes old channel and reconnect401; unrelated edge remains usable',passed:true,generation:old.generation})
 await approve(h);assert.equal((await read(a)).status,200);await writes();assert.equal((await read(b)).status,200)
}
