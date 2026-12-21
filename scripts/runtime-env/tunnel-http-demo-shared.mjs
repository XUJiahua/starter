// A second, offline deployment phase for the reviewed shared example. It writes
// a fresh child only; governance, catalogue approval and IdP changes stay explicit.
import * as fs from 'node:fs/promises'
import {join,dirname,basename,resolve,isAbsolute} from 'node:path'
import {createHash,randomBytes,randomUUID} from 'node:crypto'
import {isIP} from 'node:net'
import {loadArtifact} from './artifact.mjs'
import {parseDemoJSON} from './tunnel-http-demo.mjs'

const hash=v=>createHash('sha256').update(v).digest('hex')
const json=v=>JSON.stringify(v,null,2)+'\n'
const fail=()=>{throw new Error('shared deployment binding refused')}
const object=v=>v&&typeof v==='object'&&!Array.isArray(v)
const closed=(v,keys)=>{if(!object(v)||Object.keys(v).some(k=>!keys.includes(k)))fail()}
const uuid=v=>typeof v==='string'&&/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(v)
const name=v=>typeof v==='string'&&/^[a-z][a-z0-9-]{0,62}$/.test(v)
const bindingOutput=(root,output)=>isAbsolute(output)&&resolve(output)===output&&dirname(output)===root&&/^shared(?:-[a-z0-9][a-z0-9-]{0,31})?$/.test(basename(output))
const fileBind=(source,target,read_only=true)=>({type:'bind',source,target,read_only,bind:{create_host_path:false}})

export function validateSharedBinding(input){
 closed(input,['format','mode','sites','allowedIdpIPs','entryId'])
 if(input.format!=='starter-http-demo-shared/v1'||!['local','native'].includes(input.mode))fail()
 if(input.entryId!==undefined&&!uuid(input.entryId))fail()
 closed(input.sites,['a','b'])
 const ids=new Set(),tenants=new Set()
 for(const key of ['a','b']){
  const site=input.sites[key];closed(site,input.mode==='native'?['siteId','tenant','subjects']:['siteId','tenant'])
  if(!uuid(site.siteId)||ids.has(site.siteId)||!name(site.tenant)||tenants.has(site.tenant))fail()
  if(input.mode==='native'&&(!object(site.subjects)||Object.keys(site.subjects).length<1||Object.keys(site.subjects).length>64))fail()
  for(const [sub,writer]of Object.entries(site.subjects||{}))if(!sub.length||Buffer.byteLength(sub)>255||/[\r\n\x00]/.test(sub)||typeof writer!=='boolean')fail()
  ids.add(site.siteId);tenants.add(site.tenant)
 }
 if(input.mode==='local'){if(input.allowedIdpIPs!==undefined)fail();return input}
 // Public IdP DNS answers are deployment pins, not browser inputs. This demo
 // never accepts a private/loopback IdP or an inherited trust override.
 if(!Array.isArray(input.allowedIdpIPs)||!input.allowedIdpIPs.length||input.allowedIdpIPs.length>8||new Set(input.allowedIdpIPs).size!==input.allowedIdpIPs.length)fail()
 for(const ip of input.allowedIdpIPs){
  if(isIP(ip)===6){
   if(new URL('http://['+ip+']').hostname!=='['+ip+']'||! /^[23]/.test(ip)||ip.startsWith('2001:db8:'))fail()
   continue
  }
  if(isIP(ip)!==4)fail()
  const [a,b]=ip.split('.').map(Number)
  if(a===0||a===10||a===127||a>=224||a===169&&b===254||a===172&&b>=16&&b<=31||a===192&&b===168||a===100&&b>=64&&b<=127||a===198&&(b===18||b===19))fail()
 }
 return input
}

export function compileSharedDemo({input,baseOwner,baseFiles,artifact,scriptSHA256,output}){
 validateSharedBinding(input)
 if(!/^[a-f0-9]{64}$/.test(scriptSHA256)||!artifact.manifest.files['tunnel-issues']||!bindingOutput(baseOwner.root,output)||baseOwner.sourceHash!==artifact.source.sourceHash||baseOwner.sourceCommit!==artifact.source.commit||baseOwner.buildId!==artifact.buildId||baseOwner.artifactSHA256!==artifact.artifactSHA256)fail()
 const compose=structuredClone(JSON.parse(baseFiles['compose.json'])),config=JSON.parse(baseFiles['config/tunnel.json']),files={},root=baseOwner.root
 for(const key of ['a','b'])for(const prefix of ['app','pg','install','ctl'])delete compose.services[prefix+'-'+key]
 // Compose files live in different directories. Materialize absolute sources
 // rather than depend on invocation order or a second Compose project.
 for(const service of Object.values(compose.services)){
  service.env_file=service.env_file?.map(p=>resolve(root,p))
  for(const volume of service.volumes||[])volume.source=resolve(root,volume.source)
 }
 const credentials={format:'starter-http-demo-shared-credentials/v1',clients:{}}
 const shared={scriptSHA256,adapter:'example-shared-v1',build:artifact.manifest.files['tunnel-issues'],routes:[],...(input.mode==='native'?{oidcIssuer:baseOwner.origins.idp+'/realms/'+baseOwner.realm}:{})}
 const baseService=compose.services['agent-a']
 for(const key of ['a','b']){
  const site=input.sites[key],network='site-'+key,subnet=compose.networks[network].ipam.config[0].subnet
  const octets=subnet.split('/')[0].split('.');octets[3]=String(Number(octets[3])+2);const ip=octets.join('.')
  const clientId='starter-demo-issues-'+key,clientSecret=randomBytes(32).toString('hex'),callbackURL=baseOwner.origins.a+'/_starter/oidc/callback/'+site.siteId
  const targetURL='http://issues-'+key+'.internal:8082'
  shared.routes.push({tenant:site.tenant,siteId:site.siteId,targetURL,...(input.mode==='native'?{oidcClientId:clientId}:{})})
  if(input.mode==='native')credentials.clients[key]={clientId,clientSecret,callbackURL}
  else {credentials.applications??={};credentials.applications[key]={writer:randomBytes(32).toString('hex'),reader:randomBytes(32).toString('hex')}}
  const oidc={issuer:shared.oidcIssuer,clientId,clientSecret,callbackURL,allowedIPs:input.allowedIdpIPs,subjects:site.subjects}
  const proxy=JSON.parse(baseFiles['config/oidc.json']).ssrf.egressProxy
  if(proxy)oidc.egressProxy=proxy
  if(input.mode==='native'){
   const raw=json(oidc);if(Buffer.byteLength(raw)>16384)fail()
   files['oidc-'+key+'.json']=raw
  }
  const runtime={...structuredClone(baseService),profiles:undefined,entrypoint:['/release/tunnel-issues'],command:['serve'],env_file:undefined,environment:{ISSUES_PRIVATE_IP:ip,ISSUES_TENANT:site.tenant,ISSUES_CAPTION:key==='a'?'甲站':'乙站',ISSUES_ORIGIN:baseOwner.origins.a,...(input.mode==='native'?{ISSUES_OIDC_CONFIG:'/config/oidc.json'}:{ISSUES_WRITER:credentials.applications[key].writer,ISSUES_READER:credentials.applications[key].reader}),SSL_CERT_FILE:'/release/ca-certificates.crt'},volumes:[fileBind(baseOwner.releaseDirectory,'/release'),...(input.mode==='native'?[fileBind(join(output,'oidc-'+key+'.json'),'/config/oidc.json')]:[])],networks:{[network]:{ipv4_address:ip,aliases:['issues-'+key+'.internal']}},labels:{...baseService.labels,'starter.demo.component':'issues-'+key}}
  compose.services['issues-'+key]=runtime
  const edge=JSON.parse(baseFiles['config/edge-'+key+'.json']);edge.rules=[{cidr:subnet,host:'issues-'+key+'.internal',ports:[8082]}]
  files['edge-'+key+'.json']=json(edge)
  for(const prefix of ['agent','register']){
   const service=compose.services[prefix+'-'+key]
   service.volumes=service.volumes.map(v=>v.target==='/config/edge.json'?fileBind(join(output,'edge-'+key+'.json'),v.target):v)
  }
  if(input.mode==='native')files['client-'+key+'.json']=json({clientId,secret:clientSecret,enabled:true,protocol:'openid-connect',publicClient:false,standardFlowEnabled:true,directAccessGrantsEnabled:false,implicitFlowEnabled:false,serviceAccountsEnabled:false,redirectUris:[callbackURL],webOrigins:[baseOwner.origins.a],attributes:{'pkce.code.challenge.method':'S256','post.logout.redirect.uris':''},protocolMappers:[{name:'starter-audience',protocol:'openid-connect',protocolMapper:'oidc-audience-mapper',consentRequired:false,config:{'included.client.audience':clientId,'id.token.claim':'false','access.token.claim':'true','introspection.token.claim':'true'}}]})
 }
 // Preserve the Go EntryDefinition/SharedProfile JSON field order. Only bounded
 // ASCII identifiers/URLs enter this digest. The actual offline plan must agree.
 const entry={shared,id:input.entryId??randomUUID(),publicHost:new URL(baseOwner.origins.a).host}
 config.applicationHosts=[entry.publicHost]
 config.sharedEntryDigests={[entry.publicHost]:hash(JSON.stringify(entry))}
 files['tunnel.json']=json(config)
 files['entry-catalog.json']=json({consoleURL:baseOwner.origins.control,entries:[entry],mappings:[]})
 for(const [service,target,source]of [['app-control','/config/tunnel.json','tunnel.json'],['ctl-control','/config/entry-catalog.json','entry-catalog.json']])compose.services[service].volumes=compose.services[service].volumes.map(v=>v.target===target?fileBind(join(output,source),target):v)
 files['credentials.json']=json(credentials);files['compose.json']=json(compose)
 const owner={format:'starter-http-demo-shared-owner/v1',root:output,entryId:entry.id,mode:input.mode,project:baseOwner.project,baseRoot:root,sourceCommit:artifact.source.commit,sourceHash:artifact.source.sourceHash,buildId:artifact.buildId,artifactSHA256:artifact.artifactSHA256,origins:baseOwner.origins,sharedOrigin:baseOwner.origins.a,realm:baseOwner.realm,releaseDirectory:baseOwner.releaseDirectory,runtimeState:'not-started',dataPersistence:'control-pg-durable; issues-in-memory-synthetic',sites:Object.fromEntries(['a','b'].map(k=>[k,{siteId:input.sites[k].siteId,tenant:input.sites[k].tenant}])),files:Object.fromEntries(Object.entries(files).map(([p,v])=>[p,hash(v)]))}
 return {files,owner,compose}
}

async function privateFile(path){
 const st=await fs.lstat(path)
 if(await fs.realpath(path)!==path)fail()
 if(!st.isFile()||(st.mode&0o777)!==0o600||st.uid!==process.getuid()||st.size>1024*1024)fail()
 return fs.readFile(path,'utf8')
}
export async function prepareSharedDemo({deployment,inputFile,output}){
 if(!isAbsolute(deployment)||resolve(deployment)!==deployment||await fs.realpath(deployment)!==deployment||!bindingOutput(deployment,output))fail()
 const st=await fs.lstat(deployment);if((st.mode&0o777)!==0o700||st.uid!==process.getuid())fail()
 const ownerRaw=await privateFile(join(deployment,'owner.json')),owner=JSON.parse(ownerRaw)
 if(owner.format!=='starter-http-demo-owner/v1'||owner.root!==deployment||owner.uid!==process.getuid()||owner.releaseDirectory!==join(deployment,'release')||!object(owner.files))fail()
 const baseFiles={}
 for(const [path,pin]of Object.entries(owner.files)){
  if(!/^(?:[a-z0-9-]+\/)*[a-z0-9.-]+$/.test(path)||path.includes('..'))fail()
  const raw=await privateFile(join(deployment,path));if(hash(raw)!==pin)fail();baseFiles[path]=raw
 }
 const artifact=await loadArtifact(join(owner.releaseDirectory,'manifest.json'))
 const sourceRoot=new URL('../../',import.meta.url)
 for(const path of ['scripts/runtime-env/tunnel-http-demo-shared.mjs','examples/tunnel-issues/oidc_transport.go','examples/tunnel-issues/oidc_proxy.go']){
  const pin=hash(await fs.readFile(new URL(path,sourceRoot)))
  if(!artifact.source.files.some(f=>f.path===path&&f.sha256===pin))fail()
 }
 const scriptSHA256=hash(await fs.readFile(new URL('server/internal/starter/tunnel/issues.js',sourceRoot)))
 if(artifact.manifest.sharedExample?.scriptSHA256!==scriptSHA256)fail()
 const input=validateSharedBinding(parseDemoJSON(await privateFile(inputFile)))
 const plan=compileSharedDemo({input,baseOwner:owner,baseFiles,artifact,scriptSHA256,output})
 plan.owner.baseOwnerSHA256=hash(ownerRaw)
 // Every validation precedes the first write. Existing output, symlinks or a
 // partially prepared binding are never overwritten or silently adopted.
 await fs.mkdir(output,{mode:0o700})
 for(const [path,raw]of Object.entries(plan.files))await fs.writeFile(join(output,path),raw,{mode:0o600,flag:'wx'})
 await fs.writeFile(join(output,'owner.json'),json(plan.owner),{mode:0o600,flag:'wx'})
 return {format:'starter-http-demo-shared-prepared/v1',status:'prepared-not-started',project:owner.project,sourceCommit:artifact.source.commit,buildId:artifact.buildId,privateDirectory:output,publicCutover:false}
}
