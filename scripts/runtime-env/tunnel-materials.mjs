// Build only the reviewed fixture compartments. Operator originals stay outside
// every bind; staging copies retain their original resource identity and owner.
import * as fs from 'node:fs/promises'
import {constants} from 'node:fs'
import {join} from 'node:path'
import {run,write,hash,fail} from './core.mjs'
import {tunnelFixtureProfile} from './tunnel-profile.mjs'
import {TunnelMounts,componentFilePolicy} from './tunnel-mounts.mjs'

// Fixed private lifecycle inputs must retain their original inode while read.
// The caller supplies only paths derived from its already-owned instance root.
export async function readTunnelPrivate(path,limit=32*1024**2){
 if(await fs.realpath(path)!==path)fail('private tunnel source symlink refused')
 const handle=await fs.open(path,constants.O_RDONLY|constants.O_NOFOLLOW)
 try{
  const before=await handle.stat()
  if(!before.isFile()||before.nlink!==1||before.uid!==process.getuid()||(before.mode&0o777)!==0o600||before.size>limit)fail('private tunnel source owner/type/mode/size mismatch')
  const raw=await handle.readFile(),after=await handle.stat(),entry=await fs.lstat(path)
  if(await fs.realpath(path)!==path||raw.length!==before.size||['dev','ino','size','mtimeMs','ctimeMs','uid','gid','mode','nlink'].some(key=>before[key]!==after[key]||after[key]!==entry[key]))fail('private tunnel source changed while reading')
  return raw
 }finally{await handle.close()}
}

export class TunnelMaterials {
 constructor(d){this.d=d;this.operator=join(d.root,'private/tunnel/operator');this.boundary=new TunnelMounts(d,this.operator,join(d.root,'private/tunnel-components'))}
 async initialize(names){
  await fs.mkdir(this.operator,{recursive:true,mode:0o700})
  const oidc=tunnelFixtureProfile(this.d.fixture||'tunnel/v1').authentication==='oidc'
  for(const component of tunnelFixtureProfile(this.d.fixture||'tunnel/v1').components)await fs.mkdir(this.directory(component),{recursive:true,mode:0o700})
  for(const [key,dns]of Object.entries(names)){
   const directory=join(this.operator,'certificates',key),configuration=join(this.operator,'certificate-'+key+'.json')
   await write(configuration,{mode:'certificates',directory,names:dns})
   await run(join(this.d.build.releaseDirectory,'tunnel-fixture'),[configuration])
   const owner=['front','idp'].includes(key)?key:key.startsWith('pg-')?key:'edge-tls-'+key.slice('edge-'.length)
   await this.boundary.origin('operator:signer-'+key,'operator','operator',join(directory,'ca.key'))
   await this.boundary.origin('ca:'+key,'public','public',join(directory,'ca.crt'))
   await this.boundary.origin('leaf:'+key,'public','public',join(directory,'server.crt'))
   await this.boundary.origin('leaf-key:'+key,owner,'leaf-key',join(directory,'server.key'))
  }
  for(const [id,keys]of [['browser',oidc?['front','idp']:['front']],['upstream',['edge-a','edge-b']]]){
   const path=join(this.operator,'trust-'+id+'.crt'),bytes=Buffer.concat(await Promise.all(keys.map(key=>fs.readFile(this.boundary.materials.get('ca:'+key).path))))
   await fs.writeFile(path,bytes,{mode:0o644});await this.boundary.origin('bundle:'+id,'public','public',path)
  }
  const helper=join(this.d.worktree,'scripts/runtime-env/fetch-trusted.mjs')
  await this.boundary.origin('source:fetch-trusted','public','source',helper)
  const aptVerifier=join(this.d.worktree,'scripts/runtime-env/browser-apt-verify.cjs');await this.boundary.origin('source:browser-apt-verify','public','source',aptVerifier);await this.stage('browser','browser-apt-verify.cjs','source:browser-apt-verify')
  for(const [path,id]of [['tls/front-ca.crt','ca:front'],...(oidc?[['tls/idp-ca.crt','ca:idp']]:[]),['tls/ca.crt','bundle:browser'],['fetch-trusted.mjs','source:fetch-trusted']])await this.stage('browser',path,id)
  for(const key of ['control','a','b']){
   await this.stage('starter-'+key,'tls/ca.crt','ca:pg-'+key);if(oidc)await this.stage('starter-'+key,'idp-ca.crt','ca:idp')
   for(const [path,id]of [['tls/ca.crt','ca:pg-'+key],['tls/server.crt','leaf:pg-'+key],['tls/server.key','leaf-key:pg-'+key]])await this.stage('pg-'+key,path,id)
  }
  await this.stage('starter-control','upstream-ca.crt','bundle:upstream')
  for(const component of [...(oidc?['idp']:[]),'front','edge-tls-a','edge-tls-b']){
   const key=component.startsWith('edge-tls-')?'edge-'+component.slice('edge-tls-'.length):component
   await this.stage(component,'tls/server.crt','leaf:'+key);await this.stage(component,'tls/server.key','leaf-key:'+key)
  }
  for(const key of ['a','b'])await this.stage('agent-'+key,'tls/ca.crt','ca:front')
 }
 directory(component){return this.boundary.directory(component)}
 stage(component,path,id){return this.boundary.stage(component,path,id)}
 async config(component,name,id,value,kind='config'){
  const path=join(this.operator,'materials',id.replaceAll(':','-')+'.json');await write(path,value)
  await this.boundary.origin(id,component,kind,path);await this.stage(component,name,id)
 }
 async seed(component,name,value){
  const raw=JSON.stringify(value,null,2)+'\n',path=join(this.operator,'seeds',component+'-'+name);await fs.mkdir(join(path,'..'),{recursive:true,mode:0o700});await fs.writeFile(path,raw,{mode:0o600})
  const id='seed:'+component+':'+name;await this.boundary.origin(id,component,'seed',path);await this.stage(component,name,id);return hash(raw)
 }
 secret(id,component,value){this.boundary.secret(id,component,value)}
 environment(component,values,resourceIds){return this.boundary.environment(component,values,resourceIds)}
 async plan(component,environment){
  const bindings=[{type:'bind',source:this.directory(component),target:'/fixture',rw:false}]
  if(component==='browser')bindings.push({type:'bind',source:this.d.tunnel.publicAPT.directory,target:'/public-apt',rw:false})
  const binaries=component.startsWith('issues-')?['tunnel-issues']:component==='browser'||component==='idp'||component==='front'||component.startsWith('edge-tls-')||component.startsWith('echo-')?['tunnel-fixture']:component.startsWith('agent-')?['starteredge','tunnel-fixture']:component.startsWith('pg-')?['starterctl','tunnel-fixture']:['starterd','tunnel-fixture']
  if(component==='starter-control')binaries.push('starteredge','starteredge-artifact.json')
  for(const name of binaries)bindings.push({type:'bind',source:join((this.d.tunnel.componentBuilds?.[component]||this.d.tunnel.fixtureBuild||this.d.build).releaseDirectory,name),target:'/release/'+name,rw:false})
  if(component==='idp')bindings.push({type:'bind',source:join(this.directory(component),'realm.json'),target:'/opt/keycloak/data/import/realm.json',rw:false})
  if(component.startsWith('pg-')||component.startsWith('agent-')){
   const source=join(this.d.root,'private/tunnel-data',component);await fs.mkdir(source,{recursive:true,mode:0o700});bindings.push({type:'bind',source,target:component.startsWith('pg-')?'/var/lib/postgresql/data':'/agent-state',rw:true})
  }
  if(component==='browser'){const source=join(this.d.root,'browser-artifacts');await fs.mkdir(source,{recursive:true,mode:0o700});bindings.push({type:'bind',source,target:source,rw:true})}
  let plan=this.boundary.plans.get(component)
  if(plan){if(JSON.stringify(plan.bindings)!==JSON.stringify(bindings)||JSON.stringify(plan.environment)!==JSON.stringify(environment))fail('component material plan changed after preflight')}else plan=this.boundary.plan(component,bindings,environment)
  return {plan,args:bindings.flatMap(b=>['-v',b.source+':'+b.target+(b.rw?'':':ro')])}
 }
 async receipt(){
  await this.boundary.receipt(join(this.d.root,'private/tunnel/materials.json'))
  // Original receiver values, written only by the trusted creation path. A
  // recovery never reconstructs secret authority from Docker's observed Env.
  await write(join(this.d.root,'private/tunnel/runtime-sources.json'),{format:'starter-tunnel-runtime-sources/v1',instanceId:this.d.instanceId,allocationId:this.d.allocationId,secrets:[...this.boundary.secrets.values()],environments:[...this.boundary.plans.values()].map(p=>({component:p.component,environment:p.environment}))})
 }
 async restore(){
  const d=this.d,root=join(d.root,'private/tunnel'),receiptRaw=await readTunnelPrivate(join(root,'materials.json')),sourceRaw=await readTunnelPrivate(join(root,'runtime-sources.json')),r=JSON.parse(receiptRaw),sources=JSON.parse(sourceRaw)
  if(!d.tunnel.materialsSHA256||hash(receiptRaw)!==d.tunnel.materialsSHA256||hash(sourceRaw)!==d.tunnel.runtimeSourcesSHA256||r.format!=='starter-tunnel-material-provenance/v1'||sources.format!=='starter-tunnel-runtime-sources/v1'||r.instanceId!==d.instanceId||sources.instanceId!==d.instanceId||r.allocationId!==d.allocationId||sources.allocationId!==d.allocationId)fail('retained material source identity mismatch')
  for(const item of r.materials){const actual=await this.boundary.origin(item.id,item.owner,item.kind,item.path);if(JSON.stringify(actual)!==JSON.stringify(item))fail('retained original material changed')}
  for(const secret of sources.secrets){const expected=r.secretResources.find(item=>item.id===secret.id);if(!expected||expected.owner!==secret.owner||expected.sha256!==hash(secret.value))fail('retained secret resource changed');this.secret(secret.id,secret.owner,secret.value)}
  if(this.boundary.secrets.size!==r.secretResources.length)fail('retained secret inventory mismatch')
  for(const plan of r.plans){
   const source=sources.environments.find(item=>item.component===plan.component)
   if(!source||JSON.stringify(Object.keys(source.environment.values))!==JSON.stringify(plan.environmentKeys)||JSON.stringify(source.environment.resourceIds)!==JSON.stringify(plan.resourceIds))fail('retained receiver source missing')
   const environment=this.environment(plan.component,source.environment.values,plan.resourceIds)
   this.boundary.plan(plan.component,plan.bindings,environment)
   const proof=d.tunnel.preflights.find(p=>p.component===plan.component)
   if(!proof)fail('retained component lacks original preflight')
   for(const file of proof.files){if(componentFilePolicy(plan.component,file.name,d.tunnel.authentication)!==file.id||!this.boundary.materials.has(file.id))fail('retained material policy mismatch');this.boundary.staged.set(join(this.directory(plan.component),file.name),{component:plan.component,id:file.id})}
  }
  return this
 }

 async recheckBeforeLogin(resources){
  const results=[]
  for(const ref of this.d.tunnel.containers){
   const actual=await resources.inspectContainer(ref),proof=this.d.tunnel.preflights?.find(p=>p.component===ref.key&&p.containerId===actual.Id)
   if(!proof||!actual.State.Running)fail('component lacks successful pre-start mount proof')
   const mounts=actual.Mounts.filter(m=>m.Type==='bind').map(m=>({source:m.Source,target:m.Destination,rw:m.RW})).sort((a,b)=>a.target.localeCompare(b.target)),expected=proof.bindings.map(({source,target,rw})=>({source,target,rw})).sort((a,b)=>a.target.localeCompare(b.target))
   if(JSON.stringify(mounts)!==JSON.stringify(expected)||hash(JSON.stringify(actual.Config.Env))!==proof.environmentSHA256)fail('live component mount/environment identity drift')
   results.push({component:ref.key,containerId:ref.id,files:await this.boundary.checkDirectory(ref.key),status:'unchanged-before-login'})
  }
  this.d.tunnel.beforeLoginMaterialProof=results;await this.receipt();await resources.save()
 }
}
