// Owned loopback HTTP + existing Docker/process inspection seams only. No
// Docker, executable artifact, host route or real lifecycle acceptance here.
import {test} from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import http,{createServer} from 'node:http'
import {join} from 'node:path'
import {tmpdir} from 'node:os'
import {hash,write,uuid,run} from './runtime-env/core.mjs'
import {fixtureOwner} from './runtime-env/tunnel-identity.mjs'
import {TunnelResources} from './runtime-env/tunnel-resources.mjs'
import {probeExecutionSources} from './runtime-env/tunnel-lifecycle.mjs'

async function fixture(t){
 const root=await fs.mkdtemp(join(tmpdir(),'starter-source-probe-'));await fs.chmod(root,0o700);t.after(()=>fs.rm(root,{recursive:true}))
 const owner=fixtureOwner(),build={buildId:uuid(),source:{commit:'a'.repeat(40),sourceHash:hash('source')},manifest:{files:{'assets.json':hash('assets')}}}
 const d={root,task:'owned-http-unit',instanceId:uuid(),allocationId:uuid(),managerId:uuid(),tunnel:{runtimeOwner:owner,networks:[],containers:[],componentBuilds:{},origins:{control:'https://control.tunnel.test:8443',a:'https://edge-a.tunnel.test:8443',b:'https://edge-b.tunnel.test:8443'}}},actual=new Map(),events=[],config={runtimeEnvironments:{},origins:d.tunnel.origins},plans=new Map()
 for(const name of ['control','a','b']){
  const key='starter-'+name,network={key:name==='control'?'control':'edge-'+name,id:hash('network-'+key),name:'owned-'+key,subnet:'127.198.74.0/24'},ref={key,id:hash(key),name:key,task:d.task,managerId:d.managerId,allocationId:d.allocationId,imageReference:'unit-immutable-image',buildId:build.buildId,sourceHash:build.source.sourceHash,expectedNetworks:[network.id],networkAddresses:{[network.id]:'127.198.74.3'}}
  d.tunnel.networks.push(network);d.tunnel.containers.push(ref);d.tunnel.componentBuilds[key]=build
  actual.set(key,{Id:ref.id,Image:hash('image'),Config:{User:owner.uid+':'+owner.gid,Image:ref.imageReference},State:{Running:true,Pid:1001,StartedAt:'2026-12-15T00:00:00Z'}})
  config.runtimeEnvironments[name]={STARTER_LISTEN:'127.198.74.3:8080',STARTER_PUBLIC_URL:d.tunnel.origins[name]};plans.set(key,{environment:{values:{...config.runtimeEnvironments[name]}}})
 }
 await write(join(root,'private/tunnel/config.json'),config);d.tunnel.operatorConfigSHA256=hash(await fs.readFile(join(root,'private/tunnel/config.json')))
 const resources=new TunnelResources({save:async()=>{throw Error('metadata probe must not mutate registry')}},d);resources.materials={boundary:{plans}}
 let externalAttempt=false;const oldFailure=Object.assign(new Error('original external tool unavailable'),{exitCode:127})
 t.mock.method(resources,'inspectContainer',async ref=>{if(externalAttempt)throw oldFailure;events.push('inspect:'+ref.key);return structuredClone(actual.get(ref.key))})
 t.mock.method(resources,'inspectNetwork',async ref=>({Id:ref.id,Driver:'bridge',Internal:true,EnableIPv6:false,IPAM:{Config:[{Subnet:ref.subnet}]}}))
 t.mock.method(resources,'identity',async ref=>({hostOwner:owner,pid:actual.get(ref.key).State.Pid,startedAt:actual.get(ref.key).State.StartedAt}))
 t.mock.method(resources,'endpoints',async ref=>[{networkId:ref.expectedNetworks[0],ipv4:ref.networkAddresses[ref.expectedNetworks[0]],ipv6:null}])
 t.mock.method(resources,'exec',async()=>{externalAttempt=true;throw oldFailure})
 const metadata={instanceId:d.instanceId,buildId:build.buildId,sourceHash:build.source.sourceHash,revision:build.source.commit,assetManifestHash:build.manifest.files['assets.json']}
 const requests=[],sockets=new Set();let respond=(_req,res)=>{res.writeHead(200,{'content-type':'application/json'});res.end(JSON.stringify(metadata))}
 const allowedHosts=['control.tunnel.test:8443','edge-a.tunnel.test:8443','edge-b.tunnel.test:8443']
 const server=createServer((req,res)=>{requests.push({method:req.method,path:req.url,headers:req.headers});if(!allowedHosts.includes(req.headers.host)){res.writeHead(421);res.end();return}respond(req,res)})
 server.on('connection',socket=>{sockets.add(socket);socket.once('close',()=>sockets.delete(socket))})
 await new Promise((yes,no)=>{server.once('error',no);server.listen({host:'127.0.0.1',port:0,exclusive:true},yes)})
 t.after(async()=>{for(const socket of sockets)socket.destroy();await new Promise((yes,no)=>server.close(e=>e?no(e):yes()))})
 // Host 8080 is already in use. Translate ONLY at the HTTP transport boundary
 // to this owned ephemeral listener; production still has no configurable URL.
 const request=http.request;let transportError
 t.mock.method(http,'request',(options,callback)=>{
  if(transportError)throw transportError
  assert.equal(options.hostname,'127.198.74.3');assert.equal(options.port,8080);assert.equal(options.path,'/__starter/preview');assert.equal(options.agent,false);assert.deepEqual(options.proxyEnv,{});assert.equal(options.method,'GET');if(options.headers)assert.deepEqual(Object.keys(options.headers),['Host'])
  return request({...options,hostname:'127.0.0.1',port:server.address().port},callback)
 })
 return {root,d,resources,actual,metadata,requests,events,oldFailure,server,config,rawRequest:request,mock:t.mock,transportFailure:error=>{transportError=error},respond:fn=>{respond=fn}}
}
test('source producer reads exact owned execution metadata without an external command',async t=>{
 const f=await fixture(t),proofs=await probeExecutionSources(f.resources,f.d)
 assert.equal(proofs.length,3);assert.deepEqual(proofs.map(p=>p.component),['starter-control','starter-a','starter-b'])
 assert.equal(f.requests.length,3);assert.equal(f.resources.exec.mock.callCount(),0)
 for(const request of f.requests){assert.equal(request.method,'GET');assert.equal(request.path,'/__starter/preview');assert.deepEqual(Object.keys(request.headers).sort(),['connection','host']);assert.ok(['control.tunnel.test:8443','edge-a.tunnel.test:8443','edge-b.tunnel.test:8443'].includes(request.headers.host))}
 assert.ok(proofs.every(p=>p.sourceHash===f.metadata.sourceHash&&p.assetManifestHash===f.metadata.assetManifestHash))
})

test('fixed execution component, trusted receiver and actual ownership/endpoint must agree before HTTP',async t=>{
 for(const [name,change,pattern]of [
  ['component',f=>{f.d.tunnel.containers[0].key='browser'},/component/],
  ['ref owner',f=>{f.d.tunnel.containers[0].managerId=uuid()},/component/],
  ['listen config',async f=>{const config={runtimeEnvironments:{control:{STARTER_LISTEN:'http://foreign.invalid:8080/'}}};await write(join(f.root,'private/tunnel/config.json'),config);f.d.tunnel.operatorConfigSHA256=hash(await fs.readFile(join(f.root,'private/tunnel/config.json')))},/configuration|public origin/],
  ['material listen',f=>{f.resources.materials.boundary.plans.get('starter-control').environment.values.STARTER_LISTEN='127.198.74.4:8080'},/configuration|public origin/],
  ['IP',f=>{f.d.tunnel.containers[0].networkAddresses[f.d.tunnel.networks[0].id]='127.198.74.4'},/endpoint/],
  ['port',f=>{f.resources.materials.boundary.plans.get('starter-control').environment.values.STARTER_LISTEN='127.198.74.3:8081'},/endpoint/],
  ['network',f=>{f.d.tunnel.containers[0].expectedNetworks=[]},/endpoint/],
  ['actual endpoint',f=>{f.mock.method(f.resources,'endpoints',async()=>[{networkId:f.d.tunnel.networks[0].id,ipv4:'127.198.74.4',ipv6:null}])},/identity/],
  ['physical owner',f=>{f.mock.method(f.resources,'identity',async()=>({hostOwner:{uid:1,gid:1},pid:1001,startedAt:'2026-12-15T00:00:00Z'}))},/identity/],
  ['immutable image boundary',f=>{f.mock.method(f.resources,'inspectContainer',async()=>{throw f.oldFailure})},null]
 ])await t.test(name,async sub=>{
  const f=await fixture(sub);await change(f)
  if(name==='component'||name==='port')await assert.rejects(f.resources.executionMetadata(f.d.tunnel.containers[0]),pattern)
  else await assert.rejects(probeExecutionSources(f.resources,f.d),pattern|| (error=>error===f.oldFailure))
  assert.equal(f.requests.length,0);assert.equal(f.resources.exec.mock.callCount(),0)
 })
})
test('permanent metadata and HTTP response failures reject once without readiness retries',async t=>{
 for(const [name,response,pattern]of [
  ...['instanceId','revision','sourceHash','buildId','assetManifestHash'].map(key=>[key,(f,res)=>res.end(JSON.stringify({...f.metadata,[key]:'wrong-private-value'})),/Source\/Build/]),
  ['bad JSON',(_f,res)=>res.end('{not-json-private-value'),/JSON/],
  ['unknown field',(f,res)=>res.end(JSON.stringify({...f.metadata,secret:'not-for-report'})),/Source\/Build/],
  ['non-object',(_f,res)=>res.end('null'),/Source\/Build/],
  ['redirect',(_f,res)=>{res.writeHead(302,{location:'http://must-not-follow.invalid/private'});res.end()},/status\/type/],
  ['wrong type',(_f,res)=>{res.writeHead(200,{'content-type':'text/plain'});res.end('private')},/status\/type/],
  ['wrong status',(_f,res)=>{res.writeHead(503);res.end('private')},/status\/type/],
  ['oversize stream',(_f,res)=>{res.write(' '.repeat(4096));res.write(' '.repeat(4096));res.end('x')},/bytes/],
  ['interrupted response',(_f,res)=>{res.writeHead(200,{'content-length':999});res.end('x')},/interrupted/],
  ['oversize declared length',(_f,res)=>{res.writeHead(200,{'content-length':8193});res.end('x')},/bytes/]
 ])await t.test(name,async sub=>{
  const f=await fixture(sub);f.respond((_req,res)=>{res.setHeader('content-type','application/json; charset=utf-8');response(f,res)})
  await assert.rejects(probeExecutionSources(f.resources,f.d),error=>{assert.match(error.message,pattern);assert.doesNotMatch(error.message,/private|must-not-follow/);if(name==='bad JSON')assert.ok(error.cause instanceof SyntaxError);return true})
  assert.equal(f.requests.length,1);assert.equal(f.resources.exec.mock.callCount(),0)
 })
})
test('metadata read rejects replacement of physical identity or trusted Source pin during response',async t=>{
 for(const [name,replace]of [
  ['PID',f=>{f.actual.get('starter-control').State.Pid++}],
  ['StartedAt',f=>{f.actual.get('starter-control').State.StartedAt='2026-12-15T00:00:01Z'}],
  ['image',f=>{f.actual.get('starter-control').Image=hash('replacement')}],
  ['full ID',f=>{f.actual.get('starter-control').Id=hash('replacement')}],
  ['endpoint',f=>{f.d.tunnel.containers[0].networkAddresses[f.d.tunnel.networks[0].id]='127.198.74.4'}],
  ['Build',f=>{f.d.tunnel.componentBuilds['starter-control']=structuredClone(f.d.tunnel.componentBuilds['starter-control']);f.d.tunnel.componentBuilds['starter-control'].buildId=uuid()}]
 ])await t.test(name,async sub=>{
  const f=await fixture(sub);f.respond((_req,res)=>{replace(f);res.setHeader('content-type','application/json');res.end(JSON.stringify(f.metadata))})
  await assert.rejects(probeExecutionSources(f.resources,f.d),/identity|endpoint|pin/);assert.equal(f.requests.length,1)
 })
})
test('HTTP deadline, cancellation and original transport error stay failures with no fallback',async t=>{
 await t.test('three second deadline',async sub=>{
  const f=await fixture(sub);f.respond((_req,res)=>{res.writeHead(200,{'content-type':'application/json'});res.write('{')})
  const started=performance.now();await assert.rejects(probeExecutionSources(f.resources,f.d),/deadline/)
  assert.ok(performance.now()-started>=2900);assert.equal(f.requests.length,1)
 })
 await t.test('cancellation retains original reason',async sub=>{
  const f=await fixture(sub),controller=new AbortController(),reason=new Error('original private cancel')
  f.respond(()=>controller.abort(reason))
  await assert.rejects(f.resources.executionMetadata(f.d.tunnel.containers[0],{signal:controller.signal}),error=>error===reason)
  assert.equal(f.requests.length,1)
 })
 await t.test('transport cause identity',async sub=>{
  const f=await fixture(sub),reason=Object.assign(new Error('original private transport'),{code:'EACCES'})
  f.transportFailure(reason)
  await assert.rejects(probeExecutionSources(f.resources,f.d),error=>error===reason);assert.equal(f.resources.exec.mock.callCount(),0)
 })
})
test('manager metadata read ignores proxy environment and global agent',async t=>{
 const f=await fixture(t),restore=http.setGlobalProxyFromEnv({HTTP_PROXY:'http://127.0.0.1:1',NO_PROXY:''})
 t.after(restore)
 t.mock.method(http.globalAgent,'addRequest',()=>{throw Error('must not use global proxy agent')})
 const result=await probeExecutionSources(f.resources,f.d);assert.equal(result.length,3);assert.equal(f.requests.length,3)
})

test('only a real pre-response startup connection reset is retried inside original readiness',async t=>{
 const f=await fixture(t);let first=true
 f.respond((_req,res)=>{if(first){first=false;res.socket.destroy();return}res.setHeader('content-type','application/json');res.end(JSON.stringify(f.metadata))})
 const proof=await probeExecutionSources(f.resources,f.d);assert.equal(proof.length,3);assert.equal(f.requests.length,4);assert.equal(f.resources.exec.mock.callCount(),0)
})
test('transport failure and simultaneous physical change preserve original error without retry',async t=>{
 const f=await fixture(t),cause=Object.assign(new Error('original transport refusal'),{code:'ECONNREFUSED'});let reads=0
 f.mock.method(f.resources,'inspectContainer',async ref=>{reads++;if(reads>2)throw f.oldFailure;return structuredClone(f.actual.get(ref.key))})
 f.transportFailure(cause)
 await assert.rejects(probeExecutionSources(f.resources,f.d),error=>error===cause&&error.sourceIdentityFailure===f.oldFailure)
 assert.equal(f.requests.length,0);assert.equal(f.resources.inspectContainer.mock.callCount(),3)
})

test('cancelled read starts no HTTP and sealed original errors survive secondary identity failures',async t=>{
 const f=await fixture(t),controller=new AbortController(),reason=new Error('private pre-cancel');controller.abort(reason)
 await assert.rejects(f.resources.executionMetadata(f.d.tunnel.containers[0],{signal:controller.signal}),error=>error===reason)
 assert.equal(f.requests.length,0);assert.equal(f.resources.inspectContainer.mock.callCount(),0)
 const original=Object.freeze(Object.assign(new Error('sealed original transport'),{code:'EACCES'}));let reads=0
 f.transportFailure(original)
 f.mock.method(f.resources,'inspectContainer',async ref=>{reads++;if(reads>2)throw f.oldFailure;return structuredClone(f.actual.get(ref.key))})
 await assert.rejects(probeExecutionSources(f.resources,f.d),error=>error===original);assert.equal(f.requests.length,0)
})

// The child has its own bounded natural exit to keep the red test finite. A
// successful cancellation must wait for SIGTERM handling/close, not that exit.
async function blockedInspection(f,options,controller){
 const ready=join(f.root,'inspection-ready'),closed=join(f.root,'inspection-closed')
 const watcher=(await import('node:fs')).watch(f.root,(_event,name)=>{if(name==='inspection-ready'){watcher.close();controller.abort(new Error('owned inspection cancelled'))}})
 try{
  await run(process.execPath,['-e',`const fs=require('node:fs');const [ready,closed]=process.argv.slice(1);const natural=setTimeout(()=>{fs.writeFileSync(closed,'natural');process.exit(0)},500);process.once('SIGTERM',()=>{clearTimeout(natural);setTimeout(()=>{fs.writeFileSync(closed,'cancelled');process.exit(0)},80)});fs.writeFileSync(ready,'ready')`,ready,closed],{signal:options?.signal})
 }finally{watcher.close()}
}
test('local probe cancellation reaches front and back inspection and waits for its actual owned child close',async t=>{
 for(const phase of ['front','back'])await t.test(phase,async sub=>{
  const f=await fixture(sub),controller=new AbortController();let calls=0,primary
  f.mock.method(f.resources,'inspectNetwork',async(ref,options)=>{
   calls++
   if(calls===(phase==='front'?1:2))await blockedInspection(f,options,controller)
   return {Id:ref.id,Driver:'bridge',Internal:true,EnableIPv6:false,IPAM:{Config:[{Subnet:ref.subnet}]}}
  })
  f.mock.method(AbortSignal,'timeout',milliseconds=>{assert.equal(milliseconds,60000);return controller.signal})
  try{await probeExecutionSources(f.resources,f.d)}catch(error){primary=error}
  assert.equal(primary,controller.signal.reason);assert.equal(await fs.readFile(join(f.root,'inspection-closed'),'utf8'),'cancelled')
  assert.equal(f.requests.length,phase==='front'?0:1)
 })
})

test('owned HTTP rejects IP and foreign Host while producer sends each exact component authority',async t=>{
 const f=await fixture(t)
 for(const Host of ['127.198.74.3:8080','foreign.tunnel.test:8443']){
  const status=await new Promise((yes,no)=>{const req=f.rawRequest({hostname:'127.0.0.1',port:f.server.address().port,path:'/__starter/preview',headers:{Host},agent:false},res=>{res.resume();res.once('end',()=>yes(res.statusCode))});req.once('error',no);req.end()})
  assert.equal(status,421)
 }
 const proofs=await probeExecutionSources(f.resources,f.d);assert.equal(proofs.length,3)
 assert.deepEqual(f.requests.slice(2).map(r=>r.headers.host),['control.tunnel.test:8443','edge-a.tunnel.test:8443','edge-b.tunnel.test:8443'])
})
test('original component origin pins reject foreign, mismatched and late-changing configuration',async t=>{
 for(const [name,change,late]of [
  ['receiver origin',f=>{f.resources.materials.boundary.plans.get('starter-control').environment.values.STARTER_PUBLIC_URL='https://foreign.tunnel.test:8443'},false],
  ['wrong component',f=>{f.resources.materials.boundary.plans.get('starter-control').environment.values.STARTER_PUBLIC_URL=f.d.tunnel.origins.a},false],
  ['original origin',f=>{f.d.tunnel.origins.control='https://foreign.tunnel.test:8443'},false],
  ['receiver changed during HTTP',f=>{f.resources.materials.boundary.plans.get('starter-control').environment.values.STARTER_PUBLIC_URL=f.d.tunnel.origins.a},true],
  ['origin changed during HTTP',f=>{f.d.tunnel.origins.control=f.d.tunnel.origins.a},true],
  ['private config changed during HTTP',async f=>{f.config.runtimeEnvironments.control.STARTER_PUBLIC_URL=f.d.tunnel.origins.a;await write(join(f.root,'private/tunnel/config.json'),f.config);f.d.tunnel.operatorConfigSHA256=hash(await fs.readFile(join(f.root,'private/tunnel/config.json')))},true]
 ])await t.test(name,async sub=>{
  const f=await fixture(sub)
  if(late)f.respond((_req,res)=>{void Promise.resolve(change(f)).then(()=>{res.setHeader('content-type','application/json');res.end(JSON.stringify(f.metadata))})})
  else await change(f)
  await assert.rejects(probeExecutionSources(f.resources,f.d),/origin|configuration/)
  assert.equal(f.requests.length,late?1:0)
 })
})
test('all probe inspection calls receive the same operation cancellation signal',async t=>{
 const f=await fixture(t),controller=new AbortController()
 for(const method of ['inspectNetwork','inspectContainer','identity','endpoints']){
  const original=f.resources[method].bind(f.resources)
  f.mock.method(f.resources,method,(...args)=>{const options=args[method==='identity'?2:1];assert.equal(options?.signal,controller.signal);return original(...args)})
 }
 const metadata=await f.resources.executionMetadata(f.d.tunnel.containers[0],{signal:controller.signal});assert.deepEqual(metadata,f.metadata)
})
