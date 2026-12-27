// Build only the reviewed fixture compartments. Operator originals stay outside
// every bind; staging copies retain their original resource identity and owner.
import * as fs from 'node:fs/promises'
import {constants} from 'node:fs'
import {X509Certificate} from 'node:crypto'
import {isIP} from 'node:net'
import {join} from 'node:path'
import {run,write,hash,fail} from './core.mjs'
import {tunnelFixtureProfile} from './tunnel-profile.mjs'
import {TunnelMounts,componentFilePolicy} from './tunnel-mounts.mjs'

export const defaultTunnelCertificateValidityHours=12
export const maxTunnelCertificateValidityHours=168
export function parseTunnelCertificateValidityHours(value){
 if(value===undefined)return undefined
 if(typeof value!=='string'||!/^[1-9][0-9]{0,2}$/.test(value))fail('certificate validity hours must be a strict integer between 1 and 168')
 const hours=Number(value)
 if(!Number.isSafeInteger(hours)||hours<1||hours>maxTunnelCertificateValidityHours)fail('certificate validity hours must be a strict integer between 1 and 168')
 return hours
}
export function assertTunnelCertificateValidityHours(value){
 if(value===undefined)return defaultTunnelCertificateValidityHours
 if(!Number.isSafeInteger(value)||value<1||value>maxTunnelCertificateValidityHours)fail('certificate validity hours must be a strict integer between 1 and 168')
 return value
}
export function tunnelCertificateFixtureConfig(directory,names,validityHours){
 const hours=assertTunnelCertificateValidityHours(validityHours)
 if(typeof directory!=='string'||!Array.isArray(names))fail('invalid certificate fixture configuration')
 return {mode:'certificates',directory,names,validityHours:hours}
}
export function validateRetainedCertificateValidity({descriptor,config,seal}={}){
 const hours=[descriptor?.certificateValidityHours,config?.certificateValidityHours,seal?.certificateValidityHours]
 const expiry=[descriptor?.certificateNotAfter,config?.certificateNotAfter,seal?.certificateNotAfter]
 const presentHours=hours.filter(value=>value!==undefined),presentExpiry=expiry.filter(value=>value!==undefined)
 if(!presentHours.length&&!presentExpiry.length)return {certificateValidityHours:defaultTunnelCertificateValidityHours,certificateNotAfter:null,legacy:true}
 if(hours.some(value=>value===undefined)||expiry.some(value=>value===undefined))fail('retained certificate validity seal mismatch')
 if(!hours.every(value=>Number.isSafeInteger(value)&&value===hours[0]&&value>=1&&value<=maxTunnelCertificateValidityHours))fail('retained certificate validity seal mismatch')
 if(!expiry.every(value=>typeof value==='string'&&value===expiry[0])||!Number.isFinite(Date.parse(expiry[0])))fail('retained certificate validity expiry seal mismatch')
 return {certificateValidityHours:hours[0],certificateNotAfter:expiry[0],legacy:false}
}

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
 async initialize(names,{certificateValidityHours}={}){
  const validityHours=assertTunnelCertificateValidityHours(certificateValidityHours)
  await fs.mkdir(this.operator,{recursive:true,mode:0o700})
  const oidc=tunnelFixtureProfile(this.d.fixture||'tunnel/v1').authentication==='oidc'
  for(const component of tunnelFixtureProfile(this.d.fixture||'tunnel/v1').components)await fs.mkdir(this.directory(component),{recursive:true,mode:0o700})
  for(const [key,dns]of Object.entries(names)){
   const directory=join(this.operator,'certificates',key),configuration=join(this.operator,'certificate-'+key+'.json')
   await write(configuration,tunnelCertificateFixtureConfig(directory,dns,validityHours))
   await run(join(this.d.build.releaseDirectory,'tunnel-fixture'),[configuration])
   const owner=['front','idp'].includes(key)?key:key.startsWith('pg-')?key:'edge-tls-'+key.slice('edge-'.length)
   await this.boundary.origin('operator:signer-'+key,'operator','operator',join(directory,'ca.key'))
   await this.boundary.origin('ca:'+key,'public','public',join(directory,'ca.crt'))
   await this.boundary.origin('leaf:'+key,'public','public',join(directory,'server.crt'))
   await this.boundary.origin('leaf-key:'+key,owner,'leaf-key',join(directory,'server.key'))
  }
  // Starter has no CA-file options; the control process trusts its TLS upstreams and IdP only through SSL_CERT_FILE=/fixture/trust.crt.
  for(const [id,keys]of [['browser',oidc?['front','idp']:['front']],['control',[...(oidc?['idp']:[]),'edge-a','edge-b']]]){
   const path=join(this.operator,'trust-'+id+'.crt'),bytes=Buffer.concat(await Promise.all(keys.map(key=>fs.readFile(this.boundary.materials.get('ca:'+key).path))))
   await fs.writeFile(path,bytes,{mode:0o644});await this.boundary.origin('bundle:'+id,'public','public',path)
  }
  const helper=join(this.d.worktree,'scripts/runtime-env/fetch-trusted.mjs')
  await this.boundary.origin('source:fetch-trusted','public','source',helper)
  const aptVerifier=join(this.d.worktree,'scripts/runtime-env/browser-apt-verify.cjs');await this.boundary.origin('source:browser-apt-verify','public','source',aptVerifier);await this.stage('browser','browser-apt-verify.cjs','source:browser-apt-verify')
  for(const [path,id]of [['tls/front-ca.crt','ca:front'],...(oidc?[['tls/idp-ca.crt','ca:idp']]:[]),['tls/ca.crt','bundle:browser'],['fetch-trusted.mjs','source:fetch-trusted']])await this.stage('browser',path,id)
  for(const key of ['control','a','b']){
   await this.stage('starter-'+key,'tls/ca.crt','ca:pg-'+key);if(oidc&&key!=='control')await this.stage('starter-'+key,'idp-ca.crt','ca:idp')
   for(const [path,id]of [['tls/ca.crt','ca:pg-'+key],['tls/server.crt','leaf:pg-'+key],['tls/server.key','leaf-key:pg-'+key]])await this.stage('pg-'+key,path,id)
  }
  await this.stage('starter-control','trust.crt','bundle:control')
  for(const component of [...(oidc?['idp']:[]),'front','edge-tls-a','edge-tls-b']){
   const key=component.startsWith('edge-tls-')?'edge-'+component.slice('edge-tls-'.length):component
   await this.stage(component,'tls/server.crt','leaf:'+key);await this.stage(component,'tls/server.key','leaf-key:'+key)
  }
  for(const key of ['a','b'])await this.stage('agent-'+key,'tls/ca.crt','ca:front')
  return await this.certificateValidity(names,validityHours)
 }
 async certificateValidity(names,validityHours){
  const now=Date.now(),expectedMs=validityHours*3600*1000,certificates={}
  let earliestNotAfter=null,latestNotBefore=null
  for(const [key,dns] of Object.entries(names)){
   const directory=join(this.operator,'certificates',key)
   const caRaw=await fs.readFile(join(directory,'ca.crt')),leafRaw=await fs.readFile(join(directory,'server.crt'))
   const ca=new X509Certificate(caRaw),leaf=new X509Certificate(leafRaw)
   if(!ca.ca||leaf.ca)fail('generated certificate class mismatch')
   if(!leaf.checkIssued(ca)||!leaf.verify(ca.publicKey))fail('generated certificate chain mismatch')
   if(ca.validFrom!==leaf.validFrom||ca.validTo!==leaf.validTo||leaf.validTo>ca.validTo)fail('generated CA/leaf validity mismatch')
   const validFrom=Date.parse(ca.validFrom),validTo=Date.parse(ca.validTo)
   if(!Number.isFinite(validFrom)||!Number.isFinite(validTo)||validTo-validFrom!==expectedMs)fail('generated certificate validity hours mismatch')
   if(validFrom>now||validTo<=now)fail('generated certificate not currently valid')
   for(const name of dns){const matched=isIP(name)?leaf.checkIP(name):leaf.checkHost(name);if(!matched)fail('generated certificate SAN mismatch')}
   certificates[key]={caCertificateSHA256:hash(caRaw),validFrom:ca.validFrom,validTo:ca.validTo,names:dns}
   earliestNotAfter=earliestNotAfter===null?validTo:Math.min(earliestNotAfter,validTo)
   latestNotBefore=latestNotBefore===null?validFrom:Math.max(latestNotBefore,validFrom)
  }
  if(earliestNotAfter===null)fail('generated certificate inventory missing')
  return {certificateValidityHours:validityHours,certificateNotAfter:new Date(earliestNotAfter).toISOString(),certificates}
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
 async restore(options={}){
  const d=this.d,root=join(d.root,'private/tunnel'),receiptRaw=await readTunnelPrivate(join(root,'materials.json')),sourceRaw=await readTunnelPrivate(join(root,'runtime-sources.json')),r=JSON.parse(receiptRaw),sources=JSON.parse(sourceRaw)
  if(!d.tunnel.materialsSHA256||hash(receiptRaw)!==d.tunnel.materialsSHA256||hash(sourceRaw)!==d.tunnel.runtimeSourcesSHA256||r.format!=='starter-tunnel-material-provenance/v1'||sources.format!=='starter-tunnel-runtime-sources/v1'||r.instanceId!==d.instanceId||sources.instanceId!==d.instanceId||r.allocationId!==d.allocationId||sources.allocationId!==d.allocationId)fail('retained material source identity mismatch')
  const historical=Boolean(options.historicalSource),preflights=options.preflights||d.tunnel.preflights||[],sourceFiles=options.sourceFiles||d.build?.source?.files||[],collected=historical?{}:null
  for(const item of r.materials){const actual=await this.boundary.origin(item.id,item.owner,item.kind,item.path,historical?{historicalSource:true,materialReceipt:item,preflights,sourceFiles,sourcePins:options.sourcePins||null,collectedSourcePins:collected}:{});if(JSON.stringify(actual)!==JSON.stringify(item))fail('retained original material changed')}
  for(const secret of sources.secrets){const expected=r.secretResources.find(item=>item.id===secret.id);if(!expected||expected.owner!==secret.owner||expected.sha256!==hash(secret.value))fail('retained secret resource changed');this.secret(secret.id,secret.owner,secret.value)}
  if(this.boundary.secrets.size!==r.secretResources.length)fail('retained secret inventory mismatch')
  for(const plan of r.plans){
   const source=sources.environments.find(item=>item.component===plan.component)
   if(!source||JSON.stringify(Object.keys(source.environment.values))!==JSON.stringify(plan.environmentKeys)||JSON.stringify(source.environment.resourceIds)!==JSON.stringify(plan.resourceIds))fail('retained receiver source missing')
   const environment=this.environment(plan.component,source.environment.values,plan.resourceIds)
   this.boundary.plan(plan.component,plan.bindings,environment)
   const proof=preflights.find(p=>p.component===plan.component)
   if(!proof)fail('retained component lacks original preflight')
   for(const file of proof.files){if(componentFilePolicy(plan.component,file.name,d.tunnel.authentication)!==file.id||!this.boundary.materials.has(file.id))fail('retained material policy mismatch');this.boundary.staged.set(join(this.directory(plan.component),file.name),{component:plan.component,id:file.id})}
  }
  if(historical){
   if(options.sourcePins)for(const id of Object.keys(options.sourcePins))if(!Object.hasOwn(collected,id))fail('original source material missing from restore')
   if(options.onSourcePins)await options.onSourcePins(collected)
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
