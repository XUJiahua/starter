// Offline deployment compiler. It never starts Docker, edits DNS, or adopts an
// Environment allocation. Compose owns only the new explicitly named project.
import * as fs from 'node:fs/promises'
import {dirname,join,resolve,isAbsolute} from 'node:path'
import {randomBytes,randomUUID,createHash} from 'node:crypto'
import {isIP} from 'node:net'
import {fileURLToPath} from 'node:url'
import {loadArtifact} from './artifact.mjs'
import {linuxTarget} from './platform.mjs'
import {fixtureImageReference} from './tunnel-images.mjs'

export const demoFormat='starter-http-demo/v1'
export const demoSocket='/run/starter/postgresql'
const keys=['control','a','b'],secret=()=>randomBytes(32).toString('hex')
const digest=value=>createHash('sha256').update(value).digest('hex')
const refuse=message=>{throw new Error(message)}
const record=value=>value&&typeof value==='object'&&!Array.isArray(value)
function closed(value,allowed){if(!record(value)||Object.keys(value).some(k=>!allowed.includes(k)))refuse('unknown or invalid demo configuration field')}
export function parseDemoJSON(raw){
 if(typeof raw!=='string'||Buffer.byteLength(raw)>64*1024)refuse('bounded demo JSON required')
 const value=JSON.parse(raw),tokens=raw.match(/"(?:[^"\\]|\\.)*"|[{}\[\]:,]|true|false|null|-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/g)||[],stack=[]
 for(let i=0;i<tokens.length;i++){
  const t=tokens[i]
  if(t==='{')stack.push(new Set())
  else if(t==='[')stack.push(null)
  else if(t==='}'||t===']')stack.pop()
  else if(t.startsWith('"')&&tokens[i+1]===':'){
   const k=JSON.parse(t),keys=stack.at(-1)
   if(keys.has(k))refuse('duplicate demo JSON field')
   keys.add(k)
  }
 }
 return value
}
export function parseDemoConfig(raw){const value=parseDemoJSON(raw);validateDemoConfig(value);return value}
function origin(value){
 let u;try{u=new URL(value)}catch{refuse('exact public HTTPS origin required')}
 if(typeof value!=='string'||u.protocol!=='https:'||u.href!==value+'/'||u.username||u.password||u.hash||u.search||u.pathname!=='/'||isIP(u.hostname)||!u.hostname.includes('.')||u.hostname.length>253||u.hostname.split('.').some(p=>!/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(p))||/(?:^|\.)(?:localhost|local|internal|test)$/.test(u.hostname)||!['','8443'].includes(u.port))refuse('exact public HTTPS origin required')
 return u.origin
}
function oidcProxy(value){
 if(value===undefined)return ''
 if(typeof value!=='string')refuse('canonical local IPv4 OIDC proxy required')
 if(value==='')return ''
 const match=/^http:\/\/((?:\d{1,3}\.){3}\d{1,3}):([1-9]\d{0,4})$/.exec(value)
 if(!match||isIP(match[1])!==4||Number(match[2])>65535)refuse('canonical local IPv4 OIDC proxy required')
 const [a,b]=match[1].split('.').map(Number)
 if(!(a===127||a===10||a===192&&b===168||a===172&&b>=16&&b<=31))refuse('canonical local IPv4 OIDC proxy required')
 return value
}
export function validateDemoConfig(value){
 closed(value,['format','project','origins','ports','tunnelId','credentialsFile','idpIngressSubnet','oidcEgressProxy','agentTunnelProxy','gatewayAdmissionMilliseconds'])
 if(value.gatewayAdmissionMilliseconds!==undefined&&(!Number.isSafeInteger(value.gatewayAdmissionMilliseconds)||value.gatewayAdmissionMilliseconds<2000||value.gatewayAdmissionMilliseconds>5000))refuse('gateway admission milliseconds must be an integer from 2000 to 5000')
 if(value.format!==demoFormat||!/^starter-demo-[a-z0-9][a-z0-9-]{0,30}$/.test(value.project||''))refuse('new explicitly named starter-demo project required')
 closed(value.origins,[...keys,'idp']);closed(value.ports,['control','idp'])
 const origins=Object.fromEntries([...keys,'idp'].map(k=>[k,origin(value.origins[k])]))
 if(new Set(Object.values(origins).map(v=>new URL(v).hostname)).size!==4)refuse('four distinct public hostnames required')
 for(const key of ['control','idp'])if(!Number.isInteger(value.ports[key])||value.ports[key]<1024||value.ports[key]>65535)refuse('explicit unprivileged loopback ports required')
 if(value.ports.control===value.ports.idp)refuse('distinct loopback ports required')
 if(!/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(value.tunnelId||''))refuse('dedicated tunnel UUID required')
 if(typeof value.credentialsFile!=='string'||!isAbsolute(value.credentialsFile)||resolve(value.credentialsFile)!==value.credentialsFile||/[\x00-\x20$]/.test(value.credentialsFile))refuse('absolute dedicated connector credential path required')
 const subnet=value.idpIngressSubnet===undefined?'10.245.248.0/29':value.idpIngressSubnet
 const match=/^10\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\/29$/.exec(subnet)
 if(!match||match.slice(1).some(v=>String(Number(v))!==v||Number(v)>255)||Number(match[3])%32!==0)refuse('canonical private IPv4 /29 at a /27 boundary required')
 const base=subnet.slice(0,subnet.lastIndexOf('.')+1),offset=Number(match[3])
 return {format:demoFormat,project:value.project,origins,ports:{...value.ports},tunnelId:value.tunnelId,credentialsFile:value.credentialsFile,idpIngressSubnet:subnet,idpGateway:base+(offset+1),idpAddress:base+(offset+2),oidcEgressProxy:oidcProxy(value.oidcEgressProxy),agentTunnelProxy:oidcProxy(value.agentTunnelProxy),gatewayAdmissionMilliseconds:value.gatewayAdmissionMilliseconds}
}
export function demoDSN(user,password){
 if(!['app','owner'].includes(user)||!/^[a-f0-9]{64}$/.test(password))refuse('generated local database role required')
 const query=new URLSearchParams({host:demoSocket,sslmode:'disable'})
 // WHATWG URL refuses userinfo with an empty authority; pgx/libpq explicitly
 // support it for Unix sockets. Do not add a dummy TCP host to the actual DSN.
 return 'postgres://'+user+':'+password+'@/business?'+query
}
const bind=(source,target,readOnly=true)=>({type:'bind',source,target,read_only:readOnly,bind:{create_host_path:false}})
const json=value=>JSON.stringify(value,null,2)+'\n'
const env=value=>Object.entries(value).map(([k,v])=>k+'='+v+'\n').join('')

export function requireDemoPlatform(compose,artifact){
 if(artifact.manifest?.target!==linuxTarget)refuse('native demo release required')
 for(const [key,service] of Object.entries(compose.services)){
  if(service.platform!==linuxTarget||service.image!==fixtureImageReference(key==='idp'?'keycloak':'postgres16'))refuse('native pinned service image required')
 }
}

export function compileDemo(input,{releaseDirectory,artifact,uid,gid,output}){
 const config=validateDemoConfig(input)
 if(!Number.isSafeInteger(uid)||uid<1||!Number.isSafeInteger(gid)||gid<1||!isAbsolute(output)||!isAbsolute(releaseDirectory)||/[\x00-\x1f$]/.test(output+releaseDirectory))refuse('unprivileged owner and absolute deployment paths required')
 const {project,origins,ports}=config,realm='demo-'+randomUUID(),labels={'starter.demo.project':project,'starter.demo.source':artifact.source.commit,'starter.demo.build':artifact.buildId}
 const pg=fixtureImageReference('postgres16'),kc=fixtureImageReference('keycloak')
 const files={},directories=new Set(['config','env','state','keycloak-import'])
 const subnetBase=config.idpIngressSubnet.slice(0,config.idpIngressSubnet.lastIndexOf('.')+1),subnetOffset=Number(config.idpIngressSubnet.split('.').at(-1).split('/')[0])
 const siteSubnets={a:subnetBase+(subnetOffset+8)+'/29',b:subnetBase+(subnetOffset+16)+'/29'}
 // Docker internal networks do not support this host-loopback publication on
 // current engines. Isolation is a dedicated bridge containing only IdP, a
 // 127.0.0.1 published port, and trust restricted to its exact host gateway.
 const services={},networks={'control-egress':{},'site-a':{ipam:{config:[{subnet:siteSubnets.a}]}},'site-b':{ipam:{config:[{subnet:siteSubnets.b}]}},'idp-ingress':{internal:false,ipam:{config:[{subnet:config.idpIngressSubnet,gateway:config.idpGateway}]}}}
 for(const n of Object.values(networks))n.labels=labels
 const credentials={format:'starter-http-demo-credentials/v1',realm,idp:{adminUsername:'demo-operator',adminPassword:secret(),username:'demo-person',password:secret()},applications:{},clients:{}}
 const base={image:pg,platform:linuxTarget,user:uid+':'+gid,cap_drop:['ALL'],security_opt:['no-new-privileges:true'],init:true,labels,mem_limit:'256m',pids_limit:128,tmpfs:['/tmp:rw,size=64m,mode=1777']}
 const add=(name,spec)=>{services[name]={...structuredClone(base),...spec,labels:{...labels,'starter.demo.component':name}}}
 const put=(path,value)=>{files[path]=typeof value==='string'?value:json(value)}
 put('config/oidc.json',{'provider-secret-key-env':'STARTER_PROVIDER_SECRET_KEY','session-key-env':'STARTER_SESSION_KEY',ssrf:{allowedHttpsPorts:[Number(new URL(origins.idp).port||443)],...(config.oidcEgressProxy?{egressProxy:config.oidcEgressProxy}:{})}})
 const entries=['a','b'].map(k=>({id:randomUUID(),publicHost:new URL(origins[k]).host}))
 put('config/entry-catalog.json',{consoleURL:origins.control,entries,mappings:[]})
 // Only B is needed to create sites before the separate, reviewed shared
 // profile binds A. A catalogue hostname cannot later change profile.
 put('config/site-bootstrap.json',{consoleURL:origins.control,entries:[entries[1]],mappings:[]})
 for(const k of keys){
  const role={operator:secret(),owner:secret(),app:secret()},bootstrapPassword=secret(),network=k==='control'?'control-egress':'site-'+k
  credentials.applications[k]={username:'demo-admin',temporaryPassword:bootstrapPassword}
  credentials.clients[k]={clientId:'starter-demo-'+k,secret:secret(),origin:origins[k]}
  directories.add('state/pg-'+k);directories.add('state/socket-'+k)
  const socket=bind('./state/socket-'+k,demoSocket,false),release=bind(releaseDirectory,'/release')
  put('config/roles-'+k+'.sql',`CREATE ROLE owner LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '${role.owner}';\nCREATE ROLE app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '${role.app}';\nCREATE DATABASE business OWNER owner;\n`)
  put('env/pg-'+k+'.env',env({POSTGRES_USER:'operator',POSTGRES_PASSWORD:role.operator,POSTGRES_DB:'postgres',POSTGRES_INITDB_ARGS:'--auth-local=scram-sha-256 --auth-host=reject',POSTGRES_HOST_AUTH_METHOD:'reject',PGDATA:'/var/lib/postgresql/data'}))
  // The official image's bootstrap psql uses /var/run/postgresql. Mount the
  // same private socket directory at the fixed app path in consumer containers.
  add('pg-'+k,{env_file:['./env/pg-'+k+'.env'],network_mode:'none',volumes:[{...socket,target:'/var/run/postgresql'},bind('./state/pg-'+k,'/var/lib/postgresql/data',false),bind('./config/roles-'+k+'.sql','/docker-entrypoint-initdb.d/roles.sql')],command:['postgres','-c','listen_addresses=','-c','unix_socket_directories=/var/run/postgresql','-c','unix_socket_permissions=0770','-c','shared_buffers=16MB','-c','max_wal_size=128MB','-c','min_wal_size=32MB'],healthcheck:{test:['CMD-SHELL','PGPASSWORD="$$POSTGRES_PASSWORD" psql -X -h /var/run/postgresql -U operator -d business -Atqc "SELECT 1"'],interval:'2s',timeout:'2s',retries:60},stop_grace_period:'30s'})
  put('env/app-'+k+'.env',env({STARTER_LISTEN:'0.0.0.0:8080',STARTER_PUBLIC_URL:origins[k],STARTER_DATABASE_DSN:demoDSN('app',role.app),STARTER_AUTH_MODE:'mixed',STARTER_OIDC_CONFIG:'/config/oidc.json',STARTER_PROVIDER_SECRET_KEY:randomBytes(32).toString('base64'),STARTER_SESSION_KEY:randomBytes(32).toString('base64'),STARTER_OBSERVE_TOKEN:secret(),SSL_CERT_FILE:'/release/ca-certificates.crt',...(k==='control'&&config.gatewayAdmissionMilliseconds!==undefined?{STARTER_GATEWAY_ADMISSION_MS:config.gatewayAdmissionMilliseconds}:{})}))
  // A published release directory can be group-writable on the operator host.
  // The runtime's strict download bundle must see a fresh fixed directory with
  // only the two exact read-only files, never inherit that host directory mode.
  const appMounts=[release,bind('./config/oidc.json','/config/oidc.json'),{...socket,read_only:true},...(k==='control'?[bind(join(releaseDirectory,'starterd'),'/starterd'),bind(join(releaseDirectory,'starteredge'),'/usr/share/starter/agent/starteredge'),bind(join(releaseDirectory,'starteredge-artifact.json'),'/usr/share/starter/agent/starteredge-artifact.json')]:[])]
  const noPGVolume=[...base.tmpfs,'/var/lib/postgresql/data:rw,size=1m,mode=0700']
  add('app-'+k,{entrypoint:[k==='control'?'/starterd':'/release/starterd'],command:[],env_file:['./env/app-'+k+'.env'],volumes:appMounts,tmpfs:noPGVolume,read_only:true,networks:{[network]:{aliases:k==='control'?['starter-control']:['app-'+k+'.internal']}},depends_on:{['pg-'+k]:{condition:'service_healthy'}},...(k==='control'?{ports:[{host_ip:'127.0.0.1',published:String(ports.control),target:8080,protocol:'tcp'}]}:{}),stop_grace_period:'30s'})
  put('env/install-'+k+'.env',env({STARTER_DATABASE_DSN:demoDSN('owner',role.owner),PGHOST:demoSocket,PGUSER:'operator',PGPASSWORD:role.operator,PGDATABASE:'business'}))
  put('env/ctl-'+k+'.env',env({STARTER_DATABASE_DSN:demoDSN('owner',role.owner),STARTER_DEMO_BOOTSTRAP_PASSWORD:bootstrapPassword}))
  put('config/install-'+k+'.sh','set -eu\n/release/starterctl install\npsql -X -v ON_ERROR_STOP=1 -v app_role=app -f /release/runtime-grants.sql\n')
  add('install-'+k,{profiles:['operator'],entrypoint:['sh','/config/install.sh'],command:[],network_mode:'none',env_file:['./env/install-'+k+'.env'],volumes:[socket,release,bind('./config/install-'+k+'.sh','/config/install.sh')],tmpfs:noPGVolume,depends_on:{['pg-'+k]:{condition:'service_healthy'}}})
  add('ctl-'+k,{profiles:['operator'],entrypoint:['/release/starterctl'],command:['check'],network_mode:'none',env_file:['./env/ctl-'+k+'.env'],tmpfs:noPGVolume,volumes:[socket,release,bind('./config/entry-catalog.json','/config/entry-catalog.json'),...(k==='control'?[bind('./config/site-bootstrap.json','/config/site-bootstrap.json')]:[])]})
 }
 for(const k of ['a','b']){
  directories.add('state/agent-'+k)
  put('config/edge-'+k+'.json',{controlURL:origins.control,credentialFile:'/agent-state/credential.json',rules:[{cidr:siteSubnets[k],host:'app-'+k+'.internal',ports:[8080]}],...(config.agentTunnelProxy?{tunnelProxy:config.agentTunnelProxy}:{})})
  const volumes=[bind(releaseDirectory,'/release'),bind('./config/edge-'+k+'.json','/config/edge.json'),bind('./state/agent-'+k,'/agent-state',false)]
  const tmpfs=[...base.tmpfs,'/var/lib/postgresql/data:rw,size=1m,mode=0700']
  const instance='${STARTER_AGENT_'+k.toUpperCase()+'_ID:-}'
  add('agent-'+k,{profiles:['agents'],entrypoint:['/release/starteredge'],command:['run','-config','/config/edge.json','-instance',instance],environment:{SSL_CERT_FILE:'/release/ca-certificates.crt'},volumes,tmpfs,read_only:true,networks:['site-'+k],mem_limit:'128m'})
  add('register-'+k,{profiles:['operator'],entrypoint:['/release/starteredge'],command:['register','-config','/config/edge.json','-instance',instance,'-control-origin',origins.control],stdin_open:true,tty:true,environment:{SSL_CERT_FILE:'/release/ca-certificates.crt'},volumes,tmpfs,read_only:true,networks:['site-'+k],mem_limit:'128m'})
 }
 const clients=Object.values(credentials.clients).map(c=>({clientId:c.clientId,secret:c.secret,enabled:true,protocol:'openid-connect',publicClient:false,standardFlowEnabled:true,directAccessGrantsEnabled:false,implicitFlowEnabled:false,serviceAccountsEnabled:false,redirectUris:[],webOrigins:[c.origin],attributes:{'pkce.code.challenge.method':'S256','post.logout.redirect.uris':''},protocolMappers:[{name:'starter-audience',protocol:'openid-connect',protocolMapper:'oidc-audience-mapper',consentRequired:false,config:{'included.client.audience':c.clientId,'id.token.claim':'false','access.token.claim':'true','introspection.token.claim':'true'}}]}))
 put('keycloak-import/realm.json',{id:randomUUID(),realm,enabled:true,sslRequired:'all',loginTheme:'keycloak.v2',bruteForceProtected:true,accessTokenLifespan:300,clients,users:[{username:credentials.idp.username,enabled:true,emailVerified:true,firstName:'Demo',lastName:'Person',email:'demo@invalid.example',credentials:[{type:'password',value:credentials.idp.password,temporary:false}]}]})
 directories.add('state/idp')
 put('env/idp.env',env({KC_BOOTSTRAP_ADMIN_USERNAME:credentials.idp.adminUsername,KC_BOOTSTRAP_ADMIN_PASSWORD:credentials.idp.adminPassword}))
 // The pinned Keycloak image supports arbitrary nonroot UIDs via image group
 // 0, as in the existing reviewed fixture. No capability or host root is added.
 add('idp',{image:kc,user:uid+':0',mem_limit:'1g',pids_limit:512,env_file:['./env/idp.env'],volumes:[bind('./keycloak-import/realm.json','/opt/keycloak/data/import/realm.json'),bind('./state/idp','/opt/keycloak/data',false)],networks:{'idp-ingress':{ipv4_address:config.idpAddress}},ports:[{host_ip:'127.0.0.1',published:String(ports.idp),target:8080,protocol:'tcp'}],command:['start','--import-realm','--hostname='+origins.idp,'--db=dev-file','--http-enabled=true','--http-host=0.0.0.0','--http-port=8080','--proxy-headers=xforwarded','--proxy-trusted-addresses='+config.idpGateway+'/32'],stop_grace_period:'30s'})
 const ingress=[]
 for(const k of keys)ingress.push({hostname:new URL(origins[k]).hostname,service:'http://127.0.0.1:'+ports.control,originRequest:{httpHostHeader:new URL(origins[k]).host}})
 const idpHost=new URL(origins.idp).hostname,idpService='http://127.0.0.1:'+ports.idp,idpRequest={httpHostHeader:new URL(origins.idp).host}
 const segment='[A-Za-z0-9_-]+(?:\\.[A-Za-z0-9_-]+)*'
 ingress.push({hostname:idpHost,path:'^/realms/'+realm+'(?:/(?:\\.well-known|'+segment+'))*/?$',service:idpService,originRequest:idpRequest},{hostname:idpHost,path:'^/resources/(?:'+segment+'/)*'+segment+'$',service:idpService,originRequest:idpRequest},{hostname:idpHost,service:'http_status:403'},{service:'http_status:404'})
 put('cloudflared.json',{tunnel:config.tunnelId,'credentials-file':config.credentialsFile,ingress})
 put('credentials.json',credentials)
 const compose={name:project,services,networks}
 requireDemoPlatform(compose,artifact)
 put('compose.json',compose)
 const owner={format:'starter-http-demo-owner/v1',project,uid,gid,root:output,sourceCommit:artifact.source.commit,sourceHash:artifact.source.sourceHash,buildId:artifact.buildId,artifactSHA256:artifact.artifactSHA256,releaseDirectory,origins,realm,ports,socket:demoSocket,transport:'cloudflare-edge-http-origin',runtimeState:'not-started',cloudflaredManaged:false}
 put('owner.json',{...owner,files:Object.fromEntries(Object.entries(files).map(([name,raw])=>[name,digest(raw)]))})
 return {files,directories:[...directories],compose,owner}
}

export async function prepareDemo({configFile,artifactFile,output}){
 if(!isAbsolute(output)||resolve(output)!==output||/[\x00-\x1f$]/.test(output)||output.length>200)refuse('new absolute deployment directory required')
 const sourceRoot=fileURLToPath(new URL('../../',import.meta.url)).replace(/\/$/,'')
 if(output===sourceRoot||output.startsWith(sourceRoot+'/'))refuse('demo secrets must stay outside the source checkout')
 const input=parseDemoConfig(await fs.readFile(configFile,'utf8')),config=validateDemoConfig(input)
 const artifact=await loadArtifact(artifactFile)
 if(output===artifact.releaseDirectory||output.startsWith(artifact.releaseDirectory+'/'))refuse('demo secrets must stay outside the release')
 const runtimeSource='server/cmd/starterd/config.go',runtimeHash=digest(await fs.readFile(join(sourceRoot,runtimeSource)))
 if(!artifact.source.files.some(f=>f.path===runtimeSource&&f.sha256===runtimeHash))refuse('release must contain the reviewed local socket runtime configuration')
 if(config.oidcEgressProxy)for(const path of ['server/internal/starter/oidchttp/client.go','server/internal/starter/oidchttp/proxy.go','server/internal/starter/egressproxy/endpoint.go']){
  const expected=digest(await fs.readFile(join(sourceRoot,path)))
  if(!artifact.source.files.some(f=>f.path===path&&f.sha256===expected))refuse('release must contain the reviewed explicit OIDC proxy transport')
 }
 if(config.gatewayAdmissionMilliseconds!==undefined)for(const path of ['server/config/starter_tunnel.go','server/internal/starter/runtime/runtime.go','server/internal/starter/tunnel/module.go','contracts/advanced/tunnel.json']){
  const expected=digest(await fs.readFile(join(sourceRoot,path)))
  if(!artifact.source.files.some(f=>f.path===path&&f.sha256===expected))refuse('release must contain the reviewed bounded gateway admission configuration')
 }
 if(config.agentTunnelProxy)for(const path of ['server/internal/starter/tunnel/edge/agent.go','server/internal/starter/tunnel/edge/proxy.go','server/internal/starter/tunnel/edge/metadata.go','server/internal/starter/egressproxy/endpoint.go']){
  const expected=digest(await fs.readFile(join(sourceRoot,path)))
  if(!artifact.source.files.some(f=>f.path===path&&f.sha256===expected))refuse('release must contain the reviewed explicit Agent tunnel proxy')
 }
 for(const f of ['ca-certificates.crt','starterd','starterctl','starteredge','runtime-grants.sql','starteredge-artifact.json'])if(!artifact.manifest.files[f])refuse('complete verified ordinary release required')
 if(await fs.realpath(dirname(output))!==dirname(output))refuse('deployment parent must be canonical')
 const stagedRelease=join(output,'release')
 const plan=compileDemo(input,{releaseDirectory:stagedRelease,artifact,output,uid:process.getuid(),gid:process.getgid()})
 plan.owner.sourceReleaseDirectory=artifact.releaseDirectory
 plan.files['owner.json']=json({...plan.owner,files:JSON.parse(plan.files['owner.json']).files})
 await fs.mkdir(output,{mode:0o700})
 await fs.mkdir(stagedRelease,{mode:0o700})
 // The demo owns a verified release copy; a manager's unreferenced artifact GC
 // must not remove the executables/CA bundle needed for a later demo restart.
 for(const [name,expected]of Object.entries(artifact.manifest.files)){
  const raw=await fs.readFile(join(artifact.releaseDirectory,name))
  if(digest(raw)!==expected)refuse('release changed during deployment copy')
  const mode=artifact.manifest.modes?.[name]??(await fs.stat(join(artifact.releaseDirectory,name))).mode&0o777
  const target=join(stagedRelease,name)
  const file=await fs.open(target,'wx',mode)
  try{await file.writeFile(raw);await file.chmod(mode)}finally{await file.close()}
  // Private umask must protect secrets, but must not silently change the
  // verified public release's executable/data modes.
 }
 const manifestRaw=await fs.readFile(artifactFile)
 if(JSON.stringify(JSON.parse(manifestRaw))!==JSON.stringify(artifact.manifest))refuse('release manifest changed during deployment copy')
 const manifest=await fs.open(join(stagedRelease,'manifest.json'),'wx',0o644)
 try{await manifest.writeFile(manifestRaw);await manifest.chmod(0o644)}finally{await manifest.close()}
 await loadArtifact(join(stagedRelease,'manifest.json'))
 for(const path of plan.directories)await fs.mkdir(join(output,path),{mode:0o700})
 for(const [path,raw]of Object.entries(plan.files))await fs.writeFile(join(output,path),raw,{mode:0o600,flag:'wx'})
 return {format:'starter-http-demo-prepared/v1',status:'prepared-not-started',project:config.project,sourceCommit:artifact.source.commit,buildId:artifact.buildId,privateDirectory:output,publicCutover:false}
}
