import {registrationCommand} from './runtime-env/tunnel-registration.mjs'
import {test} from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {tmpdir} from 'node:os'
import {EventEmitter} from 'node:events'
import {hash,uuid} from './runtime-env/core.mjs'
import {execFileSync} from 'node:child_process'
import {fixtureOwner} from './runtime-env/tunnel-identity.mjs'
import {directorySeal} from './runtime-env/tunnel-lifecycle.mjs'
import {TunnelMaterials,readTunnelPrivate} from './runtime-env/tunnel-materials.mjs'
import {TunnelResources} from './runtime-env/tunnel-resources.mjs'
import {verifyHistoricalSourceMaterial,retirementStagedPublicMode} from './runtime-env/tunnel-mounts.mjs'
import {Environment} from './runtime-env/environment.mjs'
import {tunnelRoutes} from './runtime-env/tunnel-lifecycle.mjs'
import {referencedBuilds} from './runtime-env/retention.mjs'
import {retirementPath,readRetirementJournal,writeRetirementJournal,retirementGuard,retirementEffectiveState,retireStopTunnel,stopContainerWithoutEscalation,retirementSummary,verifyEndpointIdentity} from './runtime-env/tunnel-retirement.mjs'
import {previewTunnel} from './preview-tunnel.mjs'

const components=['browser','starter-control','starter-a','starter-b','pg-control','pg-a','pg-b','agent-a','agent-b','front','edge-tls-a','edge-tls-b','echo-a','echo-b']
const creationOrder=['pg-control','pg-a','pg-b','browser','starter-control','starter-a','starter-b','front','edge-tls-a','echo-a','agent-a','edge-tls-b','echo-b','agent-b']
const hex64=value=>hash(String(value)).repeat(2).slice(0,64)
const controlOrigin='https://control.example.test'

async function retirementFixture(t,{registrations=true,sourceMode=0o644,sealAgents=false,existingSealStop=false,lifecycleTransform=null}={}){
 const managerRoot=await fs.mkdtemp(join(tmpdir(),'starter-retirement-'));await fs.chmod(managerRoot,0o700);t.after(()=>fs.rm(managerRoot,{recursive:true,force:true}))
 const instanceId=uuid(),allocationId=uuid(),managerId=uuid(),datasetId=uuid(),buildId=uuid(),sourceCommit='a'.repeat(40),sourceHash='b'.repeat(64),artifactSHA='c'.repeat(64)
 const root=join(managerRoot,'instances',instanceId);await fs.mkdir(root,{recursive:true,mode:0o700});await fs.chmod(root,0o700)
 const privateDir=join(root,'private'),tunnelDir=join(privateDir,'tunnel'),componentsDir=join(root,'private/tunnel-components')
 await fs.mkdir(tunnelDir,{recursive:true,mode:0o700});await fs.chmod(privateDir,0o700);await fs.chmod(tunnelDir,0o700);await fs.mkdir(join(componentsDir,'browser'),{recursive:true,mode:0o700})
 const dataRoot=join(root,'private/tunnel-data');await fs.mkdir(dataRoot,{recursive:true,mode:0o700})
 const dirs={};for(const key of ['pg-control','pg-a','pg-b','agent-a','agent-b']){const dir=join(dataRoot,key);await fs.mkdir(dir,{recursive:true,mode:0o700});dirs[key]=await directorySeal(dir)}
 for(const key of ['pg-control','pg-a','pg-b']){const dir=join(dataRoot,key);await fs.mkdir(join(dir,'global'),{recursive:true,mode:0o700});await fs.writeFile(join(dir,'PG_VERSION'),'16\n',{mode:0o600});await fs.writeFile(join(dir,'global/pg_control'),'control-bytes',{mode:0o600})}
 const sourcePath='scripts/runtime-env/fetch-trusted.mjs',helper='// fixture helper\n'
 const worktree=join(root,'worktree');await fs.mkdir(join(worktree,'scripts/runtime-env'),{recursive:true,mode:0o700});await fs.chmod(join(worktree,'scripts'),0o700);await fs.chmod(join(worktree,'scripts/runtime-env'),0o700)
 await fs.writeFile(join(worktree,sourcePath),helper,{mode:sourceMode});await fs.chmod(join(worktree,sourcePath),sourceMode)
 const sourceManifest={path:sourcePath,mode:0o664,size:Buffer.byteLength(helper),sha256:hash(helper)}
 const stagedPath=join(componentsDir,'browser','fetch-trusted.mjs');await fs.writeFile(stagedPath,helper,{mode:retirementStagedPublicMode});await fs.chmod(stagedPath,retirementStagedPublicMode)
 const preflights=creationOrder.map((component,index)=>{
  const id=hex64('container-'+component)
  const files=component==='browser'?[{name:'fetch-trusted.mjs',id:'source:fetch-trusted',owner:'public',kind:'source',uid:process.getuid(),gid:process.getgid(),mode:retirementStagedPublicMode,sha256:hash(helper)},{name:'cdp.json',id:'config:browser-cdp',owner:'browser',kind:'config',uid:process.getuid(),gid:process.getgid(),mode:retirementStagedPublicMode,sha256:hex64('cdp-proof')}]:[]
  const bindings=component.startsWith('pg-')?[{type:'bind',source:join(dataRoot,component),target:'/var/lib/postgresql/data',rw:true}]:[]
  return {component,containerId:id,status:'passed-before-start',files,bindings,environmentSHA256:hex64('env-'+component),environmentKeys:[],resourceIds:[]}
 })
 const credentialPins={};for(const key of ['agent-a','agent-b']){const agentId=uuid(),generation=key==='agent-a'?3:2;const credentialHash=hex64('cred-'+key);credentialPins[key]={agentId,generation,sha256:hex64('sha-'+key),credentialHash,device:1,inode:key==='agent-a'?11:12};const cdir=join(dataRoot,key);await fs.writeFile(join(cdir,'credential.json'),JSON.stringify({format:'starter-edge-credential/v1',controlOrigin,agentId,generation,secret:'A'.repeat(43)}),{mode:0o600});await fs.chmod(join(cdir,'credential.json'),0o600)}
 const network={key:'control',id:hex64('network-control'),name:'net-control',subnet:'172.20.0.0/24'}
 const network2={key:'egress-b',id:hex64('network-egress-b'),name:'net-egress-b',subnet:'172.21.0.0/24'}
 const refIp=index=>'172.20.0.'+(index+2)
 const ref2Ip=index=>'172.21.0.'+(index+2)
 const containers=creationOrder.map((component,index)=>{
  const id=hex64('container-'+component),nets=component==='agent-b'?[network,network2]:[network]
  const addresses=Object.fromEntries(nets.map(net=>[net.id,net===network2?ref2Ip(index):refIp(index)]))
  return {key:component,id,containerId:id,name:'starter-tn-'+component,phase:'started',task:'starter-retirement-task',managerId,allocationId,buildId,sourceHash,expectedNetworks:nets.map(net=>net.id),networkAddresses:addresses,recipe:{commandSHA256:hex64('cmd-'+component),bindingsSHA256:hex64('bind-'+component),environment:{}}}
 })
 const componentBuilds=Object.fromEntries(creationOrder.map(key=>[key,{buildId,artifactSHA256:artifactSHA,source:{commit:sourceCommit,sourceHash},releaseDirectory:join(root,'release')}]))
 const build={buildId,artifactSHA256:artifactSHA,source:{commit:sourceCommit,sourceHash,dirty:false,files:[sourceManifest]},releaseDirectory:join(root,'release'),manifest:{files:{},migrations:{}}}
 const sourceFiles=[sourceManifest]
 const buildArtifact={...build,source:{...build.source,files:sourceFiles}}
 const lifecycle={
  format:'starter-tunnel-lifecycle/v1',instanceId,allocationId,datasetId,directories:dirs,
  databases:{control:{systemIdentifier:'100',objectIdentity:'oid-control',ledgerSHA256:'d'.repeat(64),grantsChecked:true},a:{systemIdentifier:'101',objectIdentity:'oid-a',ledgerSHA256:'d'.repeat(64),grantsChecked:true},b:{systemIdentifier:'102',objectIdentity:'oid-b',ledgerSHA256:'d'.repeat(64),grantsChecked:true}},
  agents:sealAgents?Object.fromEntries(['agent-a','agent-b'].map(key=>[key,{started:true,credential:{...credentialPins[key],secret:undefined}}])):{},
  stop:existingSealStop?{operationId:uuid(),source:{commit:sourceCommit,sourceHash,dirty:false},buildId}:null
 }
 if(lifecycleTransform)await lifecycleTransform(lifecycle)
 const writePrivate=async(name,value)=>{const file=join(tunnelDir,name);await fs.writeFile(file,typeof value==='string'?value:JSON.stringify(value,null,2)+'\n',{mode:0o600});await fs.chmod(file,0o600);return hash(await readTunnelPrivate(file))}
 await writePrivate('config.json',{})
 const lifecycleRaw=JSON.stringify(lifecycle,null,2)+'\n';await fs.writeFile(join(tunnelDir,'lifecycle.json'),lifecycleRaw,{mode:0o600});await fs.chmod(join(tunnelDir,'lifecycle.json'),0o600)
 await writePrivate('materials.json',{format:'starter-tunnel-material-provenance/v1',instanceId,allocationId,materials:[],secretResources:[],plans:[]})
 await writePrivate('runtime-sources.json',{format:'starter-tunnel-runtime-sources/v1',instanceId,allocationId,secrets:[],environments:[]})
 if(registrations){const commands=[];for(const key of ['agent-a','agent-b'])commands.push({id:uuid(),component:key,containerId:containers.find(c=>c.key===key).id,command:registrationCommand(credentialPins[key].agentId,controlOrigin),environmentKeys:[],inputSHA256:null,exit:0,outputSHA256:hex64('register-'+key),milliseconds:10});await writePrivate('commands.json',commands)}
 const d={format:'starter-environment/v1',instanceId,allocationId,managerId,task:'starter-retirement-task',root,worktree,slot:31601,mode:'preview',targetKind:'tunnel-topology',state:'ready',fixture:'tunnel-local/v1',source:{commit:sourceCommit,sourceHash,dirty:false},build,readiness:{local:'ready',public:'not-configured'},dataset:{datasetId},tunnel:{authentication:'local',runtimeOwner:fixtureOwner(),origins:{control:'https://control.example.test',a:'https://a.example.test',b:'https://b.example.test'},containers,networks:[network,network2],preflights,componentBuilds,fixtureBuild:componentBuilds.browser,lifecycleSHA256:hash(lifecycleRaw),operatorConfigSHA256:hash(await readTunnelPrivate(join(tunnelDir,'config.json'))),materialsSHA256:hash(await readTunnelPrivate(join(tunnelDir,'materials.json'))),runtimeSourcesSHA256:hash(await readTunnelPrivate(join(tunnelDir,'runtime-sources.json'))),readiness:{url:'configured',processes:'ready',static:'not-checked',smoke:'not-run'}}}
 if(registrations){d.tunnel.registrations=Object.fromEntries(['agent-a','agent-b'].map(key=>[key,{instanceId,allocationId,component:key,containerId:containers.find(c=>c.key===key).id,credential:credentialPins[key]}]));d.tunnel.startedAgents=Object.fromEntries(['agent-a','agent-b'].map(key=>[key,{agentId:credentialPins[key].agentId,generation:credentialPins[key].generation}]))}
 const states=new Map(creationOrder.map((component,index)=>{
  const actualNets=component==='agent-b'?[network2,network]:[network]
  const Networks={}
  for(const net of actualNets){const ip=net===network2?ref2Ip(index):refIp(index);Networks[net.name]={NetworkID:net.id,IPAddress:ip,GlobalIPv6Address:'',IPv6Gateway:'',IPAMConfig:{IPv4Address:ip}}}
  const actual={Id:hex64('container-'+component),State:{Running:true,Pid:4000+index,StartedAt:'2026-01-01T00:00:00Z',FinishedAt:''},Config:{Labels:{task:d.task,purpose:'tunnel-acceptance','starter.manager':managerId,'starter.allocation':allocationId,'starter.instance':instanceId},Image:artifactSHA,User:'1000:1000'},Image:artifactSHA,Mounts:[],NetworkSettings:{Networks}}
  return [component,{actual,identity:{component,phase:component==='browser'?'ready':'started',pid:actual.State.Pid,startedAt:actual.State.StartedAt,hostOwner:fixtureOwner()}}]
 }))
 const markStopped=state=>{state.actual.State.Running=false;state.actual.State.Pid=0;state.actual.State.FinishedAt='2026-01-01T00:01:00Z';for(const net of Object.values(state.actual.NetworkSettings.Networks))net.IPAddress=''}
 const ops={restoreCalls:0,liveDatabaseCalls:0,stopCalls:0,saveCalls:0,execCalls:0,failSaveOn:new Set(),failSaveAfter:null,stopHook:null}
 const materials={boundary:{retained:async()=>{}}}
 const endpointAdapter=Object.create(TunnelResources.prototype)
 endpointAdapter.inspectContainer=async ref=>structuredClone(states.get(ref.key).actual)
 const fakeResources={
  inspectNetwork:async net=>{if(!net.id)throw Error('bad network');return {Id:net.id,Name:net.name,Driver:'bridge',Internal:true,IPAM:{Config:[{Subnet:net.subnet}]}}},
  inspectContainer:async ref=>structuredClone(states.get(ref.key).actual),
  endpoints:async (ref,options)=>endpointAdapter.endpoints(ref,options),
  identity:async (ref,phase)=>{ops.execCalls++;return structuredClone({...states.get(ref.key).identity,phase})},
  published:async()=>{},
  exec:async(ref,args,{input}={})=>{ops.execCalls++;if(args[0]==='test')return Buffer.alloc(0);if(args[0]==='psql'){const m=String(input).match(/a\.id='([0-9a-f-]{36})'/);if(m){const key=Object.keys(credentialPins).find(k=>credentialPins[k].agentId===m[1]);if(key)return Buffer.from(String(credentialPins[key].generation)+':'+credentialPins[key].credentialHash)}throw Error('unexpected psql')}throw Error('unexpected exec')}
 }
 const deps={
  loadArtifactImpl:async()=>structuredClone(buildArtifact),
  materialsFactory:()=>({restore:async options=>{ops.restoreCalls++;const pins=options.sourcePins||{'source:fetch-trusted':{id:'source:fetch-trusted',component:'browser',name:'fetch-trusted.mjs',sourcePath,sourceManifest:{...sourceManifest},material:{id:'source:fetch-trusted',owner:'public',kind:'source',path:join(worktree,sourcePath),sha256:sourceManifest.sha256,bytes:sourceManifest.size,mode:sourceManifest.mode},preflight:{component:'browser',name:'fetch-trusted.mjs',id:'source:fetch-trusted',owner:'public',kind:'source',uid:process.getuid(),gid:process.getgid(),mode:retirementStagedPublicMode,sha256:sourceManifest.sha256},staged:{path:stagedPath,mode:retirementStagedPublicMode,sha256:sourceManifest.sha256,bytes:sourceManifest.size},classification:'staged-mode-normalized'}};if(options.onSourcePins)await options.onSourcePins(structuredClone(pins));return materials}}),
  resourcesFactory:()=>fakeResources,
  liveDatabases:async()=>{ops.liveDatabaseCalls++;return structuredClone(lifecycle.databases)},
  credentialSealImpl:async (x,key)=>structuredClone(credentialPins[key]),
  stopContainer:async (resources,ref)=>{ops.stopCalls++;const state=states.get(ref.key);if(ops.stopHook){const result=await ops.stopHook({component:ref.key,ref,state,resources,ops});if(result)return result}markStopped(state);return {status:'stopped',cancelled:false,signalsSent:[]}},
  waitMs:50,cancelGraceMs:10
 }
 const manager={saved:[],save:async value=>{ops.saveCalls++;if(ops.failSaveOn.has(ops.saveCalls))throw Error('projection-save-failed');if(ops.failSaveAfter!==null&&ops.saveCalls>ops.failSaveAfter)throw Error('projection-save-failed');manager.saved.push(structuredClone(value))}}
 await fs.mkdir(join(root,'private'),{recursive:true,mode:0o700});await fs.chmod(join(root,'private'),0o700)
 await fs.writeFile(join(root,'private/control.json'),JSON.stringify(d,null,2)+'\n',{mode:0o600});await fs.chmod(join(root,'private/control.json'),0o600)
 await fs.writeFile(join(root,'environment.json'),JSON.stringify(d,null,2)+'\n',{mode:0o600});await fs.chmod(join(root,'environment.json'),0o600)
 await fs.writeFile(join(managerRoot,'registry.json'),JSON.stringify({format:'starter-registry/v1',managerId,task:d.task,slots:[d.slot],instances:[{instanceId,allocationId,worktree:d.worktree,slot:d.slot,mode:'preview'}]},null,2)+'\n',{mode:0o600});await fs.chmod(join(managerRoot,'registry.json'),0o600)
 return {managerRoot,root,worktree,d,deps,manager,states,ops,credentialPins,lifecycleRaw,preflights,network,network2,components,markStopped}
}

test('F1 initial journal write with descriptor projection failure leaves ready descriptor but journal is single truth and resumable; explicit operation required',async t=>{
 const f=await retirementFixture(t,{existingSealStop:true})
 f.ops.failSaveOn.add(1)
 let operationId
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{deps:f.deps}),error=>{operationId=error.retirementOperation;return error.message==='projection-save-failed'&&/^[a-f0-9-]{36}$/.test(error.retirementOperation)})
 const journal=await readRetirementJournal(f.d)
 assert.equal(journal.state,'stopping');assert.equal(journal.operationId,operationId)
 assert.equal(f.d.state,'ready');assert.equal(f.ops.stopCalls,0)
 assert.equal(await retirementEffectiveState(f.d),'retiring')
 await assert.rejects(()=>retirementGuard(f.d),/retirement active/)
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{deps:f.deps}),/explicit same operation required/)
 const result=await retireStopTunnel(f.manager,f.d,{operation:journal.operationId,deps:f.deps})
 assert.equal(result.status,'retired-stopped');assert.equal(f.d.state,'retired-stopped')
 assert.equal(f.ops.liveDatabaseCalls,1,'resume must not run stopped-PG SQL')
})

test('F1 stopped container before progress and all-stopped before final projection reconcile without stopped PID/SQL and remain fail closed on journal failure',async t=>{
 const f=await retirementFixture(t)
 // First stop physically stops one component and throws before progress can be written.
 let failed=false,reconciledKey=null
 f.ops.stopHook=async ({component,state})=>{if(!failed){failed=true;reconciledKey=component;f.markStopped(state);throw Error('stop-return-lost')}return null}
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{deps:f.deps}),/stop-return-lost/)
 const journal=await readRetirementJournal(f.d)
 assert.equal(journal.progress[reconciledKey],undefined)
 assert.equal(journal.state,'stopping')
 // resume with exact op reconciles browser and finishes; no live SQL, no stopped PID identity call
 const result=await retireStopTunnel(f.manager,f.d,{operation:journal.operationId,deps:f.deps})
 assert.equal(result.status,'retired-stopped')
 assert.equal(f.ops.liveDatabaseCalls,1)
 const saved=await readRetirementJournal(f.d)
 assert.equal(saved.progress[reconciledKey].status,'stopped');assert.equal(saved.progress[reconciledKey].reconciled,true)
 assert.ok(saved.progress[reconciledKey].finishedAt)
 assert.equal(saved.postStop.postStopLogicalRestoreVerified,false)
 })

test('F1 final descriptor projection failure remains journal-complete and idempotent resume succeeds without another stop',async t=>{
 const f=await retirementFixture(t)
 f.ops.failSaveOn.add(2)
 let operationId
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{deps:f.deps}),error=>{operationId=error.retirementOperation;return error.message==='projection-save-failed'&&/^[a-f0-9-]{36}$/.test(operationId)})
 const journal=await readRetirementJournal(f.d)
 assert.equal(journal.state,'completed');assert.equal(f.d.state,'retiring')
 assert.equal(f.ops.liveDatabaseCalls,1)
 const stops=f.ops.stopCalls
 const result=await retireStopTunnel(f.manager,f.d,{operation:operationId,deps:f.deps})
 assert.equal(result.status,'retired-stopped');assert.equal(f.ops.stopCalls,stops)
 assert.equal(f.d.state,'retired-stopped')
 const repeated=await retireStopTunnel(f.manager,f.d,{operation:operationId,deps:f.deps})
 assert.deepEqual(repeated,result);assert.equal(f.ops.stopCalls,stops)
})

test('F1 journal write failure after stop is never silent success and resumes safely',async t=>{
 const f=await retirementFixture(t),dir=join(f.root,'private/tunnel')
 let locked=false
 f.ops.stopHook=async ({state})=>{f.markStopped(state);if(!locked){locked=true;await fs.chmod(dir,0o500)}return {status:'stopped',cancelled:false,signalsSent:[]}}
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{deps:f.deps}),/EACCES|permission/i)
 await fs.chmod(dir,0o700)
 const journal=await readRetirementJournal(f.d)
 assert.equal(journal.state,'stopping')
 assert.equal(journal.progress[components.find(key=>f.states.get(key).actual.State.Running===false)] ?? null,null)
 const result=await retireStopTunnel(f.manager,f.d,{operation:journal.operationId,deps:f.deps})
 assert.equal(result.status,'retired-stopped');assert.equal(f.ops.liveDatabaseCalls,1)
})

test('F3 non-escalating stop helper uses docker stop --time -1 with bounded joined client wait and never fallback-kills container',async t=>{
 const make=(onKill)=>{const calls=[];const child=new EventEmitter();child.kill=signal=>{calls.push(signal);onKill?.(signal,child)};return {child,calls,spawn:(cmd,args,opts)=>{child.args=args;child.cmd=cmd;child.opts=opts;return child}}}
 let running=true
 const resources={inspectContainer:async()=>running?{Id:'a'.repeat(64),State:{Running:true,Pid:123,StartedAt:'t'},Config:{}}:{Id:'a'.repeat(64),State:{Running:false,Pid:0,StartedAt:'t',FinishedAt:'u'},Config:{}}}
 const result=await stopContainerWithoutEscalation(resources,{id:'a'.repeat(64)},{waitMs:100,cancelGraceMs:10,spawnImpl:(cmd,args,opts)=>{running=true;const m=make((signal,child)=>{running=false;process.nextTick(()=>child.emit('close',0,null))});m.spawn(cmd,args,opts);process.nextTick(()=>{running=false;m.child.emit('close',0,null)});return m.child}})
 assert.equal(result.status,'stopped');assert.deepEqual(result.signalsSent,[])
 // Deadline path: child closes on SIGINT; state still running => pending, no SIGKILL.
 running=true
 const timeout=make((signal,child)=>{if(signal==='SIGINT')process.nextTick(()=>child.emit('close',null,'SIGINT'))})
 const pending=await stopContainerWithoutEscalation(resources,{id:'a'.repeat(64)},{waitMs:5,cancelGraceMs:20,spawnImpl:(cmd,args,opts)=>{timeout.spawn(cmd,args,opts);return timeout.child}})
 assert.equal(pending.status,'pending');assert.deepEqual(timeout.calls,['SIGINT']);assert.equal(timeout.child.cmd,'docker');assert.deepEqual(timeout.child.args,['stop','--time','-1','a'.repeat(64)])
 assert.notEqual(timeout.spawn,undefined)
 // Stubborn CLI receives only client signals and closes; still pending (never docker kill/rm).
 running=true
 const stubborn=make((signal,child)=>{if(signal==='SIGKILL')process.nextTick(()=>child.emit('close',null,'SIGKILL'))})
 const stuck=await stopContainerWithoutEscalation(resources,{id:'a'.repeat(64)},{waitMs:5,cancelGraceMs:5,spawnImpl:(cmd,args,opts)=>{stubborn.spawn(cmd,args,opts);return stubborn.child}})
 assert.equal(stuck.status,'pending');assert.deepEqual(stubborn.calls,['SIGINT','SIGTERM','SIGKILL'])
 assert.equal(stubborn.child.args[2],'-1')
})

test('F3 pending stop records journal and requires explicit same-operation resume, then completes without silent success',async t=>{
 const f=await retirementFixture(t)
 let pendingOnce=true
 f.deps.stopContainer=async (resources,ref)=>{f.ops.stopCalls++;if(pendingOnce){pendingOnce=false;return {status:'pending',cancelled:true,signalsSent:['SIGINT'],timedOut:true}}const s=f.states.get(ref.key);f.markStopped(s);return {status:'stopped',cancelled:false,signalsSent:[]}}
 const pending=await retireStopTunnel(f.manager,f.d,{deps:f.deps})
 assert.equal(pending.status,'retirement-pending');assert.ok(pending.pending);assert.equal(pending.state,'retiring')
 const journal=await readRetirementJournal(f.d)
 assert.equal(journal.state,'stopping');assert.equal(journal.pending.classification,'non-escalating stop pending; explicit same-operation resume required')
 assert.notEqual(f.d.state,'retired-stopped')
 const result=await retireStopTunnel(f.manager,f.d,{operation:journal.operationId,deps:f.deps})
 assert.equal(result.status,'retired-stopped');assert.equal(f.ops.liveDatabaseCalls,1)
})

test('F4 preflight saves real DB proof, completion claims only retained stopped state, PG marker loss blocks completion and existing failed-stop lifecycle stays byte-identical',async t=>{
 const f=await retirementFixture(t,{sealAgents:true,existingSealStop:true})
 const beforeLifecycle=await fs.readFile(join(f.root,'private/tunnel/lifecycle.json'))
 const result=await retireStopTunnel(f.manager,f.d,{deps:f.deps})
 const afterLifecycle=await fs.readFile(join(f.root,'private/tunnel/lifecycle.json'))
 assert.equal(hash(afterLifecycle),hash(beforeLifecycle),'existing failed-stop lifecycle seal must stay read-only')
 const journal=await readRetirementJournal(f.d)
 assert.equal(f.ops.liveDatabaseCalls,1)
 assert.equal(journal.databases.control.systemIdentifier,'100');assert.equal(journal.databases.control.grantsChecked,true)
 assert.equal(journal.postStop.postStopLogicalRestoreVerified,false);assert.equal(journal.postStop.realmProof,'not-observed')
 assert.equal(result.realmProof,'not-observed');assert.equal(result.postStopLogicalRestoreVerified,false)
 assert.equal(journal.preflights.browser.files.length,2)
 // Marker loss fails finalization before complete receipt; no silent success.
 const g=await retirementFixture(t)
 await fs.rm(join(g.root,'private/tunnel-data','pg-control','PG_VERSION'))
 await assert.rejects(()=>retireStopTunnel(g.manager,g.d,{deps:g.deps}),/PG marker files missing/)
 const partial=await readRetirementJournal(g.d)
 assert.equal(partial.state,'stopping');assert.equal(partial.postStop,undefined)
})

test('F2 historical source material verifier binds manifest/material/staged/preflight/actual bytes and role modes without mode-only authorization',async t=>{
 const f=await retirementFixture(t)
 const sourcePath='scripts/runtime-env/fetch-trusted.mjs',path=join(f.worktree,sourcePath),helper=await fs.readFile(path),manifest=f.d.build.source.files.find(file=>file.path===sourcePath)
 const browserProof=f.preflights.find(proof=>proof.component==='browser')
 const base={id:'source:fetch-trusted',owner:'public',kind:'source',path,bytes:helper,mode:retirementStagedPublicMode,sourceFiles:[{...manifest}],preflights:[structuredClone(browserProof)]}
 const ok=await verifyHistoricalSourceMaterial(f.d,base)
 assert.equal(ok.material.mode,0o664);assert.equal(ok.proof.classification,'staged-mode-normalized')
 // exact original source mode also accepted
 await fs.chmod(path,0o664)
 const exact=await verifyHistoricalSourceMaterial(f.d,{...base,mode:0o664})
 assert.equal(exact.proof.classification,'exact-source-mode')
 await fs.chmod(path,0o644)
 for(const [name,mutate,pattern] of [
  ['content drift',value=>{value.bytes=Buffer.from(helper.toString()+'changed')},/bytes drift/],
  ['abnormal live mode',value=>{value.mode=0o600},/live mode/],
  ['missing source manifest',value=>{value.sourceFiles=[]},/source manifest/],
  ['changed source manifest pin',value=>{value.sourceFiles=[{...manifest,sha256:hex64('other')}]},/staged material proof mismatch/],
  ['missing preflight',value=>{value.preflights=[]},/preflight proof missing/],
  ['wrong staged recipe mode',value=>{value.preflights[0].files[0].mode=0o664},/staged material proof mismatch/],
  ['missing staged recipe',value=>{value.preflights[0].files=[]},/staged material proof missing/]
 ])await t.test(name,async()=>{const value={...base,sourceFiles:[{...manifest}],preflights:[structuredClone(browserProof)]};mutate(value);await assert.rejects(()=>verifyHistoricalSourceMaterial(f.d,value),pattern)})
 await t.test('staged bytes drift',async()=>{const p=join(f.root,'private/tunnel-components/browser/fetch-trusted.mjs');await fs.appendFile(p,'x');await assert.rejects(()=>verifyHistoricalSourceMaterial(f.d,base),/staged source file bytes mismatch/);await fs.writeFile(p,helper,{mode:retirementStagedPublicMode});await fs.chmod(p,retirementStagedPublicMode)})
 await t.test('mount replacement/readonly change',async()=>{
  const g=await retirementFixture(t)
  g.d.tunnel.preflights.find(proof=>proof.component==='browser').bindings=[{type:'bind',source:join(g.root,'private/tunnel-components','browser'),target:'/fixture',rw:false}]
  const materials={boundary:{retained:async(component,actual,proof)=>{if(component==='browser'){const expected=g.d.tunnel.preflights.find(p=>p.component==='browser').bindings;const actualBindings=(actual.Mounts||[]).filter(m=>m.Type==='bind').map(m=>({source:m.Source,target:m.Destination,rw:m.RW}));if(JSON.stringify(actualBindings)!==JSON.stringify(expected))throw Error('actual Docker mount differs from plan')}}}}
  // Replace actual mount before initial preflight: must fail before any stop.
  g.states.get('browser').actual.Mounts=[{Type:'bind',Source:join(g.root,'private/tunnel-data'),Destination:'/fixture',RW:false}]
  const realDeps={...g.deps,materialsFactory:()=>{const original=g.deps.materialsFactory();return {restore:async options=>{const m=await original.restore(options);return {boundary:materials.boundary}}}}}
  await assert.rejects(()=>retireStopTunnel(g.manager,g.d,{deps:realDeps}),/mount differs|restore should not be reached/)
  assert.equal(g.ops.stopCalls,0)
 })
})

test('provenance missing rejects old18290-style allocation without journal, stop, SQL or descriptor mutation',async t=>{
 const f=await retirementFixture(t,{registrations:false})
 const lifecycle=await fs.readFile(join(f.root,'private/tunnel/lifecycle.json'))
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{deps:f.deps}),/registration-provenance-unknown/)
 assert.equal(await fs.readFile(retirementPath(f.d)).then(()=>true,()=>false),false)
 assert.equal(f.ops.stopCalls,0);assert.equal(f.ops.liveDatabaseCalls,0);assert.equal(f.ops.saveCalls,0)
 assert.equal(hash(await fs.readFile(join(f.root,'private/tunnel/lifecycle.json'))),hash(lifecycle))
})

test('Environment guards reject every mutator and GC protects retired referenced builds while routes/status report journal truth',async t=>{
 const f=await retirementFixture(t)
 await retireStopTunnel(f.manager,f.d,{deps:f.deps})
 const journal=await readRetirementJournal(f.d)
 // Build a real manager root containing the completed descriptor/journal in its instance root.
 const managerRoot=await fs.mkdtemp(join(tmpdir(),'starter-retirement-env-'));await fs.chmod(managerRoot,0o700);t.after(()=>fs.rm(managerRoot,{recursive:true,force:true}))
 const instanceId=uuid(),allocationId=uuid(),managerId=uuid();const root=join(managerRoot,'instances',instanceId);await fs.mkdir(join(root,'private'),{recursive:true,mode:0o700});await fs.chmod(join(root,'private'),0o700)
 const migrated=structuredClone(f.d);migrated.instanceId=instanceId;migrated.allocationId=allocationId;migrated.managerId=managerId;migrated.root=root;migrated.worktree=f.worktree
 const j=structuredClone(journal);j.instanceId=instanceId;j.allocationId=allocationId;j.root=root
 await fs.writeFile(join(root,'private/tunnel-retirement.json'),'x').catch(()=>{})
 await fs.mkdir(join(root,'private/tunnel'),{recursive:true,mode:0o700});await fs.chmod(join(root,'private/tunnel'),0o700)
 await fs.writeFile(join(root,'private/tunnel/retirement.json'),JSON.stringify(j,null,2)+'\n',{mode:0o600});await fs.chmod(join(root,'private/tunnel/retirement.json'),0o600)
 await fs.writeFile(join(root,'private/control.json'),JSON.stringify(migrated),{mode:0o600});await fs.chmod(join(root,'private/control.json'),0o600)
 await fs.writeFile(join(managerRoot,'registry.json'),JSON.stringify({format:'starter-registry/v1',managerId,task:migrated.task,slots:[migrated.slot],instances:[{instanceId,allocationId,worktree:migrated.worktree,slot:migrated.slot,mode:'preview'}]},null,2)+'\n',{mode:0o600});await fs.chmod(join(managerRoot,'registry.json'),0o600)
 // Build payloads: one journal-referenced, one unreferenced.
 const referenced=j.referencedBuildIds[0]||uuid(),unreferenced=uuid();await fs.mkdir(join(root,'builds'),{mode:0o700})
 for(const id of [referenced,unreferenced]){const dir=join(root,'builds',id);await fs.mkdir(dir,{mode:0o700});await fs.writeFile(join(dir,'state.json'),JSON.stringify({buildId:id,state:'built',source:{sourceHash:'a'.repeat(64)},artifactSHA256:'b'.repeat(64)}),{mode:0o600})}
 j.referencedBuildIds=[referenced];await fs.writeFile(join(root,'private/tunnel/retirement.json'),JSON.stringify(j,null,2)+'\n',{mode:0o600})
 const env=new Environment(managerRoot)
 for(const [name,fn] of [
  ['stop',()=>env.stop(instanceId)],['recover',()=>env.recover(instanceId)],['destroy',()=>env.destroy(instanceId,allocationId)],
  ['refresh',()=>env.refresh(instanceId)],['smoke',()=>env.smoke(instanceId)],['acceptFixture',()=>env.acceptFixture(instanceId,'sha')],
  ['reset',()=>env.reset(instanceId,'roles-basic','sha')],['recoverReset',()=>env.recoverReset(instanceId,'sha')],
  ['purgeDataset',()=>env.purgeDataset(instanceId,uuid(),allocationId)],['migrate',()=>env.migrate(instanceId,'sha')]
 ])await t.test('mutator '+name,async()=>{await assert.rejects(fn,/retirement active/)})
 const routes=await env.routes(instanceId);assert.equal(routes.state,'retired-stopped');assert.equal(routes.retirement.realmProof,'not-observed');assert.equal(routes.retirement.postStopLogicalRestoreVerified,false)
 const statuses=await env.status(instanceId);assert.equal(statuses[0].state,'retired-stopped')
 const gc=await env.gc({dryRun:true});const buildCandidates=gc.filter(item=>item.kind==='build-payload').map(item=>item.buildId)
 assert.equal(buildCandidates.includes(unreferenced),true);assert.equal(buildCandidates.includes(referenced),false)
 const refs=referencedBuilds([{build:{buildId:uuid()},tunnel:{retirement:{referencedBuildIds:[referenced]}}}])
 assert.equal(refs.has(referenced),true)
 // CLI retires through the same Environment action with finite output (fake manager owner preserves interface).
 let called=null
 const cliManager={init:async()=>{},select:async()=>migrated,retireStop:async(id,allocation,operation)=>{called={id,allocation,operation};return {format:'starter-tunnel-retirement/v1',status:'retirement-pending',operationId:operation,state:'retiring',pending:{component:'front'}}}}
 const cli=await previewTunnel(['retire-stop','--instance',instanceId,'--allocation',allocationId,'--operation',j.operationId],cliManager)
 assert.equal(cli.status,'retirement-pending');assert.deepEqual(called,{id:instanceId,allocation:allocationId,operation:j.operationId})
})


test('concurrent Environment.retireStop is serialized by existing owner lock, stops each component once and duplicate requires same operation',async t=>{
 const f=await retirementFixture(t)
 const env=new Environment(f.managerRoot)
 const calls=[env.retireStop(f.d.instanceId,f.d.allocationId,null,{...f.deps}),new Promise(resolve=>setTimeout(resolve,20)).then(()=>env.retireStop(f.d.instanceId,f.d.allocationId,null,{...f.deps}))]
 const results=await Promise.allSettled(calls)
 const fulfilled=results.filter(item=>item.status==='fulfilled')
 const rejected=results.filter(item=>item.status==='rejected')
 assert.equal(fulfilled.length,1);assert.equal(fulfilled[0].value.status,'retired-stopped')
 assert.equal(rejected.length,1);assert.match(rejected[0].reason.message,/explicit same operation required|retirement active|lock unavailable/)
 assert.equal(f.ops.stopCalls,components.length)
 const journal=await readRetirementJournal(f.d)
 assert.equal(journal.state,'completed');assert.equal(Object.keys(journal.progress).length,components.length)
 const disk=JSON.parse(await fs.readFile(join(f.root,'private/control.json'),'utf8'))
 assert.equal(disk.state,'retired-stopped')
 assert.equal(JSON.parse(await fs.readFile(join(f.root,'environment.json'),'utf8')).tunnel.retirement.realmProof,'not-observed')
})


test('F3 StopSignal/recipe drift is rejected before any stop; pending state is explicit and closed',async t=>{
 const f=await retirementFixture(t)
 f.ops.failSaveOn.add(1)
 let operationId
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{deps:f.deps}),error=>{operationId=error.retirementOperation;return error.message==='projection-save-failed'})
 const before=await readRetirementJournal(f.d)
 assert.equal('StopSignal' in f.states.get('front').actual.Config,false)
 f.states.get('front').actual.Config.StopSignal='SIGTERM'
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{operation:operationId,deps:f.deps}),/StopSignal\/image changed/)
 assert.equal(f.ops.stopCalls,0)
 const after=await readRetirementJournal(f.d)
 assert.deepEqual(after,before)
 delete f.states.get('front').actual.Config.StopSignal
 f.states.get('front').actual.Config.StopSignal='SIG TERM'
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{operation:operationId,deps:f.deps}),/StopSignal recipe invalid/)
 assert.equal(f.ops.stopCalls,0)
 delete f.states.get('front').actual.Config.StopSignal
 f.states.get('front').actual.Config.Labels.purpose='foreign-purpose'
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{operation:operationId,deps:f.deps}),/labels changed/)
 assert.equal(f.ops.stopCalls,0)
})


test('B post-stop endpoint proof uses real TunnelResources.endpoints semantics with real Docker name-keyed Networks and independent IDs for a two-network Agent',async t=>{
 const f=await retirementFixture(t)
 // Initial source of truth really has running active IP and fixed IPAM address; keys are names, not IDs.
 for(const [component,state] of f.states){
  const ref=f.d.tunnel.containers.find(item=>item.key===component)
  const actualNetworks=Object.values(state.actual.NetworkSettings.Networks)
  assert.equal(actualNetworks.length,ref.expectedNetworks.length)
  for(const [networkId,fixed] of Object.entries(ref.networkAddresses)){
   const matches=actualNetworks.filter(item=>item.NetworkID===networkId)
   assert.equal(matches.length,1)
   assert.equal(matches[0].IPAddress,fixed)
   assert.equal(matches[0].IPAMConfig.IPv4Address,fixed)
   assert.ok(!Object.hasOwn(state.actual.NetworkSettings.Networks,networkId),'Docker Networks map is keyed by network name, not network ID')
  }
 }
 const agentBNetworks=Object.keys(f.states.get('agent-b').actual.NetworkSettings.Networks)
 assert.deepEqual(agentBNetworks,[f.network2.name,f.network.name],'two networks can appear in a different order from journal/ref order')
 const result=await retireStopTunnel(f.manager,f.d,{deps:f.deps})
 assert.equal(result.status,'retired-stopped')
 for(const [component,state] of f.states){
  const ref=f.d.tunnel.containers.find(item=>item.key===component)
  const actualNetworks=Object.values(state.actual.NetworkSettings.Networks)
  assert.equal(state.actual.State.Running,false)
  for(const [networkId,fixed] of Object.entries(ref.networkAddresses)){
   const matches=actualNetworks.filter(item=>item.NetworkID===networkId)
   assert.equal(matches.length,1)
   assert.equal(matches[0].IPAddress,'','Docker stopped active IP is empty')
   assert.equal(matches[0].IPAMConfig.IPv4Address,fixed,'fixed IPAM address identity remains exact')
  }
 }
 // Negative: changing fixed IPAM address or adding IPv6/foreign network on resume rejects before stop.
 for(const [name,mutate,pattern] of [
  ['fixed-address',g=>{const state=g.states.get('front');g.markStopped(state);state.actual.NetworkSettings.Networks[g.network.name].IPAMConfig.IPv4Address='172.20.0.250'},/interface\/network|fixed endpoint/],
  ['active-ip-stopped-nonempty',g=>{const state=g.states.get('front');g.markStopped(state);state.actual.NetworkSettings.Networks[g.network.name].IPAddress='172.20.0.251'},/interface\/network|endpoints changed/],
  ['ipv6',g=>{g.states.get('front').actual.NetworkSettings.Networks[g.network.name].GlobalIPv6Address='2001:db8::1'},/interface\/network/],
  ['extra-network',g=>{g.states.get('front').actual.NetworkSettings.Networks['net-extra']={NetworkID:hex64('extra'),IPAddress:'172.20.0.252',GlobalIPv6Address:'',IPv6Gateway:'',IPAMConfig:{IPv4Address:'172.20.0.252'}}},/interface\/network/]
 ])await t.test(name,async t=>{
  const g=await retirementFixture(t)
  g.ops.failSaveOn.add(1)
  let operationId
  await assert.rejects(()=>retireStopTunnel(g.manager,g.d,{deps:g.deps}),e=>{operationId=e.retirementOperation;return e.message==='projection-save-failed'})
  mutate(g)
  await assert.rejects(()=>retireStopTunnel(g.manager,g.d,{operation:operationId,deps:g.deps}),pattern)
  assert.equal(g.ops.stopCalls,0)
 })
})

test('F1 real creation-order preflight map: initial journal -> agent-b stopped without progress -> explicit resume -> complete -> same-op idempotency',async t=>{
 const f=await retirementFixture(t)
 assert.notDeepEqual(f.d.tunnel.containers.map(ref=>ref.key),components,'fixture container creation order differs from profile order')
 let first=true
 f.ops.stopHook=async ({component,state})=>{if(first){first=false;assert.equal(component,'agent-b');f.markStopped(state);throw Error('stop-return-lost')}return null}
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{deps:f.deps}),/stop-return-lost/)
 const journal=await readRetirementJournal(f.d)
 assert.equal(journal.state,'stopping');assert.deepEqual(journal.progress,{});assert.equal(journal.pending,null)
 assert.notDeepEqual(Object.keys(journal.preflights),components,'journal preflight map key order follows real creation order, not profile order')
 assert.equal(f.states.get('agent-b').actual.State.Running,false,'agent-b physically stopped before progress write')
 const resume=await retireStopTunnel(f.manager,f.d,{operation:journal.operationId,deps:f.deps})
 assert.equal(resume.status,'retired-stopped')
 const complete=await readRetirementJournal(f.d)
 assert.equal(complete.state,'completed');assert.equal(complete.progress['agent-b'].status,'stopped');assert.equal(complete.progress['agent-b'].reconciled,true)
 assert.equal(f.ops.stopCalls,14,'agent-b was reconciled without another stop; only other 13 stopped on resume')
 assert.equal(f.ops.liveDatabaseCalls,1,'resume and completion query did not run live DB SQL')
 const stops=f.ops.stopCalls
 const repeated=await retireStopTunnel(f.manager,f.d,{operation:journal.operationId,deps:f.deps})
 assert.equal(repeated.status,'retired-stopped');assert.equal(repeated.operationId,journal.operationId);assert.deepEqual(repeated.exactContainerIds,resume.exactContainerIds)
 assert.equal(f.ops.stopCalls,stops,'same-op completed idempotency performs no extra stop')
 assert.equal(f.states.get('agent-b').actual.State.Running,false)
})

test('F1 preflight/map JSON key-order acceptance and content/missing/extra/duplicate/status tamper rejection',async t=>{
 const paused=async t=>{const f=await retirementFixture(t);f.ops.failSaveOn.add(1);let operationId;await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{deps:f.deps}),e=>{operationId=e.retirementOperation;return e.message==='projection-save-failed'});return {f,operationId,journal:await readRetirementJournal(f.d)}}
 await t.test('map key reorder accepted (preflights/sourcePins/directories/agents/artifactPins/originalHashes)',async t=>{
  const {f,operationId,journal}=await paused(t)
  const reverse=value=>Object.fromEntries(Object.entries(value).reverse())
  const reordered={...journal,preflights:reverse(journal.preflights),sourcePins:reverse(journal.sourcePins),directories:reverse(journal.directories),agents:reverse(journal.agents),artifactPins:reverse(journal.artifactPins),originalHashes:reverse(journal.originalHashes)}
  await writeRetirementJournal(f.d,reordered)
  const resumed=await retireStopTunnel(f.manager,f.d,{operation:operationId,deps:f.deps})
  assert.equal(resumed.status,'retired-stopped')
 })
 const cases=[
  ['tampered proof hash',j=>{j.preflights.browser.files[0].sha256=hex64('tampered')},/preflight proof changed/],
  ['missing preflight component',j=>{delete j.preflights['agent-a']},/preflight proof missing or duplicated/],
  ['extra preflight component',j=>{j.preflights.extra={...structuredClone(j.preflights.browser),component:'extra'}},/preflight proof changed/],
  ['wrong proof status',j=>{j.preflights.browser.status='failed'},/preflight proof missing or duplicated/],
  ['entry preflight tampered',j=>{j.containers.find(entry=>entry.key==='browser').preflight.files[0].sha256=hex64('tampered-entry')},/preflight proof changed/],
  ['duplicate container inventory',j=>{j.containers.push(structuredClone(j.containers[0]))},/preflight proof changed|component inventory/],
  ['swapped files array order',j=>{j.preflights.browser.files.reverse()},/preflight proof changed/],
  ['array preflights map',j=>{j.preflights=Object.values(j.preflights)},/retirement-journal-invalid/]
 ]
 for(const [name,mutate,pattern] of cases)await t.test(name,async t=>{
  const {f,operationId,journal}=await paused(t)
  const altered=structuredClone(journal);mutate(altered)
  if(name==='array preflights map'){
   const file=retirementPath(f.d);await fs.writeFile(file,JSON.stringify(altered,null,2)+'\n');await fs.chmod(file,0o600)
  }else await writeRetirementJournal(f.d,altered)
  await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{operation:operationId,deps:f.deps}),pattern)
  assert.equal(f.ops.stopCalls,0,'tampered preflight must reject before any stop')
 })
})

test('D actual Environment.routes/status read journal truth in descriptor-projection-failure and completed states without writing descriptor',async t=>{
 const f=await retirementFixture(t)
 f.ops.failSaveOn.add(1)
 let operationId
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{deps:f.deps}),e=>{operationId=e.retirementOperation;return e.message==='projection-save-failed'})
 const controlPath=join(f.root,'private/control.json'),environmentPath=join(f.root,'environment.json')
 const beforeControl=hash(await fs.readFile(controlPath)),beforeEnvironment=hash(await fs.readFile(environmentPath))
 const env=new Environment(f.managerRoot)
 const expectedResume=`retire-stop --instance ${f.d.instanceId} --allocation ${f.d.allocationId} --operation ${operationId}`
 const routes=await env.routes(f.d.instanceId)
 assert.equal(routes.state,'retiring');assert.equal(routes.status,'retiring')
 assert.equal(routes.readiness.processes,'stopping');assert.equal(routes.readiness.static,'not-checked');assert.equal(routes.readiness.smoke,'not-run')
 assert.equal(routes.nextAction,expectedResume);assert.equal(routes.operation.id,operationId);assert.equal(routes.operation.action,'retire-stop');assert.equal(routes.retirement.operationId,operationId)
 const statuses=await env.status(f.d.instanceId),observed=statuses[0]
 assert.equal(observed.state,'retiring');assert.equal(observed.observedState,'retiring');assert.equal(observed.readiness.local,'not-ready');assert.equal(observed.tunnel.readiness.processes,'stopping');assert.equal(observed.tunnel.readiness.static,'not-checked');assert.equal(observed.tunnel.readiness.smoke,'not-run')
 assert.equal(observed.tunnel.retirement.operationId,operationId);assert.equal(observed.tunnel.retirement.nextAction,expectedResume)
 const cliStatus=await previewTunnel(['status','--instance',f.d.instanceId,'--allocation',f.d.allocationId],env)
 assert.equal(cliStatus.state,'retiring');assert.equal(cliStatus.status,'retiring');assert.equal(cliStatus.nextAction,expectedResume);assert.equal(cliStatus.operation.id,operationId)
 assert.equal(hash(await fs.readFile(controlPath)),beforeControl);assert.equal(hash(await fs.readFile(environmentPath)),beforeEnvironment)
 // Complete in journal only; descriptor files still retain the stale ready bytes.
 const result=await retireStopTunnel(f.manager,f.d,{operation:operationId,deps:f.deps})
 assert.equal(result.status,'retired-stopped')
 const done=await env.routes(f.d.instanceId)
 assert.equal(done.state,'retired-stopped');assert.equal(done.status,'retired-stopped')
 assert.equal(done.readiness.processes,'stopped');assert.equal(done.readiness.static,'not-checked');assert.equal(done.readiness.smoke,'not-run')
 assert.match(done.nextAction,/^retained retired-stopped/);assert.doesNotMatch(done.nextAction,/smoke|recover/)
 assert.equal(done.operation.id,operationId);assert.equal(done.operation.action,'retire-stop')
 const doneStatus=(await env.status(f.d.instanceId))[0]
 assert.equal(doneStatus.state,'retired-stopped');assert.equal(doneStatus.tunnel.readiness.processes,'stopped')
 assert.equal(doneStatus.tunnel.retirement.operationId,operationId)
 const doneCliStatus=await previewTunnel(['status','--instance',f.d.instanceId,'--allocation',f.d.allocationId],env)
 assert.equal(doneCliStatus.state,'retired-stopped');assert.equal(doneCliStatus.status,'retired-stopped');assert.equal(doneCliStatus.readiness.processes,'stopped');assert.equal(doneCliStatus.nextAction,done.nextAction);assert.equal(doneCliStatus.operation.id,operationId)
 const doneCliRoutes=await previewTunnel(['routes','--instance',f.d.instanceId,'--allocation',f.d.allocationId],env)
 assert.equal(doneCliRoutes.state,'retired-stopped');assert.equal(doneCliRoutes.status,'retired-stopped');assert.equal(doneCliRoutes.readiness.smoke,'not-run');assert.equal(doneCliRoutes.nextAction,done.nextAction)
 assert.equal(hash(await fs.readFile(controlPath)),beforeControl);assert.equal(hash(await fs.readFile(environmentPath)),beforeEnvironment)
})

test('A real TunnelMaterials.restore historical mode completes origin->materials->plans->boundary chain with original receipt mode and strict/negative unchanged',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'starter-retirement-real-material-'));await fs.chmod(root,0o700);t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const worktree=join(root,'worktree'),release=join(root,'release'),publicAPT=join(root,'public-apt');await fs.mkdir(worktree,{recursive:true,mode:0o700});await fs.mkdir(release,{mode:0o700});await fs.mkdir(publicAPT,{mode:0o700})
 const helper='/* immutable historical helper */',apt='/* source-owned finite public package verifier */'
 const helperPath=join(worktree,'scripts/runtime-env/fetch-trusted.mjs'),aptPath=join(worktree,'scripts/runtime-env/browser-apt-verify.cjs')
 await fs.mkdir(join(worktree,'scripts/runtime-env'),{recursive:true,mode:0o700});await fs.chmod(join(worktree,'scripts'),0o700);await fs.chmod(join(worktree,'scripts/runtime-env'),0o700)
 await fs.writeFile(helperPath,helper,{mode:0o664});await fs.chmod(helperPath,0o664);await fs.writeFile(aptPath,apt,{mode:0o664});await fs.chmod(aptPath,0o664)
 const fixtureBytes='fixture executable';await fs.writeFile(join(release,'tunnel-fixture'),fixtureBytes,{mode:0o755});await fs.chmod(join(release,'tunnel-fixture'),0o755)
 const sourceFiles=[{path:'scripts/runtime-env/fetch-trusted.mjs',mode:0o664,size:Buffer.byteLength(helper),sha256:hash(helper)},{path:'scripts/runtime-env/browser-apt-verify.cjs',mode:0o664,size:Buffer.byteLength(apt),sha256:hash(apt)}]
 const d={root,instanceId:uuid(),allocationId:uuid(),worktree,slot:31601,fixture:'tunnel-local/v1',build:{releaseDirectory:release,directory:root,manifest:{files:{'tunnel-fixture':hash(fixtureBytes)}},source:{files:sourceFiles}},tunnel:{authentication:'local',runtimeOwner:fixtureOwner(),publicAPT:{directory:publicAPT},origins:{control:'https://control.example.test'}}}
 const m=new TunnelMaterials(d);await fs.mkdir(m.operator,{recursive:true,mode:0o700})
 for(const name of ['front']){
  const key=join(m.operator,name+'.key'),cert=join(m.operator,name+'.crt')
  execFileSync('openssl',['req','-x509','-newkey','ec','-pkeyopt','ec_paramgen_curve:prime256v1','-nodes','-days','1','-subj','/CN=task-test-'+name,'-keyout',key,'-out',cert],{stdio:'ignore'})
  await m.boundary.origin('operator:signer-'+name,'operator','operator',key);await m.boundary.origin('ca:'+name,'public','public',cert)
 }
 const bundle=join(m.operator,'bundle.crt');await fs.writeFile(bundle,await fs.readFile(join(m.operator,'front.crt')),{mode:0o644});await m.boundary.origin('bundle:browser','public','public',bundle)
 await m.boundary.origin('source:fetch-trusted','public','source',helperPath);await m.boundary.origin('source:browser-apt-verify','public','source',aptPath)
 const cdp=join(m.operator,'cdp.json');await fs.writeFile(cdp,JSON.stringify({mode:'cdp',listen:'0.0.0.0:9223',hosts:['127.0.0.1:32160']}),{mode:0o600});await fs.chmod(cdp,0o600)
 await m.boundary.origin('config:browser-cdp','browser','config',cdp)
 for(const [name,id]of [['tls/front-ca.crt','ca:front'],['tls/ca.crt','bundle:browser'],['fetch-trusted.mjs','source:fetch-trusted'],['browser-apt-verify.cjs','source:browser-apt-verify'],['cdp.json','config:browser-cdp']])await m.stage('browser',name,id)
 await fs.mkdir(join(root,'browser-artifacts'),{mode:0o700})
 const environment=m.environment('browser',{NO_PROXY:'*'}),bindings=[{type:'bind',source:m.directory('browser'),target:'/fixture',rw:false},{type:'bind',source:join(release,'tunnel-fixture'),target:'/release/tunnel-fixture',rw:false},{type:'bind',source:join(root,'browser-artifacts'),target:join(root,'browser-artifacts'),rw:true}]
 m.boundary.plan('browser',bindings,environment)
 const actual={Id:'a'.repeat(64),State:{Running:false},Config:{User:'0:0',Env:['NO_PROXY=*']},Mounts:bindings.map(b=>({Type:b.type,Source:b.source,Destination:b.target,RW:b.rw}))}
 const proof=await m.boundary.assert('browser',actual);proof.environmentSHA256=hash(JSON.stringify(actual.Config.Env));d.tunnel.preflights=[proof]
 await m.receipt();d.tunnel.materialsSHA256=hash(await readTunnelPrivate(join(root,'private/tunnel/materials.json')));d.tunnel.runtimeSourcesSHA256=hash(await readTunnelPrivate(join(root,'private/tunnel/runtime-sources.json')))
 // Original source manifest/receipt retain 0664; live worktree and staged recipe are reviewed 0644 (oldaf37 shape).
 await fs.chmod(helperPath,0o644);await fs.chmod(aptPath,0o644)
 let pins
 const restored=await new TunnelMaterials(d).restore({historicalSource:true,preflights:[proof],sourceFiles,onSourcePins:value=>{pins=value}})
 assert.equal(restored.boundary.materials.get('source:fetch-trusted').mode,0o664)
 assert.equal(restored.boundary.materials.get('source:fetch-trusted').path,helperPath)
 assert.equal(restored.boundary.materials.get('source:browser-apt-verify').mode,0o664)
 assert.equal(pins['source:fetch-trusted'].classification,'staged-mode-normalized');assert.equal(pins['source:browser-apt-verify'].classification,'staged-mode-normalized')
 assert.ok(restored.boundary.plans.has('browser'));assert.ok(restored.boundary.staged.has(join(restored.directory('browser'),'fetch-trusted.mjs')))
 await restored.boundary.retained('browser',actual,proof)
 // Normal strict restore on this historical normalized worktree still rejects; historical negative also fails closed.
 await assert.rejects(()=>new TunnelMaterials(d).restore(),/browser helper is not pinned source/)
 await fs.appendFile(helperPath,'changed')
 await assert.rejects(()=>new TunnelMaterials(d).restore({historicalSource:true,preflights:[proof],sourceFiles}),/source material bytes drift/)
})

test('C explicit StopSignal then omission is recipe drift; omitted default survives stop and resume',async t=>{
 const f=await retirementFixture(t)
 f.states.get('front').actual.Config.StopSignal='SIGTERM'
 f.ops.failSaveOn.add(1)
 let operationId
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{deps:f.deps}),e=>{operationId=e.retirementOperation;return e.message==='projection-save-failed'})
 const journal=await readRetirementJournal(f.d)
 assert.equal(journal.containers.find(entry=>entry.key==='front').stopSignal,'SIGTERM')
 assert.equal(journal.containers.find(entry=>entry.key==='front').stopSignalExplicit,true)
 delete f.states.get('front').actual.Config.StopSignal
 await assert.rejects(()=>retireStopTunnel(f.manager,f.d,{operation:operationId,deps:f.deps}),/StopSignal\/image changed/)
 assert.equal(f.ops.stopCalls,0)
})


test('B verifyEndpointIdentity requires exactly one NetworkID match and rejects missing/multiple/fixed-address drift',()=>{
 const networkId=hex64('network-direct'),fixed='10.0.0.5'
 const ref={expectedNetworks:[networkId],networkAddresses:{[networkId]:fixed}}
 const entry={endpoints:[{networkId,ipv4:fixed,ipv6:null}]}
 const endpoints=[{networkId,ipv4:'',ipv6:null}]
 const actual=Networks=>({State:{Running:false},NetworkSettings:{Networks}})
 verifyEndpointIdentity(entry,ref,actual({'net-edge':{NetworkID:networkId,IPAMConfig:{IPv4Address:fixed}}}),endpoints)
 for(const [name,Networks,pattern] of [
  ['missing NetworkID value',{'net-edge':{IPAMConfig:{IPv4Address:fixed}}},/fixed endpoint changed/],
  ['key equals ID but value network differs',{[networkId]:{NetworkID:hex64('other'),IPAMConfig:{IPv4Address:fixed}}},/fixed endpoint changed/],
  ['missing exact ID',{'net-edge':{NetworkID:hex64('other'),IPAMConfig:{IPv4Address:fixed}}},/fixed endpoint changed/],
  ['multiple exact ID matches',{'edge':{NetworkID:networkId,IPAMConfig:{IPv4Address:fixed}},'egress':{NetworkID:networkId,IPAMConfig:{IPv4Address:fixed}}},/fixed endpoint changed/],
  ['fixed address drift',{'net-edge':{NetworkID:networkId,IPAMConfig:{IPv4Address:'10.0.0.6'}}},/fixed endpoint changed/],
  ['missing IPAM fixed address',{'net-edge':{NetworkID:networkId}},/fixed endpoint changed/]
 ])assert.throws(()=>verifyEndpointIdentity(entry,ref,actual(Networks),endpoints),pattern,name)
})
