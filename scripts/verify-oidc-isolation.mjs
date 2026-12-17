#!/usr/bin/env node
// Owned network proof only. No public listeners, general tunnel target or real user.
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {home,buildHome,privateRoot,hash,uuid,run,write,fail,installCancellation,withCleanup} from './runtime-env/core.mjs'
import {budget,stateBudget} from './runtime-env/build.mjs'
import {Environment} from './runtime-env/environment.mjs'
import {fixtureContainerUser,fixtureOwner} from './runtime-env/tunnel-identity.mjs'
import {TunnelResources} from './runtime-env/tunnel-resources.mjs'
import {verifyFixtureImage,fixtureImageSource} from './runtime-env/tunnel-images.mjs'

import {isolatedKeycloak} from './runtime-env/isolated-keycloak.mjs'

installCancellation()
const kc=process.argv.length===3&&process.argv[2]==='--keycloak'
if(!kc&&process.argv.length!==2)fail('unsupported isolation mode')
if(!process.env.STARTER_PREVIEW_HOME||!process.env.STARTER_PREVIEW_TASK)fail('owned manager required')
const manager=new Environment(),owner=fixtureOwner()
await manager.init()
const reg=await manager.registry()
if(reg.task!==process.env.STARTER_PREVIEW_TASK)fail('wrong task')
await stateBudget(home());await budget(buildHome());await privateRoot(buildHome())
if(await fs.realpath(process.cwd())!==await fs.realpath(fixtureImageSource))fail('run in the exact fixture checkout')
const sourceCommit=(await run('git',['rev-parse','HEAD'])).toString().trim()
const clean=!(await run('git',['status','--porcelain'])).length
if(!/^[0-9a-f]{40}$/.test(sourceCommit)||!clean&&process.env.CI)fail('clean CI checkout required')
const root=await fs.mkdtemp(join(home(),'oidc-isolation-')),scratch=await fs.mkdtemp(join(buildHome(),'oidc-isolation-'))
const d={root,task:reg.task,managerId:reg.managerId,allocationId:uuid(),instanceId:uuid(),tunnel:{runtimeOwner:owner,networks:[],containers:[],cleanup:[]}}
const resources=new TunnelResources({save:()=>write(join(root,'state.json'),d)},d)
const result={format:kc?'starter-oidc-realm/v1':'starter-oidc-isolation/v1',allocationId:d.allocationId,sourceCommit,clean,status:'failed',stage:'build',denied:[],cleanup:[]}
const exe=join(scratch,'fixture'),operator=join(scratch,'operator')
const active=[]
async function joinWorker({ref,promise}){
 await resources.exec(ref,['touch','/tmp/done'])
 return promise
}
try{
 await fs.mkdir(join(root,'private/tunnel'),{recursive:true,mode:0o700})
 await fs.mkdir(operator,{mode:0o700})
 await run('go',['test','-c','-tags','oidcisolation','-o',exe,'./internal/starter/tunnel/edge'],{cwd:join(process.cwd(),'server'),env:{...process.env,CGO_ENABLED:'0'}})
 result.binarySHA256=hash(await fs.readFile(exe))
 // The fixture's only built artifact is this source-pinned test binary; record
 // a truthful component identity for the retained material recipe checks.
 d.build={buildId:uuid(),source:{commit:sourceCommit,sourceHash:hash(JSON.stringify({commit:sourceCommit,binarySHA256:result.binarySHA256,clean})),dirty:!clean}}
 result.stage='image'
 const image=await verifyFixtureImage(fixtureImageSource,'postgres')
 d.tunnel.images={postgres:image}
 // One hash-bound executable, no secret mount or environment. Use the same
 // before-start owner, image and endpoint checks as the tunnel topology.
 resources.materials={
  environment:(_,values)=>{
   for(const [name,value]of Object.entries(values)){
    if(!/^(http|https|all|no)_proxy$/i.test(name)||value!==(name.toLowerCase()==='no_proxy'?'*':''))fail('unexpected environment')
   }
   return values
  },
  plan:async()=>({plan:{bindings:[{type:'bind',source:exe,target:'/fixture',rw:false}]},args:['--mount','type=bind,source='+exe+',target=/fixture,readonly']}),
  receipt:()=>resources.save(),
  boundary:{async assert(key,c){
   for(const pair of c.Config.Env){
    if(/^(http|https|all)_proxy=.+/i.test(pair))fail('proxy inherited')
   }
   const binds=c.Mounts.filter(m=>m.Type==='bind')
   if(c.State.Running||!c.HostConfig.ReadonlyRootfs||c.HostConfig.PublishAllPorts||Object.keys(c.HostConfig.PortBindings||{}).length||
    c.Mounts.some(m=>!['bind','tmpfs'].includes(m.Type))||binds.length!==1||binds[0].Source!==exe||binds[0].Destination!=='/fixture'||binds[0].RW||
    await fs.realpath(exe)!==exe||hash(await fs.readFile(exe))!==result.binarySHA256)fail('unexpected test mount')
   return {key,status:'verified',sha256:result.binarySHA256}
  }}
 }
 result.stage='network'
 const control=await resources.network('control'),privateNet=await resources.network('egress-a')
 const start=(key,network,offset)=>resources.container(key,{network,offset,image:image.reference,
  args:['--user',fixtureContainerUser(key,owner),'--cap-drop=ALL','--security-opt=no-new-privileges','--pids-limit=128','--cpus=1','--memory=128m','--read-only','--tmpfs','/var/lib/postgresql/data:rw,size=1m','--tmpfs','/tmp:rw,size=16m,mode=0700,uid='+owner.uid,'--entrypoint','sh'],
  command:['-c','trap "exit 0" TERM INT; while :; do sleep 1; done']})
 const loc={OP:resources.ip(privateNet,2),Control:resources.ip(control,2),Agent:resources.ip(privateNet,3)}
 result.stage='issue'
 const args=name=>['-test.run=^TestIsolation'+name+'$','-test.v','-test.timeout=45s']
 await run(exe,args('Issue'),{cwd:operator,input:JSON.stringify(loc)})
 result.stage='OP'
 const realm=kc?await isolatedKeycloak(resources,privateNet,operator):null
 const op=realm?.ref??await start('idp',privateNet,2),agent=await start('agent-a',control,3)
 await resources.connect(agent,privateNet,3)
 const gateway=await start('starter-control',control,2),app=await start('starter-a',control,4),browser=await start('front',control,5)
 const denied=[['app',app],['gateway',gateway],['browser-network',browser]]
 if(kc)for(const [i,key] of ['starter-b','agent-b','echo-a'].entries())denied.push([key,await start(key,control,6+i)])
 const peers=[gateway,agent,app,browser,...denied.slice(3).map(([,ref])=>ref)]
 for(const [network,refs]of [[control,peers],[privateNet,[op,agent]]]){
  const members=Object.keys((await resources.inspectNetwork(network)).Containers)
  if(members.length!==refs.length||refs.some(ref=>!members.includes(ref.id)))fail('network membership')
 }
 for(const ref of [op,...peers])await resources.endpoints(ref)
 result.networks=[control.id,privateNet.id]
 const invoke=async(ref,name,input)=>{
  const out=await resources.exec(ref,['/fixture',...args(name)],{input})
  if(!out.toString().includes('--- PASS: TestIsolation'+name+' ('))fail('fixture operation did not run')
  if(name==='Denied'){
   const reason=out.toString().match(/direct=(network-unreachable|host-unreachable|timeout)\s/)?.[1]
   if(!reason)fail('missing denial class')
   return reason
  }
 }
 const launch=async(ref,name,file)=>{
  const role=await fs.readFile(join(operator,file))
  const promise=invoke(ref,name,realm?JSON.stringify({...JSON.parse(role),RealmRoot:realm.root}):role).then(()=>true,async error=>{
   await fs.writeFile(join(root,name+'-private.log'),error.stdout||Buffer.from('worker failed'),{mode:0o600,flag:'wx'}).catch(()=>{result.workerLogFailed=true})
   return false
  })
  active.push({ref,promise,name})
  await resources.exec(ref,['sh','-c','for i in $(seq 1 100); do if test -f /tmp/ready; then exit 0; fi; sleep .05; done; exit 1'])
 }
 result.stage='OP'
 if(!kc)await launch(op,'OP','idp')
 result.stage='positive-tls'
 const {Root}=JSON.parse(await fs.readFile(join(operator,'agent')))
 await invoke(agent,'Reachable',JSON.stringify({...loc,Root:realm?.root??Root}));result.agentTLS=true
 for(const [role,ref]of denied){
  result.stage=role
  const reason=await invoke(ref,'Denied',JSON.stringify(loc))
  result.denied.push({role,reason})
 }
 result.stage='control'
 await launch(gateway,'Control','control')
 result.stage='agent'
 await launch(agent,'Agent','agent')
 result.stage='sdk'
 await resources.exec(gateway,['sh','-c','for i in $(seq 1 250); do if test -f /tmp/complete; then exit 0; fi; sleep .1; done; exit 1'])
 while(active.length){
  result.stage='join-'+active.at(-1).name
  const ok=await joinWorker(active.at(-1))
  active.pop()
  if(!ok)fail('worker check failed')
 }
 if(kc)result.realm={version:'26.8.3',discovery:1,jwks:1,enabled:true,authorizationStarted:true,inactive:true,retired:true,interactiveLogin:false}
 result.status='passed';result.stage='complete';result.introspections=1
}catch(error){
 await fs.writeFile(join(root,'private-failure.log'),String(error.cause||error.stack),{mode:0o600,flag:'wx'}).catch(()=>{result.workerLogFailed=true})
}finally{
 await withCleanup(async()=>{
  for(const worker of active.reverse()){
   try{result.cleanup.push(await joinWorker(worker)?'joined':'worker-failed')}catch{result.cleanup.push('stop-failed')}
  }
 })
 try{
  await resources.cleanup()
  result.retired=d.tunnel.cleanup.length
  result.cleanup.push('retired')
 }catch{result.cleanup.push('retirement-failed')}
 try{await fs.rm(scratch,{recursive:true});result.cleanup.push('scratch-removed')}catch{result.cleanup.push('scratch-failed')}
 console.log(JSON.stringify(result))
 if(result.status!=='passed'||result.cleanup.some(s=>s.endsWith('failed')))process.exitCode=1
 await write(join(root,kc?'oidc-realm-result.json':'oidc-isolation-result.json'),result)
}
