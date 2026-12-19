import {requireFixtureOwner,fixtureContainerUser,fixtureExecUser,verifyProcessIdentity} from './tunnel-identity.mjs'
// Resources for one finite isolated topology. Every intent precedes mutation;
// full IDs plus task/purpose/manager/allocation labels precede use or removal.
import * as fs from 'node:fs/promises'
import http from 'node:http'
import {isIPv4} from 'node:net'
import {isDeepStrictEqual} from 'node:util'
import {join} from 'node:path'
import {run,write,hash,fail,uuid,withCleanup,lock,throwIfCancelled,cancellationSignal} from './core.mjs'
import {inspectOwned,removeOwned} from './containers.mjs'
import {chooseTunnelSubnet} from './tunnel-subnets.mjs'
export const tunnelPurpose='tunnel-acceptance'
const idPattern=/^[a-f0-9]{64}$/
export function networkAbsent(error,selector){
 if(error.exitCode!==1||error.stdout?.toString().trim()!=='[]')return false
 const message=String(error.cause).trim()
 return message===`Error response from daemon: network ${selector} not found`||message===`Error: No such network: ${selector}`
}
function ownership(labels,d){return labels?.task===d.task&&labels?.purpose===tunnelPurpose&&labels?.['starter.manager']===d.managerId&&labels?.['starter.allocation']===d.allocationId&&labels?.['starter.instance']===d.instanceId}
// Only the latest physical proofs are active inventory. Superseded facts are
// archived by identity() before replacement, without raising the original cap.
export function nextTunnelIdentityProofs(proofs,ref,proof){
 const obsolete=proofs.filter(p=>p.component===ref.key&&(p.containerId!==ref.id||p.phase===proof.phase)),current=proofs.filter(p=>!obsolete.includes(p))
 if(current.length>=64)fail('finite process identity receipt limit')
 return {obsolete,current:[...current,{containerId:ref.id,...proof}]}
}
// Only actual pre-response startup connection failures can be retried by the
// existing bounded readiness path. Semantic/inspection/parser failures cannot.
const pendingExecutionReads=new WeakSet()
export const executionSourcePending=error=>pendingExecutionReads.has(error)
async function readExecutionMetadata(hostname,authority,signal){
 return new Promise((yes,no)=>{
  let request,response,timer,settled=false,received=false
  const finish=(error,value)=>{
   if(settled)return;settled=true;clearTimeout(timer);signal?.removeEventListener('abort',cancel)
   if(error){response?.destroy();request?.destroy();no(error)}else yes(value)
  }
  const cancel=()=>finish(signal.reason||new Error('execution metadata read cancelled'))
  if(signal?.aborted){cancel();return}
  signal?.addEventListener('abort',cancel,{once:true})
  timer=setTimeout(()=>finish(new Error('execution metadata read deadline exceeded')),3000)
  try{
   // Management-side read of an already owned Docker endpoint, not an exec,
   // business proxy or TLS/WSS proof. No global/environment proxy or pool.
   request=http.request({protocol:'http:',hostname,port:8080,path:'/__starter/preview',method:'GET',headers:{Host:authority},agent:false,proxyEnv:{},family:4,maxHeaderSize:4096},res=>{
    response=res;received=true
    if(res.statusCode!==200||res.headersDistinct['content-type']?.length!==1||!/^application\/json(?:\s*;\s*charset=utf-8)?$/i.test(res.headers['content-type'])||res.headers['content-encoding']&&res.headers['content-encoding']!=='identity'){finish(new Error('execution metadata status/type rejected'));return}
    const length=res.headers['content-length']
    if(length!==undefined&&(!/^\d+$/.test(length)||Number(length)>8192)){finish(new Error('execution metadata bytes exceeded'));return}
    const parts=[];let size=0
    res.on('data',chunk=>{size+=chunk.length;if(size>8192){finish(new Error('execution metadata bytes exceeded'));return}parts.push(chunk)})
    res.once('error',error=>finish(error))
    res.once('aborted',()=>finish(new Error('execution metadata response interrupted')))
    res.once('end',()=>{if(settled)return;try{finish(null,JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(Buffer.concat(parts))))}catch(cause){finish(new Error('execution metadata JSON rejected',{cause}))}})
   })
   request.once('error',error=>{if(!received&&['ECONNREFUSED','ECONNRESET'].includes(error.code))pendingExecutionReads.add(error);finish(error)})
   request.end()
  }catch(error){finish(error)}
 })
}
export class TunnelResources {
 constructor(manager,d){this.manager=manager;this.d=d;this.owner=requireFixtureOwner(d.tunnel.runtimeOwner)}
 async save(){await this.manager.save(this.d)}
 async network(key,{internal=true}={}){
  if(!['public','control','edge-a','edge-b','egress-a','egress-b','browser-setup'].includes(key)||internal!==(key!=='public'))fail('unreviewed tunnel network')
  const d=this.d,subnetProof=await chooseTunnelSubnet(d.allocationId),ref={subnetProof,key,name:'starter-tn-'+d.allocationId.slice(0,8)+'-'+key,internal,creationAttempted:true}
  d.tunnel.networks.push(ref);await this.save()
  const raw=await run('docker',['network','create','--driver','bridge','--subnet',subnetProof.subnet,'--internal='+internal,'--ipv6=false','--label','task='+d.task,'--label','purpose='+tunnelPurpose,'--label','starter.manager='+d.managerId,'--label','starter.allocation='+d.allocationId,'--label','starter.instance='+d.instanceId,ref.name])
  ref.id=raw.toString().trim();if(!idPattern.test(ref.id))fail('invalid created network ID');await this.save()
  const actual=await this.inspectNetwork(ref)
  if(actual.Driver!=='bridge'||actual.Internal!==internal||actual.EnableIPv6!==false)fail('network isolation shape mismatch')
  const ranges=actual.IPAM?.Config?.filter(item=>/^\d+\.\d+\.\d+\.\d+\/\d+$/.test(item.Subnet))
  if(ranges?.length!==1||ranges[0].Subnet!==subnetProof.subnet)fail('one exact explicit IPv4 subnet required')
  ref.subnet=ranges[0].Subnet;await this.save();return ref
 }
 async inspectNetwork(ref,{allowAbsent=false,signal}={}){
  const selector=ref.id||ref.name
  let actual
  try{actual=JSON.parse(await run('docker',['network','inspect',selector],{signal}))[0]}catch(e){if(allowAbsent&&networkAbsent(e,selector))return null;throw e}
  if(!idPattern.test(actual.Id)||ref.id&&actual.Id!==ref.id||actual.Name!==ref.name||!ownership(actual.Labels,this.d))fail('network ownership mismatch')
  if(!ref.id){ref.id=actual.Id;await this.save()}
  return actual
 }
 ip(network,offset){
  const [base,prefix]=network.subnet.split('/'),parts=base.split('.').map(Number),n=Number(prefix)
  if(n<16||n>28||offset<2||offset>10||parts.length!==4)fail('unsupported finite fixture IPv4 allocation')
  const value=parts.reduce((sum,part)=>sum*256+part,0)+offset
  return [24,16,8,0].map(bits=>Math.floor(value/2**bits)%256).join('.')
 }
 async container(key,{image,args=[],command=[],environment={},environmentResources={},network,offset=2,aliases=[]}){
  if(!/^[a-z][a-z0-9-]{0,40}$/.test(key)||this.d.tunnel.containers.some(item=>item.key===key)||aliases.some(name=>!/^[a-z0-9.-]+$/.test(name)))fail('invalid finite container identity')
  await this.inspectNetwork(network)
  const d=this.d,name='starter-tn-'+d.allocationId.slice(0,8)+'-'+key+(['creating','rollback-creating'].includes(d.tunnel.refreshJournal?.phase)?'-'+d.tunnel.refreshJournal.operationId:'')
  // Docker client proxy defaults must not redirect a supposedly isolated edge or
  // OIDC request through an unrelated host service. Host tool downloads are separate.
  environment={HTTP_PROXY:'',HTTPS_PROXY:'',ALL_PROXY:'',http_proxy:'',https_proxy:'',all_proxy:'',NO_PROXY:'*',no_proxy:'*',...environment}
  if(!this.materials||args.some(arg=>['-v','--volume','--mount','--volumes-from'].includes(arg)))fail('finite trusted material plan required; no caller binds')
  const trusted=this.materials.environment(key,environment,environmentResources),mounts=await this.materials.plan(key,trusted)
  await this.materials.receipt()
  const ref={recipe:{commandSHA256:hash(JSON.stringify(command)),bindingsSHA256:hash(JSON.stringify(mounts.plan.bindings.map(({source,target,rw})=>({source,target,rw})).sort((a,b)=>a.target.localeCompare(b.target)))),environment:Object.fromEntries(Object.entries(environment).map(([key,value])=>[key,hash(value)]))},buildId:(d.tunnel.componentBuilds?.[key]||d.tunnel.fixtureBuild||d.build).buildId,sourceHash:(d.tunnel.componentBuilds?.[key]||d.tunnel.fixtureBuild||d.build).source.sourceHash,key,name,allocationId:d.allocationId,managerId:d.managerId,task:d.task,imageReference:image,expectedNetworks:[network.id],networkAddresses:{[network.id]:this.ip(network,offset)},creationAttempted:true,phase:'create-intent'}
  d.tunnel.containers.push(ref);if(['creating','rollback-creating'].includes(d.tunnel.refreshJournal?.phase))d.tunnel.refreshJournal.newRefs.push(ref);await this.save()
  ref.id=(await run('docker',['create','--name',name,'--label','task='+d.task,'--label','purpose='+tunnelPurpose,'--label','starter.manager='+d.managerId,'--label','starter.allocation='+d.allocationId,'--label','starter.instance='+d.instanceId,'--network',network.name,'--ip',this.ip(network,offset),...aliases.flatMap(alias=>['--network-alias',alias]),...Object.keys(environment).flatMap(key=>['-e',key]),...args,...mounts.args,image,...command],{env:{...process.env,...environment}})).toString().trim()
  if(!idPattern.test(ref.id))fail('invalid created container ID');ref.phase='created-not-started';await this.save()
  const actual=await this.inspectContainer(ref),proof=await this.materials.boundary.assert(key,actual)
  proof.environmentSHA256=hash(JSON.stringify(actual.Config.Env));d.tunnel.preflights||=[];const prior=d.tunnel.preflights.filter(p=>p.component===key);if(prior.length)await write(join(d.root,'runtime','tunnel-preflight-'+uuid()+'.json'),prior);d.tunnel.preflights=d.tunnel.preflights.filter(p=>p.component!==key);d.tunnel.preflights.push(proof);ref.phase='preflight-passed';await this.save()
  await run('docker',['start',ref.id]);ref.phase='started';await this.save();await this.identity(ref);return ref
 }
 async inspectContainer(ref,{allowAbsent=false,signal}={}){
  const hadID=Boolean(ref.id),actual=await inspectOwned(ref,{allowAbsent,signal});if(!actual)return null
  if(!idPattern.test(actual.Id)||!ownership(actual.Config.Labels,this.d)||actual.HostConfig.NetworkMode==='host'||actual.HostConfig.Privileged||actual.HostConfig.CapAdd?.includes('NET_ADMIN'))fail('container isolation/ownership mismatch')
  if(actual.Config.User!==fixtureContainerUser(ref.key,this.owner))fail('container process user differs from finite task profile')
  const image=this.d.tunnel.images&&Object.values(this.d.tunnel.images).find(item=>item.reference===ref.imageReference)
  if(ref.imageReference&&(!image||actual.Image!==image.imageId||actual.Config.Image!==image.reference))fail('container immutable image identity mismatch')
  if(ref.recipe){const binds=actual.Mounts.filter(m=>m.Type==='bind').map(m=>({source:m.Source,target:m.Destination,rw:m.RW})).sort((a,b)=>a.target.localeCompare(b.target));if(hash(JSON.stringify(binds))!==ref.recipe.bindingsSHA256||hash(JSON.stringify(actual.Config.Cmd))!==ref.recipe.commandSHA256)fail('created component recipe mismatch');const env=Object.fromEntries(actual.Config.Env.map(v=>{const i=v.indexOf('=');return[v.slice(0,i),v.slice(i+1)]}));for(const[key,sha]of Object.entries(ref.recipe.environment))if(typeof env[key]!=='string'||hash(env[key])!==sha)fail('created receiver environment mismatch')}
  if(!hadID)await this.save()
  return actual
 }
 async connect(ref,network,offset,aliases=[]){
  await this.inspectContainer(ref);await this.inspectNetwork(network)
  await run('docker',['network','connect','--ip',this.ip(network,offset),...aliases.flatMap(alias=>['--alias',alias]),network.id,ref.id])
  ref.expectedNetworks.push(network.id);(ref.networkAddresses||={})[network.id]=this.ip(network,offset);await this.save();await this.endpoints(ref)
 }
 async disconnect(ref,network){
  await this.inspectContainer(ref);await this.inspectNetwork(network)
  await run('docker',['network','disconnect',network.id,ref.id]);ref.expectedNetworks=ref.expectedNetworks.filter(id=>id!==network.id);await this.save();await this.endpoints(ref)
 }
 async endpoints(ref,{allowStopped=false,signal}={}){
  const actual=await this.inspectContainer(ref,{signal}),endpoints=Object.values(actual.NetworkSettings.Networks)
  if(endpoints.length!==ref.expectedNetworks.length||endpoints.some(item=>!ref.expectedNetworks.includes(item.NetworkID)||!/^\d+\.\d+\.\d+\.\d+$/.test(item.IPAddress||(!actual.State.Running&&allowStopped?item.IPAMConfig?.IPv4Address:''))||ref.networkAddresses&&ref.networkAddresses[item.NetworkID]!== (item.IPAddress||(!actual.State.Running&&allowStopped?item.IPAMConfig?.IPv4Address:''))||item.GlobalIPv6Address||item.IPv6Gateway))fail('unexpected interface/network/IPv6 mapping')
  return endpoints.map(item=>({networkId:item.NetworkID,ipv4:item.IPAddress,ipv6:item.GlobalIPv6Address||null}))
 }
 // The only callers are the finite lifecycle Source probes. The address is
 // rebuilt from the original receiver plan and verified physical endpoint;
 // callers cannot supply a URL, port, path, headers or another destination.
 async executionMetadata(ref,{signal}={}){
  signal=cancellationSignal(signal)
  throwIfCancelled();signal?.throwIfAborted()
  const before=await this.#executionEndpoint(ref,signal)
  let result,primary
  try{result=await readExecutionMetadata(before.address,before.authority,signal)}catch(error){primary=error}
  try{
   const after=await this.#executionEndpoint(ref,signal)
   if(!isDeepStrictEqual(before,after))fail('execution metadata identity changed during read')
  }catch(error){
   if(!primary)throw error
   // Preserve the original failure, but a failed physical fence is permanent.
   pendingExecutionReads.delete(primary)
   try{Object.defineProperty(primary,'sourceIdentityFailure',{value:error})}catch{/* A sealed original error still remains primary. */}
  }
  if(primary)throw primary
  throwIfCancelled();signal?.throwIfAborted()
  if(!result||Array.isArray(result)||Object.keys(result).sort().join(',')!=='assetManifestHash,buildId,instanceId,revision,sourceHash'||!isDeepStrictEqual(result,before.metadata))fail('actual execution Source/Build mismatch')
  return result
 }
 async #executionEndpoint(ref,signal){
  signal?.throwIfAborted()
  if(process.platform!=='linux')fail('execution metadata management read requires Linux Docker host')
  const d=this.d,key=ref?.key
  if(!['starter-control','starter-a','starter-b'].includes(key)||!idPattern.test(ref.id)||d.tunnel.containers.filter(r=>r.key===key).length!==1||!d.tunnel.containers.includes(ref)||ref.task!==d.task||ref.managerId!==d.managerId||ref.allocationId!==d.allocationId)fail('fixed owned execution component required')
  const networkKey=key==='starter-control'?'control':'edge-'+key.slice(-1),networks=d.tunnel.networks.filter(n=>n.key===networkKey)
  if(networks.length!==1||!idPattern.test(networks[0].id))fail('fixed owned execution network required')
  const network=networks[0],actualNetwork=await this.inspectNetwork(network,{signal})
  if(actualNetwork.Driver!=='bridge'||actualNetwork.Internal!==true||actualNetwork.EnableIPv6!==false||actualNetwork.IPAM?.Config?.length!==1||actualNetwork.IPAM.Config[0].Subnet!==network.subnet)fail('execution metadata network isolation mismatch')
  const address=ref.networkAddresses?.[network.id],listen=this.materials?.boundary.plans.get(key)?.environment.values.STARTER_LISTEN
  if(!isIPv4(address)||address!==this.ip(network,3)||listen!==address+':8080'||!ref.expectedNetworks.includes(network.id))fail('fixed owned execution endpoint required')
  const name=key.slice('starter-'.length),origin=this.materials.boundary.plans.get(key)?.environment.values.STARTER_PUBLIC_URL,expectedOrigin=d.tunnel.origins?.[name]
  if(typeof expectedOrigin!=='string'||expectedOrigin!==new URL(expectedOrigin).origin||origin!==expectedOrigin||d.tunnel.origins?.[name]!==origin)fail('fixed execution public origin required')
  const authority=new URL(origin).host
  const actual=await this.inspectContainer(ref,{signal}),identity=await this.identity(ref,'started',{record:false,signal}),endpoints=await this.endpoints(ref,{signal}),last=await this.inspectContainer(ref,{signal})
  if(actual.Id!==ref.id||last.Id!==ref.id||!actual.State.Running||!last.State.Running||!Number.isSafeInteger(actual.State.Pid)||actual.State.Pid<1||identity.pid!==actual.State.Pid||last.State.Pid!==actual.State.Pid||!actual.State.StartedAt||identity.startedAt!==actual.State.StartedAt||last.State.StartedAt!==actual.State.StartedAt||actual.Image!==last.Image||!isDeepStrictEqual(identity.hostOwner,this.owner)||!endpoints.some(e=>e.networkId===network.id&&e.ipv4===address&&!e.ipv6))fail('execution metadata process/endpoint identity mismatch')
  const build=d.tunnel.componentBuilds?.[key]
  if(!build||ref.buildId!==build.buildId||ref.sourceHash!==build.source.sourceHash)fail('execution metadata component Build pin mismatch')
  return {address,origin,authority,ref:structuredClone(ref),network:structuredClone(network),image:actual.Image,pid:identity.pid,startedAt:identity.startedAt,endpoints,metadata:{instanceId:d.instanceId,buildId:build.buildId,sourceHash:build.source.sourceHash,revision:build.source.commit,assetManifestHash:build.manifest.files['assets.json']}}
 }
 async start(ref){const before=await this.inspectContainer(ref);if(!before.State.Running)await run('docker',['start',ref.id]);const after=await this.inspectContainer(ref);if(!after.State.Running)fail('retained component failed to start');return after}
 async stop(ref){const before=await this.inspectContainer(ref);if(before.State.Running)await run('docker',['stop','--time','10',ref.id]);const after=await this.inspectContainer(ref);if(after.State.Running)fail('retained component failed to stop');return after}
 async retire(ref){
  const actual=await this.inspectContainer(ref,{allowAbsent:true})
  if(actual){if(actual.State.Running)await this.stop(ref);const raw=await run('docker',['logs','--timestamps',ref.id],{combined:true}),file=join(this.d.root,'runtime','tunnel-'+ref.key+'-'+uuid()+'.log');await fs.mkdir(join(this.d.root,'runtime'),{recursive:true,mode:0o700});await fs.writeFile(file,raw,{mode:0o600,flag:'wx'});ref.retirement={log:file,sha256:hash(raw),bytes:raw.length};await write(file+'.json',{component:ref.key,containerId:ref.id,buildId:ref.buildId,sourceHash:ref.sourceHash,...ref.retirement});await this.save();await removeOwned(ref)}
  if(await this.inspectContainer(ref,{allowAbsent:true}))fail('retired execution container remains')
  ref.phase='retired-exactly-absent';await this.save()
 }
 async identity(ref,phase='started',{record=true,signal}={}){
  const before=await this.inspectContainer(ref,{signal})
  if(!before.State.Running||!Number.isSafeInteger(before.State.Pid)||before.State.Pid<=0)fail('owned process not running for identity observation')
  let status;try{status=await fs.readFile('/proc/'+before.State.Pid+'/status',{encoding:'utf8',signal})}catch(error){if(signal?.aborted)throw signal.reason;fail('owned process identity unavailable')}
  const after=await this.inspectContainer(ref,{signal}),proof=verifyProcessIdentity(ref.key,this.owner,before,after,status,phase)
  if(!record)return proof
  const {obsolete,current}=nextTunnelIdentityProofs(this.d.tunnel.processIdentityProofs||[],ref,proof)
  if(obsolete.some(p=>p.pid!==proof.pid||p.startedAt!==proof.startedAt||p.containerId!==ref.id)){const file=join(this.d.root,'runtime','tunnel-identity-'+uuid()+'.json');await write(file,{component:ref.key,previous:obsolete})}
  this.d.tunnel.processIdentityProofs=current;await this.save();return proof
 }
 async published(ref,target,host,{allowStopped=false}={}){
  const actual=await this.inspectContainer(ref),ports=!actual.State.Running&&allowStopped?actual.HostConfig.PortBindings:actual.NetworkSettings.Ports
  if(!ports||Object.keys(ports).filter(key=>ports[key]!==null).length!==1||!Array.isArray(ports[target])||ports[target].length!==1||ports[target][0].HostIp!=='127.0.0.1'||ports[target][0].HostPort!==String(host))fail('exact loopback publication mismatch')
 }
 async exec(ref,args,{environment={},input}={}){
  await this.inspectContainer(ref)
  const started=Date.now(),entry={id:uuid(),component:ref.key,containerId:ref.id,command:args,environmentKeys:Object.keys(environment),inputSHA256:input===undefined?null:hash(input),exit:null}
  const path=join(this.d.root,'private/tunnel/commands.json')
  await lock(path+'.lock',async()=>{let entries=[];try{entries=JSON.parse(await fs.readFile(path,'utf8'))}catch(e){if(e.code!=='ENOENT')throw e};entries.push(entry);await write(path,entries)},{waitSeconds:30})
  try{const result=await run('docker',['exec','--user',fixtureExecUser(ref.key,this.owner),...(input===undefined?[]:['-i']),...Object.keys(environment).flatMap(key=>['-e',key]),ref.id,...args],{env:{...process.env,...environment},input});entry.exit=0;entry.outputSHA256=hash(result);if(/^agent-[ab]$/.test(ref.key)&&(args[0]==='/release/starteredge'&&args[1]==='register'||args[0]==='touch'&&args[1]==='/tmp/start-agent')){try{await (await import('./tunnel-lifecycle.mjs')).noteTunnelAgentOperation(this,ref,args,result);entry.operationProvenance='verified'}catch{entry.operationProvenance='unconfirmed'}}return result}catch(error){entry.exit=error.exitCode??null;throw error}finally{entry.milliseconds=Date.now()-started;await lock(path+'.lock',async()=>{const entries=JSON.parse(await fs.readFile(path,'utf8')),index=entries.findIndex(item=>item.id===entry.id);if(index<0)fail('command admission receipt missing');entries[index]=entry;await write(path,entries)},{waitSeconds:30})}
 }
 async cleanup(){return withCleanup(async()=>{
  const d=this.d;d.tunnel.cleanup||=[]
  for(const ref of [...new Map([...d.tunnel.containers,...(d.tunnel.refreshJournal?.oldRefs||[]),...(d.tunnel.refreshJournal?.newRefs||[]),...(d.tunnel.negativeContainers||[])].map(r=>[r.id||r.name,r])).values()].toReversed()){
   if(d.tunnel.cleanup.some(item=>item.kind==='container'&&item.id===ref.id&&item.status==='removed'))continue
   const actual=await this.inspectContainer(ref,{allowAbsent:true})
   if(actual){
    const before={running:actual.State.Running,exitCode:actual.State.ExitCode,oomKilled:actual.State.OOMKilled,startedAt:actual.State.StartedAt,finishedAt:actual.State.FinishedAt,pid:actual.State.Pid},start=Date.now()
    if(actual.State.Running)await run('docker',['stop','--time','10',ref.id])
    const stopped=await this.inspectContainer(ref);d.tunnel.processRetirements||=[];d.tunnel.processRetirements.push({component:ref.key,containerId:ref.id,before,after:{running:stopped.State.Running,exitCode:stopped.State.ExitCode,oomKilled:stopped.State.OOMKilled,startedAt:stopped.State.StartedAt,finishedAt:stopped.State.FinishedAt,pid:stopped.State.Pid},milliseconds:Date.now()-start,classification:'actual container PID1 state; child exit codes require their own supervisor evidence'});await this.save()
    const raw=await run('docker',['logs','--timestamps',ref.id],{combined:true}),file=join(d.root,'runtime','tunnel-'+ref.key+'-'+uuid()+'.log')
    await fs.mkdir(join(d.root,'runtime'),{recursive:true,mode:0o700});await fs.writeFile(file,raw,{mode:0o600,flag:'wx'})
    d.tunnel.logEvidence||=[];d.tunnel.logEvidence.push({key:ref.key,path:file,sha256:hash(raw),bytes:raw.length})
    await removeOwned(ref)
   }
   if(await this.inspectContainer(ref,{allowAbsent:true}))fail('container survived exact removal')
   d.tunnel.cleanup.push({kind:'container',id:ref.id||null,name:ref.name,status:actual?'removed':'exactly-absent'});await this.save()
  }
  for(const ref of d.tunnel.networks.toReversed()){
   const actual=await this.inspectNetwork(ref,{allowAbsent:true})
   if(actual){if(Object.keys(actual.Containers||{}).length)fail('owned network still has endpoints');await run('docker',['network','rm',ref.id])}
   if(await this.inspectNetwork(ref,{allowAbsent:true}))fail('network survived exact removal')
   d.tunnel.cleanup.push({kind:'network',id:ref.id||null,name:ref.name,status:actual?'removed':'exactly-absent'});await this.save()
  }
 })}
}
