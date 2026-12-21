import {fixtureContainerUser,requireFixtureOwner} from './tunnel-identity.mjs'
// Finite acceptance-fixture compartments, not a general secret manager/hook API.
// The caller records original operator-generated material BEFORE staging copies.
import * as fs from 'node:fs/promises'
import {join,relative,resolve,dirname} from 'node:path'
import {isDeepStrictEqual} from 'node:util'
import {X509Certificate} from 'node:crypto'
import {hash,fail,write} from './core.mjs'
import {checkedBrowserAPT} from './browser-apt.mjs'

const inside=(parent,path)=>path===parent||path.startsWith(parent+'/')
const privateKinds=new Set(['leaf-key','realm','enrollment','operator','secret'])
const componentKeys=new Set(['browser','idp','starter-control','starter-a','starter-b','pg-control','pg-a','pg-b','agent-a','agent-b','front','edge-tls-a','edge-tls-b','echo-a','echo-b','issues-a','issues-b'])
function policies(){
 const policies={
  browser:{'tls/front-ca.crt':'ca:front','tls/idp-ca.crt':'ca:idp','tls/ca.crt':'bundle:browser','fetch-trusted.mjs':'source:fetch-trusted','browser-apt-verify.cjs':'source:browser-apt-verify','cdp.json':'config:browser-cdp'},
  idp:{'realm.json':'realm:idp','tls/server.crt':'leaf:idp','tls/server.key':'leaf-key:idp'},
  front:{'front.json':'config:front','tls/server.crt':'leaf:front','tls/server.key':'leaf-key:front'},
  'starter-control':{'oidc.json':'config:oidc-control','idp-ca.crt':'ca:idp','tls/ca.crt':'ca:pg-control','tunnel.json':'config:control','upstream-ca.crt':'bundle:upstream'}
 }
 for(const key of ['a','b']){
  policies['starter-'+key]={'oidc.json':'config:oidc-'+key,'idp-ca.crt':'ca:idp','tls/ca.crt':'ca:pg-'+key}
  policies['agent-'+key]={'edge.json':'config:agent-'+key,'tls/ca.crt':'ca:front','enrollment.json':'enrollment:'+key}
  policies['edge-tls-'+key]={'front.json':'config:edge-tls-'+key,'tls/server.crt':'leaf:edge-'+key,'tls/server.key':'leaf-key:edge-'+key}
  policies['echo-'+key]={'echo.json':'config:echo-'+key}
  policies['issues-'+key]={'native-oidc.json':'secret:issues-native-'+key,'idp-ca.crt':'ca:idp'}
 }
 for(const key of ['control','a','b']){
  policies['pg-'+key]={'tls/ca.crt':'ca:pg-'+key,'tls/server.crt':'leaf:pg-'+key,'tls/server.key':'leaf-key:pg-'+key}
 }
 return policies
}
const filePolicies=policies()
export const retirementStagedPublicMode=0o644
export const sourceMaterialSpecs=Object.freeze({
 'source:fetch-trusted':Object.freeze({path:'scripts/runtime-env/fetch-trusted.mjs',component:'browser',name:'fetch-trusted.mjs'}),
 'source:browser-apt-verify':Object.freeze({path:'scripts/runtime-env/browser-apt-verify.cjs',component:'browser',name:'browser-apt-verify.cjs'})
})
export function sourceMaterialSpec(id){
 const spec=Object.hasOwn(sourceMaterialSpecs,id)?sourceMaterialSpecs[id]:null
 if(!spec)fail('unreviewed source material')
 return spec
}
function historicalPin(pin){
 if(!pin||typeof pin!=='object'||Array.isArray(pin))fail('original source material proof missing')
 const keys=['id','component','name','sourcePath','sourceManifest','material','preflight','staged','classification'].sort()
 if(JSON.stringify(Object.keys(pin).sort())!==JSON.stringify(keys))fail('original source material proof shape invalid')
 return pin
}
export async function verifyHistoricalSourceMaterial(d,{id,owner,kind,path,bytes,mode,sourceFiles,preflights,target}){
 const spec=sourceMaterialSpec(id)
 if(owner!=='public'||kind!=='source')fail('source material owner/kind mismatch')
 const expectedPath=join(d.worktree,spec.path)
 if(path!==expectedPath)fail('source material path drifts from original worktree')
 if(!Array.isArray(sourceFiles)||!Array.isArray(preflights))fail('original source manifest/preflight missing')
 const manifestFiles=sourceFiles.filter(file=>file?.path===spec.path)
 if(manifestFiles.length!==1)fail('original source manifest entry missing or duplicated')
 const manifest=manifestFiles[0]
 if(!/^[a-f0-9]{64}$/.test(manifest.sha256||'')||!Number.isSafeInteger(manifest.mode)||manifest.mode<0||manifest.mode>0o777||!Number.isSafeInteger(manifest.size)||manifest.size<0)fail('original source manifest pin invalid')
 const proofList=preflights.filter(proof=>proof?.component===spec.component)
 if(proofList.length!==1||proofList[0].status!=='passed-before-start')fail('original preflight proof missing or duplicated')
 const proof=proofList[0]
 const files=(proof.files||[]).filter(file=>file?.name===spec.name)
 if(files.length!==1)fail('original staged material proof missing or duplicated')
 const preflightFile=files[0]
 if(componentFilePolicy(spec.component,spec.name,d.tunnel.authentication||'oidc')!==id||preflightFile.id!==id||preflightFile.owner!=='public'||preflightFile.kind!=='source'||preflightFile.sha256!==manifest.sha256||preflightFile.mode!==retirementStagedPublicMode||preflightFile.uid!==process.getuid()||preflightFile.gid!==process.getgid())fail('original staged material proof mismatch')
 const stagedPath=join(d.root,'private/tunnel-components',spec.component,spec.name)
 const staged=await fs.lstat(stagedPath).catch(()=>null)
 if(!staged||!staged.isFile()||staged.isSymbolicLink()||await fs.realpath(stagedPath)!==stagedPath||staged.uid!==process.getuid()||(staged.mode&0o777)!==retirementStagedPublicMode)fail('original staged source file owner/type/mode mismatch')
 const stagedBytes=await fs.readFile(stagedPath)
 if(stagedBytes.length!==manifest.size||hash(stagedBytes)!==manifest.sha256)fail('original staged source file bytes mismatch')
 // Live source path must still be the exact task-owned original path/content; the
 // only permitted mode difference is the reviewed public staging mode 0644.
 if(bytes.length!==manifest.size||hash(bytes)!==manifest.sha256)fail('source material bytes drift from original manifest')
 if(![manifest.mode,retirementStagedPublicMode].includes(mode&0o777))fail('source material live mode outside original/staging recipe')
 const classification=(mode&0o777)===manifest.mode?'exact-source-mode':'staged-mode-normalized'
 const computed={
  id,component:spec.component,name:spec.name,sourcePath:spec.path,
  sourceManifest:{path:manifest.path,mode:manifest.mode,size:manifest.size,sha256:manifest.sha256},
  material:{id,owner,kind,path,sha256:manifest.sha256,bytes:manifest.size,mode:manifest.mode},
  preflight:{component:proof.component,name:preflightFile.name,id:preflightFile.id,owner:preflightFile.owner,kind:preflightFile.kind,uid:preflightFile.uid,gid:preflightFile.gid,mode:preflightFile.mode,sha256:preflightFile.sha256},
  staged:{path:stagedPath,mode:retirementStagedPublicMode,sha256:manifest.sha256,bytes:manifest.size},
  classification
 }
 if(target?.sourcePins&&Object.hasOwn(target.sourcePins,id)){
  const pinned=historicalPin(target.sourcePins[id])
  const strip=value=>JSON.stringify({...value,classification:undefined})
  if(strip(computed)!==strip(pinned))fail('original source material proof changed')
 }
 if(target?.collected)target.collected[id]=computed
 return {material:{id,owner,kind,path,sha256:manifest.sha256,bytes:manifest.size,mode:manifest.mode},proof:computed}
}
export function componentFilePolicy(component,name,authentication='oidc'){
 if(authentication==='local'&&(component==='idp'||name==='idp-ca.crt'||name==='tls/idp-ca.crt'||name==='oidc.json'||name==='native-oidc.json'))return null
 if(!componentKeys.has(component))return null
 if(component==='pg-control'&&name==='entry-catalog.json')return 'seed:pg-control:entry-catalog.json'
 if(component.startsWith('pg-')){const key=component.slice(3);if(new RegExp('^'+key+'-(account-[a-z]+|access-(alpha|beta))\\.json$').test(name))return 'seed:'+component+':'+name}
 return filePolicies[component]?.[name]||null
}
export const requiredComponentFiles=(component,authentication='oidc')=>Object.keys(filePolicies[component]||{}).filter(name=>name!=='enrollment.json'&&componentFilePolicy(component,name,authentication))
function privateOwner(component,id){
 if(id==='secret:issues-native-a'||id==='secret:issues-native-b')return component==='issues-'+id.at(-1)
 if(id==='realm:idp')return component==='idp'
 if(id.startsWith('enrollment:'))return component==='agent-'+id.slice('enrollment:'.length)
 if(id.startsWith('leaf-key:')){
  const key=id.slice('leaf-key:'.length)
  return component===(key==='idp'||key==='front'?key:key.startsWith('pg-')?key:'edge-tls-'+key.slice('edge-'.length))
 }
 return false
}
export class TunnelMounts {
 constructor(d,operatorDirectory,componentRoot){
  this.d=d;this.operatorDirectory=resolve(operatorDirectory);this.componentRoot=resolve(componentRoot);this.materials=new Map();this.staged=new Map();this.plans=new Map();this.secrets=new Map()
 }
 async origin(id,owner,kind,path,options={}){
  if(this.materials.has(id)||!['public','config','source','seed',...privateKinds].includes(kind))fail('duplicate/unknown material origin')
  const expected=['secret:issues-native-a','secret:issues-native-b'].includes(id)?'secret':id.startsWith('leaf-key:')?'leaf-key':id.startsWith('realm:')?'realm':id.startsWith('enrollment:')?'enrollment':id.startsWith('operator:')?'operator':/^(ca|leaf|bundle):/.test(id)?'public':id.startsWith('source:')?'source':id.startsWith('config:')?'config':id.startsWith('seed:')?'seed':null
  if(kind!==expected)fail('material ID/classification mismatch')
  path=resolve(path);const s=await fs.lstat(path)
  if(await fs.realpath(path)!==path||!s.isFile()||s.isSymbolicLink()||s.uid!==process.getuid()||s.size>2*1024**2||privateKinds.has(kind)&&s.mode&0o077)fail('unsafe material origin')
  const bytes=await fs.readFile(path)
  if(kind==='public'){
   const text=bytes.toString(),blocks=text.match(/-----BEGIN CERTIFICATE-----[\s\S]*?-----END CERTIFICATE-----/g)
   if(!blocks?.length||blocks.join('').replace(/\s/g,'')!==text.replace(/\s/g,''))fail('public trust contains non-certificate material')
   for(const block of blocks){const cert=new X509Certificate(block);if(cert.ca===id.startsWith('leaf:'))fail('wrong certificate class')}
  }
  let historicalMaterial=null
  if(kind==='source'){
   if(options.historicalSource){
    const receipt=options.materialReceipt
    if(!receipt||receipt.id!==id||receipt.owner!==owner||receipt.kind!==kind||receipt.path!==path)fail('historical source material receipt mismatch')
    const expected=(options.sourceFiles||[]).find(file=>file.path===sourceMaterialSpec(id).path)
    if(!expected||receipt.sha256!==expected.sha256||receipt.bytes!==expected.size||receipt.mode!==expected.mode)fail('historical source material receipt does not match original manifest')
    const checked=await verifyHistoricalSourceMaterial(this.d,{id,owner,kind,path,bytes,mode:s.mode,sourceFiles:options.sourceFiles,preflights:options.preflights,target:{sourcePins:options.sourcePins,collected:options.collectedSourcePins}})
    // Preserve the original receipt material identity/mode for restore and
    // policy checks; the live/staged files are verified separately above.
    historicalMaterial=checked.material
   }else{
    const sourcePath={'source:fetch-trusted':'scripts/runtime-env/fetch-trusted.mjs','source:browser-apt-verify':'scripts/runtime-env/browser-apt-verify.cjs'}[id],expected=(this.d.tunnel.fixtureBuild||this.d.build).source.files.find(file=>file.path===sourcePath)
    if(!sourcePath||path!==join(this.d.worktree,sourcePath)||!expected||(s.mode&0o777)!==expected.mode||hash(bytes)!==expected.sha256)fail('browser helper is not pinned source')
   }
  }
  const material=historicalMaterial||{id,owner,kind,path,sha256:hash(bytes),bytes:bytes.length,mode:s.mode&0o777}
  if(privateKinds.has(kind))for(const other of this.materials.values())if(privateKinds.has(other.kind)&&other.sha256===material.sha256&&other.owner!==owner)fail('private material reused across owners')
  this.materials.set(id,material);return material
 }
 secret(id,owner,value){
  if(typeof value!=='string'||value.length<16||this.secrets.has(id))fail('invalid private environment resource')
  for(const item of this.secrets.values())if(item.owner!==owner&&item.value===value)fail('private environment resource reused across owners')
  this.secrets.set(id,{id,owner,value,sha256:hash(value)})
 }
 environment(component,values,resourceIds={}){
  for(const [key,value]of Object.entries(values))if(/(?:PASSWORD|SECRET|KEY|TOKEN|DSN|ISSUES_WRITER|ISSUES_READER)$/.test(key)&&value.length>=16&&!resourceIds[key])fail('private environment value lacks explicit resource source')
  for(const [key,id]of Object.entries(resourceIds)){const secret=this.secrets.get(id);if(!secret||secret.owner!==component||values[key]!==secret.value)fail('foreign environment resource source')}
  for(const value of Object.values(values))for(const secret of this.secrets.values())if(value===secret.value&&secret.owner!==component)fail('cross-component environment secret')
  return {values:{...values},resourceIds:{...resourceIds}}
 }
 directory(component){if(!componentKeys.has(component))fail('unknown fixture component');return join(this.componentRoot,component)}
 async stage(component,name,id){
  if(componentFilePolicy(component,name,this.d.tunnel.authentication||'oidc')!==id||name.split('/').some(part=>!part||part==='.'||part==='..'))fail('unreviewed component file')
  const material=this.materials.get(id)
  if(!material||material.kind==='operator'||privateKinds.has(material.kind)&&!privateOwner(component,id)||!['public','source'].includes(material.kind)&&material.owner!==component)fail('foreign private material source')
  const bytes=await fs.readFile(material.path);if(hash(bytes)!==material.sha256)fail('material origin changed')
  const path=join(this.directory(component),name);await fs.mkdir(join(path,'..'),{recursive:true,mode:0o700});await fs.writeFile(path,bytes,{mode:privateKinds.has(material.kind)?0o600:0o644})
  this.staged.set(path,{component,id});return path
 }
 plan(component,bindings,environment){
  if(!componentKeys.has(component)||this.plans.has(component)||new Set(bindings.map(b=>b.target)).size!==bindings.length||bindings.some(b=>b.type!=='bind'||!b.source.startsWith('/')||!b.target.startsWith('/')||typeof b.rw!=='boolean'))fail('invalid component mount plan')
  const plan={component,bindings:bindings.map(b=>({...b})),environment};this.plans.set(component,plan);return plan
 }
 async checkDirectory(component){
  const directory=this.directory(component),seen=[]
  const walk=async path=>{
   const s=await fs.lstat(path)
   if(s.uid!==process.getuid()||s.isSymbolicLink()||await fs.realpath(path)!==path)fail('component material symlink/owner drift')
   if(s.isDirectory()){if(s.mode&0o077)fail('component directory must be private');for(const name of await fs.readdir(path))await walk(join(path,name));return}
   if(!s.isFile()||s.size>2*1024**2)fail('invalid component material file')
   const expected=this.staged.get(path),name=relative(directory,path),material=expected&&this.materials.get(expected.id)
   if(!expected||expected.component!==component||componentFilePolicy(component,name,this.d.tunnel.authentication||'oidc')!==expected.id||!material)fail('unknown component material')
   const bytes=await fs.readFile(path)
   for(const other of this.materials.values())if(privateKinds.has(other.kind)&&other.owner!==component&&hash(bytes)===other.sha256)fail('foreign private material fingerprint')
   // The provider necessarily imports each RP's own client secret; this sole
   // protocol sharing exception applies only to its exact owned realm material.
   for(const secret of this.secrets.values())if(secret.owner!==component&&!(component==='idp'&&expected.id==='realm:idp'&&/^oidc-client:(control|a|b|issues-a|issues-b)$/.test(secret.id))&&bytes.includes(Buffer.from(secret.value)))fail('foreign secret embedded in component config')
   if(hash(bytes)!==material.sha256||privateKinds.has(material.kind)&&s.mode&0o077)fail('component material bytes/mode drift')
   seen.push({name,id:expected.id,owner:material.owner,kind:material.kind,uid:s.uid,gid:s.gid,mode:s.mode&0o777,sha256:material.sha256})
  }
  await walk(directory)
  for(const name of requiredComponentFiles(component,this.d.tunnel.authentication||'oidc'))if(!seen.some(file=>file.name===name))fail('required component material missing')
  for(const [path,entry]of this.staged)if(entry.component===component&&!seen.some(file=>join(directory,file.name)===path))fail('component material disappeared')
  return seen
 }
 async binding(component,binding){
  const build=this.d.tunnel.componentBuilds?.[component]||this.d.tunnel.fixtureBuild||this.d.build,directory=this.directory(component),release=build.releaseDirectory
  const binaries=component.startsWith('issues-')?['tunnel-issues']:component==='browser'||component==='idp'||component==='front'||component.startsWith('edge-tls-')||component.startsWith('echo-')?['tunnel-fixture']:component.startsWith('agent-')?['starteredge','tunnel-fixture']:component.startsWith('pg-')?['starterctl','tunnel-fixture']:['starterd','tunnel-fixture']
  if(component==='starter-control')binaries.push('starteredge','starteredge-artifact.json')
  if(binding.source===directory&&binding.target==='/fixture'&&!binding.rw)return
  if(component==='browser'&&this.d.tunnel?.publicAPT&&binding.source===this.d.tunnel.publicAPT.directory&&binding.target==='/public-apt'&&!binding.rw){const actual=await checkedBrowserAPT(dirname(dirname(this.d.root)));if(!isDeepStrictEqual(actual.files,this.d.tunnel.publicAPT.files))fail('public package provenance changed');for(const name of Object.keys(actual.files)){const bytes=await fs.readFile(join(actual.directory,name));for(const material of this.materials.values())if(privateKinds.has(material.kind)&&hash(bytes)===material.sha256)fail('foreign private material in public package cache');for(const secret of this.secrets.values())if(bytes.includes(Buffer.from(secret.value)))fail('foreign secret in public package cache')}return}
  if(component==='idp'&&binding.source===join(directory,'realm.json')&&binding.target==='/opt/keycloak/data/import/realm.json'&&!binding.rw)return
  for(const name of binaries)if(binding.source===join(release,name)&&binding.target==='/release/'+name&&!binding.rw){const s=await fs.lstat(binding.source);if(!s.isFile()||s.isSymbolicLink()||hash(await fs.readFile(binding.source))!==build.manifest.files[name])fail('public executable bytes differ from Build');return}
  const mutable=component==='browser'?{source:join(this.d.root,'browser-artifacts'),target:join(this.d.root,'browser-artifacts')}:component.startsWith('agent-')?{source:join(this.d.root,'private/tunnel-data',component),target:'/agent-state'}:component.startsWith('pg-')?{source:join(this.d.root,'private/tunnel-data',component),target:'/var/lib/postgresql/data'}:null
  if(mutable&&binding.source===mutable.source&&binding.target===mutable.target&&binding.rw){const s=await fs.lstat(binding.source);if(!s.isDirectory()||s.isSymbolicLink()||await fs.realpath(binding.source)!==binding.source||s.uid!==process.getuid()||s.mode&0o077)fail('mutable component directory identity drift');return}
  fail('unreviewed component binding source/destination')
 }
 async assert(component,actual){
  if(actual.State?.Running)fail('mount preflight must precede process start')
  return this.check(component,actual)
 }
 async retained(component,actual,proof){
  if(proof?.containerId!==actual.Id||proof.component!==component||proof.status!=='passed-before-start'||hash(JSON.stringify(actual.Config.Env))!==proof.environmentSHA256)fail('retained component original proof mismatch')
  const checked=await this.check(component,actual)
  if(!isDeepStrictEqual(checked.files,proof.files)||!isDeepStrictEqual(checked.bindings,proof.bindings))fail('retained component material proof changed')
  return checked
 }
 async check(component,actual){
  const plan=this.plans.get(component);if(!plan)fail('component mount preflight plan required')
  const owner=requireFixtureOwner(this.d.tunnel.runtimeOwner);if(actual.Config.User!==fixtureContainerUser(component,owner))fail('component process user differs from trusted owner profile')
  const mounts=actual.Mounts||[],binds=mounts.filter(m=>m.Type==='bind')
  if(mounts.some(m=>m.Type==='volume')||binds.length!==plan.bindings.length)fail('unexpected/anonymous component mount')
  for(const mount of binds){const expected=plan.bindings.find(b=>b.target===mount.Destination);if(!expected||expected.source!==mount.Source||expected.rw!==mount.RW)fail('actual Docker mount differs from plan');if(inside(this.operatorDirectory,mount.Source)||inside(mount.Source,this.operatorDirectory))fail('operator-private ancestor is mounted');await this.binding(component,expected)}
  const files=await this.checkDirectory(component),env=Object.fromEntries((actual.Config.Env||[]).map(value=>{const i=value.indexOf('=');return [value.slice(0,i),value.slice(i+1)]}))
  for(const [key,value]of Object.entries(plan.environment.values))if(env[key]!==value)fail('actual environment differs from trusted source')
  for(const value of Object.values(env))for(const secret of this.secrets.values())if(value===secret.value&&secret.owner!==component)fail('actual environment contains foreign resource')
  const writableDirectories=await Promise.all(plan.bindings.filter(b=>b.rw).map(async b=>{const s=await fs.lstat(b.source);return {mount:b.target,uid:s.uid,gid:s.gid,mode:s.mode&0o777}}))
  return {component,containerId:actual.Id,status:'passed-before-start',runtimeIdentity:{hostOwner:owner,dockerUser:actual.Config.User,writableDirectories},bindings:plan.bindings.map(({source,target,rw})=>({source,target,rw})),files,environmentResourceIds:plan.environment.resourceIds}
 }
 async receipt(path){
  await write(path,{format:'starter-tunnel-material-provenance/v1',instanceId:this.d.instanceId,allocationId:this.d.allocationId,materials:[...this.materials.values()],secretResources:[...this.secrets.values()].map(({id,owner,sha256})=>({id,owner,sha256})),plans:[...this.plans.values()].map(({component,bindings,environment})=>({component,bindings,environmentKeys:Object.keys(environment.values),resourceIds:environment.resourceIds}))})
 }
}
