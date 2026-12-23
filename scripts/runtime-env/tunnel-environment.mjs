import {initializeTunnelLifecycle,retainedTunnel,sealTunnelStop,recoverTunnel,probeTunnelStatic,probeExecutionSources} from './tunnel-lifecycle.mjs'
import {tunnelProfile,tunnelFixtureProfile,isTunnelSuite} from './tunnel-profile.mjs'
import {fixtureOwner,fixtureContainerUser} from './tunnel-identity.mjs'
import {verifyTunnelSource} from './tunnel-source.mjs'
import {readTunnelPublicOrigins,mergeTunnelPublicOrigins} from './tunnel-origins.mjs'
// Finite009 adapter: no host network mode or host business bypass. The manager
// reads fixed owned backend metadata over its existing Docker bridge; canonical
// TLS/browser identity and static probes remain separate requirements.
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {randomBytes} from 'node:crypto'
import {createServer} from 'node:net'
import {run,write,json,uuid,hash,fail} from './core.mjs'
import {build as buildArtifact} from './build.mjs'
import {releasePath,loadArtifact} from './artifact.mjs'
import {verifyTunnelImage} from './tunnel-images.mjs'
import {TunnelResources} from './tunnel-resources.mjs'
import {TunnelMaterials,assertTunnelCertificateValidityHours} from './tunnel-materials.mjs'
import {checkedBrowserAPT} from './browser-apt.mjs'
import {operatorIdPRequest} from './tunnel-idp-operator.mjs'
import {verifyMountNegatives} from './tunnel-mount-negatives.mjs'

function verifyRegisteredClient({status,body},client){
 const callback=client.origin+'/api/starter/auth/oidc/'+client.providerId+'/callback'
 const mapper=body?.protocolMappers?.find(m=>m.name==='starter-audience')
 if(status!==200||body.id!==client.id||body.clientId!==client.clientId||!body.enabled||
    body.protocol!=='openid-connect'||body.publicClient!==false||!body.standardFlowEnabled||
    body.directAccessGrantsEnabled||body.implicitFlowEnabled||body.serviceAccountsEnabled||
    body.attributes?.['pkce.code.challenge.method']!=='S256'||
    body.attributes?.['post.logout.redirect.uris']!==client.origin+'/api/starter/auth/logout/callback'||
    JSON.stringify(body.redirectUris)!==JSON.stringify([callback])||
    JSON.stringify(body.webOrigins)!==JSON.stringify([client.origin])||
    mapper?.protocolMapper!=='oidc-audience-mapper'||mapper.config['included.client.audience']!==client.clientId||
    mapper.config['access.token.claim']!=='true'||mapper.config['introspection.token.claim']!=='true'){
  fail('final Keycloak client registration mismatch')
 }
}

const random=()=>randomBytes(32).toString('hex')
const allOrigins=Object.freeze({onboarding:'https://onboarding.tunnel.test:8443',control:'https://control.tunnel.test:8443',a:'https://edge-a.tunnel.test:8443',b:'https://edge-b.tunnel.test:8443',streamA:'https://stream-a.tunnel.test:8443',streamB:'https://stream-b.tunnel.test:8443',idp:'https://idp.tunnel.test:8443'})
const owner=fixtureOwner()
const common=key=>['--user',fixtureContainerUser(key,owner),'--cap-drop=ALL','--security-opt=no-new-privileges','--pids-limit=128','--cpus=1','--tmpfs',`/tmp:rw,size=64m,uid=${owner.uid},gid=${owner.gid},mode=0700`]
const noAnonymousPGVolume=['--tmpfs',`/var/lib/postgresql/data:rw,size=1m,uid=${owner.uid},gid=${owner.gid},mode=0700`]
const wait=ms=>new Promise(resolve=>setTimeout(resolve,ms))
async function portFree(port){await new Promise((yes,no)=>{const server=createServer();server.once('error',()=>no(new Error('tunnel publication port occupied; never reuse listener')));server.listen(port,'127.0.0.1',()=>server.close(yes))})}
function dsn(user,password,host){const u=new URL('postgres://'+host+'/business');u.username=user;u.password=password;u.searchParams.set('sslmode','verify-full');return u.href}
// Starter accepts no certificate-file DSN options: libpq/pgx clients trust the task PostgreSQL CA through PGSSLROOTCERT.
const pgTrust={PGSSLROOTCERT:'/fixture/tls/ca.crt'}
async function readiness(resources,ref,check,attempts=120){
 for(let i=0;i<attempts;i++){const c=await resources.inspectContainer(ref);if(!c.State.Running)fail('owned tunnel component exited: '+ref.key);try{if(await check())return}catch{};await wait(500)}
 fail('owned tunnel component readiness timeout: '+ref.key)
}
export async function tunnelPrivate(d){return json(join(d.root,'private/tunnel/config.json'))}
export const tunnelIdPRequest=operatorIdPRequest

async function seedDatabase(resources,ref,key,ownerDSN,credentials){
 const result=JSON.parse(await resources.exec(ref,['/release/tunnel-fixture','-identity-stdin'],{environment:{STARTER_DATABASE_DSN:ownerDSN,FIXTURE_TEMPORARY_PASSWORD:credentials.temporary,FIXTURE_OPERATOR_PASSWORD:credentials.password},input:JSON.stringify({mode:'identity',identity:{action:'bootstrap',component:key}})}))
 if(!/^gva:[a-f0-9-]{36}$/.test(result.subject))fail('canonical fixture bootstrap missing')
 return result.subject
}
export async function startTunnel(manager,d,request){
 if(d.tunnel||!['preview','test'].includes(d.mode)||!isTunnelSuite(request.suite)||request.fixture!==tunnelProfile(request.suite).fixture)fail('fresh finite tunnel allocation required')
 const requestedCertificateValidityHours=assertTunnelCertificateValidityHours(request.certificateValidityHours)
 const profile=tunnelProfile(request.suite),oidc=profile.authentication==='oidc'
 const baseOrigins=oidc?allOrigins:Object.fromEntries(Object.entries(allOrigins).filter(([key])=>key!=='idp'))
 const originOverride=request.originsFile?await readTunnelPublicOrigins(request.originsFile,{authentication:profile.authentication}):null
 const origins=originOverride?mergeTunnelPublicOrigins(baseOrigins,originOverride.origins):{...baseOrigins}
 const originsSource=originOverride?{format:originOverride.format,sha256:originOverride.sha256,keys:originOverride.keys}:null
 // One spare website for local human previews only. Derive the certificate,
 // network aliases, front and control allowlists from the same finite set.
 if(!oidc&&d.mode==='preview')origins.demo='https://demo.tunnel.test:8443'
 if(profile.shared)origins.shared='https://issues.tunnel.test:8443'
 const hosts=Object.values(origins).filter(value=>value!==origins.idp).map(value=>new URL(value).host)
 const hostNames=hosts.map(value=>value.split(':')[0])
 const idpHost=oidc?new URL(origins.idp).hostname:null
 d.targetKind='tunnel-topology';d.tunnel={format:'starter-tunnel-topology/v1',runtimeOwner:owner,authentication:profile.authentication,phase:'source',networks:[],containers:[],origins,originsSource,cleanup:[]};await manager.save(d)
 const resources=new TunnelResources(manager,d),privateRoot=join(d.root,'private/tunnel')
 await fs.mkdir(privateRoot,{recursive:true,mode:0o700})
 if(!d.build){await fs.mkdir(join(d.root,'builds'),{mode:0o700});d.build=await buildArtifact(manager.root,d.worktree,join(d.root,'builds'),{clean:true})}
 const b=await loadArtifact(releasePath(d.build,'manifest.json'))
 d.tunnel.fixtureSource=await verifyTunnelSource(d.worktree,b.source)
 if(!b.manifest.files['tunnel-fixture']||!b.source.files.some(file=>file.path==='server/internal/starter/e2e/tunnel/main.go'))fail('pinned release needs source-built tunnel acceptance fixture')
 d.build={...d.build,...b};d.source={commit:b.source.commit,sourceHash:b.source.sourceHash,dirty:false};d.dataset={datasetId:uuid(),fixtureVersion:profile.fixture,path:join(d.root,'datasets')};await manager.save(d)
 const images={};for(const name of profile.images)images[name]=await verifyTunnelImage(d.worktree,name)
 d.tunnel.publicAPT=await checkedBrowserAPT(manager.root);d.tunnel.images=images;d.tunnel.phase='networks';await manager.save(d)
 const networks={};for(const key of ['public','control','edge-a','edge-b','egress-a','egress-b','browser-setup'])networks[key]=await resources.network(key,{internal:key!=='public'})
 const materials=new TunnelMaterials(d);resources.materials=materials
 const materialNames={front:hostNames,...(oidc?{idp:[idpHost]}:{}),'edge-a':['app-a.internal'],'edge-b':['app-b.internal'],'pg-control':['pg-control','localhost','127.0.0.1'],'pg-a':['pg-a','localhost','127.0.0.1'],'pg-b':['pg-b','localhost','127.0.0.1']}
 const certificateValidity=await materials.initialize(materialNames,{certificateValidityHours:requestedCertificateValidityHours})
 d.tunnel.certificateValidityHours=certificateValidity.certificateValidityHours
 d.tunnel.certificateNotAfter=certificateValidity.certificateNotAfter
 const people={};for(const name of ['alice','reader','manager','connector','foreignowner','operator','nomember','unbound','governor',...(!oidc?['preparer','registrar']:[])])people[name]={sub:uuid(),username:'tunnel-'+name,password:random()}
 const config={runtimeEnvironments:{},format:'starter-tunnel-private/v1',authentication:profile.authentication,instanceId:d.instanceId,allocationId:d.allocationId,source:d.source,buildId:b.buildId,origins,...(originsSource?{originsSource}:{}),certificateValidityHours:certificateValidity.certificateValidityHours,certificateNotAfter:certificateValidity.certificateNotAfter,people,clients:{},databases:{},subjects:{control:{},a:{},b:{}},fixtureOperators:{}}
 if(profile.nativeOIDC){
  const sites={alpha:uuid(),beta:uuid()}
  config.sharedOIDC={sites,clients:Object.fromEntries(['a','b'].map(key=>[key,{id:uuid(),clientId:'starter-issues-'+key,secret:random(),origin:origins.shared,callback:origins.shared+'/_starter/oidc/callback/'+sites[key==='a'?'alpha':'beta']}]))}
 }
 if(oidc){
 Object.assign(config,{realm:'tunnel-'+d.dataset.datasetId,realmId:uuid(),idpAdmin:{username:'task-admin',password:random()}})
 const {realm,realmId}=config,issuer=origins.idp+'/realms/'+realm;config.issuer=issuer
 const clients=config.clients;for(const key of ['control','a','b'])clients[key]={id:uuid(),clientId:'starter-tunnel-'+key,secret:random(),origin:origins[key],providerId:uuid()}
 if(profile.nativeOIDC)for(const [key,client]of Object.entries(config.sharedOIDC.clients))materials.secret('oidc-client:issues-'+key,'issues-'+key,client.secret)
 for(const [key,client]of Object.entries(clients))materials.secret('oidc-client:'+key,'starter-'+key,client.secret)
 const templates=join(d.worktree,'server/internal/starter/e2e/keycloak'),realmConfig=await json(join(templates,'realm.json')),clientTemplate=(await json(join(templates,'clients.json')))[0]
 Object.assign(realmConfig,{
  realm,id:realmId,sslRequired:'all',loginTheme:'keycloak.v2',
  bruteForceProtected:true,failureFactor:2,waitIncrementSeconds:60,quickLoginCheckMilliSeconds:0,
  otpPolicyType:'totp',otpPolicyAlgorithm:'HmacSHA1',otpPolicyDigits:6,otpPolicyPeriod:30,
  clients:[...Object.values(clients),...Object.values(config.sharedOIDC?.clients||{})].map(client=>({
   ...clientTemplate,id:client.id,clientId:client.clientId,secret:client.secret,
   redirectUris:[client.callback||client.origin+'/api/starter/auth/oidc/'+client.providerId+'/callback'],webOrigins:[client.origin],
   attributes:{...(clientTemplate.attributes||{}),'post.logout.redirect.uris':client.origin+'/api/starter/auth/logout/callback'},
   protocolMappers:clientTemplate.protocolMappers.map(mapper=>({...mapper,config:{...mapper.config,'included.client.audience':client.clientId}}))
  })),
  users:Object.entries(people).map(([name,p])=>({
   id:p.sub,username:p.username,firstName:'Tunnel',lastName:name,email:name+'@tunnel.invalid',emailVerified:true,enabled:true,
   realmRoles:name==='unbound'?['starter-admin']:[],requiredActions:name==='unbound'?['UPDATE_PASSWORD','CONFIGURE_TOTP']:[],
   credentials:[{type:'password',value:p.password,temporary:name==='unbound'}]
  }))
 })
 await materials.config('idp','realm.json','realm:idp',realmConfig,'realm')

 materials.secret('idp-admin-password','idp',config.idpAdmin.password)
 for(const [name,person]of Object.entries(people))materials.secret('idp-user:'+name,'idp',person.password)
 }
 if(!oidc)for(const [name,person]of Object.entries(people))materials.secret('local-persona:'+name,'operator',person.password)
 config.onboardingEntry={id:uuid(),publicHost:new URL(origins.onboarding).host}
 const entries=[config.onboardingEntry]
 if(origins.demo)entries.push({id:uuid(),publicHost:new URL(origins.demo).host})
 await materials.seed('pg-control','entry-catalog.json',{consoleURL:origins.control,entries,mappings:[]})
 const databaseInputs={},postgresEnvironments={}
 for(const key of ['control','a','b']){
  const passwords={operator:random(),owner:random(),app:random()},ownerDSN=dsn('owner',passwords.owner,'127.0.0.1'),appDSN=dsn('app',passwords.app,'pg-'+key)
  databaseInputs[key]={passwords,ownerDSN,appDSN}
  materials.secret('pg-password:'+key,'pg-'+key,passwords.operator);materials.secret('db-owner:'+key,'operator',ownerDSN);materials.secret('db-app:'+key,'starter-'+key,appDSN)
  materials.secret('db-owner-password:'+key,'operator',passwords.owner);materials.secret('db-app-password:'+key,'starter-'+key,passwords.app)
  postgresEnvironments[key]={values:{POSTGRES_USER:'operator',POSTGRES_PASSWORD:passwords.operator,PGDATA:'/var/lib/postgresql/data',POSTGRES_INITDB_ARGS:'--auth-host=scram-sha-256',...pgTrust},ids:{POSTGRES_PASSWORD:'pg-password:'+key}}
 }
 const cdp=d.slot+200
 await materials.config('browser','cdp.json','config:browser-cdp',{mode:'cdp',listen:'0.0.0.0:9223',hosts:['127.0.0.1:'+cdp]})
 await write(join(privateRoot,'config.json'),config)
 d.tunnel.phase='mount-preflight-negatives';await manager.save(d)
 await verifyMountNegatives(resources,materials,networks.public,postgresEnvironments)
 d.tunnel.phase='databases';await manager.save(d)
 for(const key of ['control','a','b']){
  const network=networks[key==='control'?'control':'edge-'+key],{passwords,ownerDSN,appDSN}=databaseInputs[key]
  const dataDirectory=join(d.root,'private/tunnel-data','pg-'+key)
  const ref=await resources.container('pg-'+key,{image:images.postgres.reference,network,offset:4,aliases:['pg-'+key],environmentResources:{POSTGRES_PASSWORD:'pg-password:'+key},environment:{POSTGRES_USER:'operator',POSTGRES_PASSWORD:passwords.operator,PGDATA:'/var/lib/postgresql/data',POSTGRES_INITDB_ARGS:'--auth-host=scram-sha-256',...pgTrust},args:[...common('pg-'+key),'--memory=256m'],command:['postgres','-c','ssl=on','-c','ssl_cert_file=/fixture/tls/server.crt','-c','ssl_key_file=/fixture/tls/server.key','-c','listen_addresses=0.0.0.0','-c','shared_buffers=16MB','-c','max_wal_size=128MB','-c','min_wal_size=32MB','-c','checkpoint_timeout=30s']})
  await readiness(resources,ref,async()=>{await resources.exec(ref,['pg_isready','-h','127.0.0.1','-U','operator','-d','postgres']);return true})
  const sql=(input)=>resources.exec(ref,['psql','-X','-U','operator','-d','postgres','-At','-v','ON_ERROR_STOP=1'],{input})
  await sql(`CREATE ROLE owner LOGIN PASSWORD '${passwords.owner}';\nCREATE ROLE app LOGIN PASSWORD '${passwords.app}' NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT;\nCREATE DATABASE business OWNER owner;\n`)
  await resources.exec(ref,['/release/starterctl','install'],{environment:{STARTER_DATABASE_DSN:ownerDSN}})
  if(key==='control'){
   const plan=JSON.parse(await resources.exec(ref,['/release/starterctl','tunnel-entry-plan','-plan','/fixture/entry-catalog.json'],{environment:{STARTER_DATABASE_DSN:ownerDSN}}))
   await resources.exec(ref,['/release/starterctl','tunnel-entry-apply','-plan','/fixture/entry-catalog.json','-plan-sha256',plan.sha256,'-ack-stopped'],{environment:{STARTER_DATABASE_DSN:ownerDSN}})
   // A prepared tunnel starts disabled; the fixture operator enables it before start.
   await resources.exec(ref,['/release/starterctl','module-enable','-module','tunnel','-reason','tunnel fixture'],{environment:{STARTER_DATABASE_DSN:ownerDSN}})
  }

  for(const name of ['runtime-grants.sql',...(key==='control'?['tunnel-grants.sql']:[])])await resources.exec(ref,['psql','-X','-U','operator','-d','business','-v','ON_ERROR_STOP=1','-v','app_role=app'],{input:await fs.readFile(releasePath(b,name))})
  config.databases[key]={containerId:ref.id,dataDirectory,ownerDSN,appDSN,systemIdentifier:(await sql('SELECT system_identifier FROM pg_control_system();')).toString().trim(),objectIdentity:(await sql("SELECT datname||':'||oid FROM pg_database WHERE datname='business' UNION ALL SELECT rolname||':'||oid FROM pg_roles WHERE rolname IN ('owner','app') ORDER BY 1;")).toString()}
  config.fixtureOperators[key]={temporary:random(),password:random()};config.fixtureOperators[key].subject=await seedDatabase(resources,ref,key,ownerDSN,config.fixtureOperators[key]);delete config.fixtureOperators[key].temporary
  if(!oidc)for(const name of key==='control'?Object.keys(people).filter(name=>!['preparer','registrar'].includes(name)):['alice','connector']){
   const person=people[name],result=JSON.parse(await resources.exec(ref,['/release/tunnel-fixture','-identity-stdin'],{environment:{STARTER_DATABASE_DSN:ownerDSN,FIXTURE_OPERATOR_PASSWORD:config.fixtureOperators[key].password,FIXTURE_PERSONA_PASSWORD:person.password},input:JSON.stringify({mode:'identity',identity:{action:'local-persona',component:key,name}})}))
   if(!/^gva:[a-f0-9-]{36}$/.test(result.subject))fail('local fixture persona identity missing')
   config.subjects[key][name]=result.subject
  }
  if(profile.shared&&key==='control'){
   // Obtain real site IDs and use the existing offline plan/apply boundary
   // before the controller starts. The target credentials never enter PG.
   const sites=profile.nativeOIDC?config.sharedOIDC.sites:JSON.parse(await resources.exec(ref,['/release/tunnel-fixture','-identity-stdin'],{environment:{STARTER_DATABASE_DSN:ownerDSN,FIXTURE_PERSONA_PASSWORD:people.alice.password},input:JSON.stringify({mode:'identity',identity:{component:'control',action:'shared-sites'}})}))
   const routes=['alpha','beta'].map((tenant,i)=>({tenant,siteId:sites[tenant],targetURL:'http://issues-'+(i?'b':'a')+'.internal:8082',...(profile.nativeOIDC?{oidcClientId:config.sharedOIDC.clients[i?'b':'a'].clientId}:{})}))
   const {adapter,sha256,scriptSHA256}=b.manifest.sharedExample
   config.sharedEntry={id:uuid(),publicHost:new URL(origins.shared).host,shared:{adapter,build:sha256,scriptSHA256,routes,...(profile.nativeOIDC?{oidcIssuer:config.issuer}:{})}}
   const path='/tmp/shared-entries.json',environment={STARTER_DATABASE_DSN:ownerDSN}
   await resources.exec(ref,['sh','-ec','umask 077; set -C; cat > /tmp/shared-entries.json'],{input:JSON.stringify({consoleURL:origins.control,entries:[...entries,config.sharedEntry],mappings:[]})})
   const plan=JSON.parse(await resources.exec(ref,['/release/starterctl','tunnel-entry-plan','-plan',path],{environment}))
   await resources.exec(ref,['/release/starterctl','tunnel-entry-apply','-plan',path,'-plan-sha256',plan.sha256,'-ack-stopped'],{environment})
   await resources.exec(ref,['rm',path])
   config.sharedEntryDigests=plan.sharedEntryDigests
   config.issues={}
   for(const name of ['a','b']){
    const target=config.issues[name]={caption:name==='a'?'甲站':'乙站',...(!profile.nativeOIDC?{reader:random(),writer:random()}:{})}
    if(!profile.nativeOIDC)for(const role of ['reader','writer'])materials.secret('issues-'+name+':'+role,'issues-'+name,target[role])
   }
  }
  await write(join(privateRoot,'config.json'),config)
 }
 let idp,authHeaders
 if(oidc){
 d.tunnel.phase='idp';await manager.save(d)
 idp=await resources.container('idp',{image:images.keycloak.reference,network:networks.public,offset:7,aliases:[idpHost],environmentResources:{KC_BOOTSTRAP_ADMIN_PASSWORD:'idp-admin-password'},environment:{KC_BOOTSTRAP_ADMIN_USERNAME:config.idpAdmin.username,KC_BOOTSTRAP_ADMIN_PASSWORD:config.idpAdmin.password},args:[...common('idp'),'--memory=1g','--pids-limit=512'],command:['start','--import-realm','--hostname='+origins.idp,'--http-enabled=false','--http-host=0.0.0.0','--https-port=8443','--https-certificate-file=/fixture/tls/server.crt','--https-certificate-key-file=/fixture/tls/server.key']})
 for(const key of ['a','b'])await resources.connect(idp,networks['egress-'+key],7,[idpHost])
 }
 d.tunnel.phase='browser-setup';await manager.save(d)
 await portFree(cdp)
 const browserArtifacts=join(d.root,'browser-artifacts');d.tunnel.browserArtifacts=browserArtifacts
 const setup=`set -eu
setup_phase() { node -e 'console.log(JSON.stringify({status:"browser_setup",phase:process.argv[1],at:Date.now()}))' "$1"; }
setup_phase public_package_verification
unset HTTP_PROXY HTTPS_PROXY ALL_PROXY http_proxy https_proxy all_proxy
node /fixture/browser-apt-verify.cjs /public-apt --install
setup_phase public_packages_installed
setup_phase private_nss
export HOME=/tmp/tunnel-browser
mkdir -p "$HOME/.pki/nssdb"
certutil -N -d "sql:$HOME/.pki/nssdb" --empty-password
certutil -A -d "sql:$HOME/.pki/nssdb" -n tunnel-front -t 'C,,' -i /fixture/tls/front-ca.crt
${oidc?`certutil -A -d "sql:$HOME/.pki/nssdb" -n tunnel-idp -t 'C,,' -i /fixture/tls/idp-ca.crt`:''}
chown -R ${owner.uid}:${owner.gid} "$HOME"
setup_phase nss_ready
touch /tmp/nss-ready
while [ ! -e /tmp/start-browser ]; do sleep .1; done
setup_phase chrome_start
unset HTTP_PROXY HTTPS_PROXY ALL_PROXY http_proxy https_proxy all_proxy
chrome=$(find /ms-playwright -maxdepth 4 -name chrome -type f -print -quit)
test -n "$chrome"
export TUNNEL_CHROME="$chrome"
exec setpriv --reuid=${owner.uid} --regid=${owner.gid} --clear-groups --bounding-set=-all sh -c '
 /release/tunnel-fixture /fixture/cdp.json &
 relay=$!
 "$TUNNEL_CHROME" --headless --enable-automation --no-sandbox --no-proxy-server --disable-dev-shm-usage --remote-debugging-port=9222 --user-data-dir="$HOME/profile" about:blank &
 chrome_pid=$!
 trap "kill -TERM $chrome_pid $relay 2>/dev/null || true; wait $chrome_pid $relay 2>/dev/null || true; exit 0" TERM INT
 wait "$chrome_pid"; code=$?
 kill -TERM "$relay" 2>/dev/null || true
 wait "$relay" 2>/dev/null || true
 exit "$code"
'`
 const browser=await resources.container('browser',{image:images.browser.reference,network:networks['browser-setup'],offset:8,args:['--user','0:0','--cap-drop=ALL','--cap-add=CHOWN','--cap-add=FOWNER','--cap-add=DAC_OVERRIDE','--cap-add=SETUID','--cap-add=SETGID','--cap-add=SETPCAP','--security-opt=no-new-privileges','--memory=1g','--cpus=1','--pids-limit=512','--shm-size=256m','--tmpfs','/tmp:rw,size=256m,mode=1777','-p',`127.0.0.1:${cdp}:9223`,'--entrypoint','sh'],command:['-c',setup]})
 await readiness(resources,browser,async()=>{await resources.exec(browser,['test','-e','/tmp/nss-ready']);return true},240)
 await resources.disconnect(browser,networks['browser-setup']);await resources.connect(browser,networks.public,8)
 // Validate actual publication after leaving the offline internal network,
 // before opening Chrome or accepting a browser connection.
 await resources.published(browser,'9223/tcp',cdp)
 await resources.exec(browser,['touch','/tmp/start-browser'])
 await readiness(resources,browser,async()=>{const response=await fetch(`http://127.0.0.1:${cdp}/json/version`,{signal:AbortSignal.timeout(1000)});return response.status===200},60)
 await resources.identity(browser,'ready')
 d.tunnel.browserEndpoint=`http://127.0.0.1:${cdp}`
 if(oidc){
 const {issuer,realm,realmId,clients}=config
 await readiness(resources,idp,async()=>{const r=await tunnelIdPRequest(resources,issuer,issuer+'/.well-known/openid-configuration');return r.status===200&&r.body.issuer===issuer},180)
 const auth=await tunnelIdPRequest(resources,issuer,'/realms/master/protocol/openid-connect/token',{method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:new URLSearchParams({grant_type:'password',client_id:'admin-cli',username:config.idpAdmin.username,password:config.idpAdmin.password}).toString()})
 if(auth.status!==200||!auth.body.access_token)fail('owned IdP administrative identity unavailable')
 authHeaders={Authorization:'Bearer '+auth.body.access_token};const actualRealm=await tunnelIdPRequest(resources,issuer,'/admin/realms/'+realm,{headers:authHeaders})
 if(actualRealm.status!==200||actualRealm.body.id!==realmId||actualRealm.body.loginTheme!=='keycloak.v2')fail('fresh owned realm identity mismatch')
 for(const client of Object.values(clients)){
  const r=await tunnelIdPRequest(resources,issuer,'/admin/realms/'+realm+'/clients?clientId='+encodeURIComponent(client.clientId),{headers:authHeaders}),actual=r.body?.[0]
  if(r.status!==200||r.body.length!==1||actual.id!==client.id||actual.publicClient||actual.directAccessGrantsEnabled||actual.attributes?.['pkce.code.challenge.method']!=='S256'||actual.attributes?.['post.logout.redirect.uris']!==client.origin+'/api/starter/auth/logout/callback'||JSON.stringify(actual.redirectUris)!==JSON.stringify([client.origin+'/api/starter/auth/oidc/'+client.providerId+'/callback'])||JSON.stringify(actual.webOrigins)!==JSON.stringify([client.origin]))fail('independent client identity/callback/Origin mismatch')
 }
 d.tunnel.identityProof={realmId,clients:Object.fromEntries(Object.entries(clients).map(([k,v])=>[k,{id:v.id,clientId:v.clientId,origin:v.origin}])),issuer}
 }else{
  const subjects=Object.values(config.subjects).flatMap(group=>Object.values(group))
  if(new Set(subjects).size!==subjects.length)fail('core accounts must be independently created per database')
  const providerCounts={}
  for(const key of ['control','a','b']){
   const ref=d.tunnel.containers.find(ref=>ref.key==='pg-'+key)
   providerCounts[key]=Number((await resources.exec(ref,['psql','-X','-U','operator','-d','business','-At','-v','ON_ERROR_STOP=1'],{input:'SELECT count(*) FROM starter_oidc_providers;'})).toString().trim())
   if(providerCounts[key]!==0)fail('core fixture must have no external providers')
  }
  d.tunnel.identityProof={authentication:'local',subjectsIndependent:true,providerCounts,accountCount:subjects.length}
 }
 d.tunnel.phase='production-processes';await manager.save(d)
 for(const key of ['control','a','b']){
  const network=networks[key==='control'?'control':'edge-'+key],env={STARTER_LISTEN:resources.ip(network,3)+':8080',STARTER_PUBLIC_URL:origins[key],STARTER_DATABASE_DSN:config.databases[key].appDSN,STARTER_OBSERVE_TOKEN:random(),STARTER_AUTH_MODE:oidc?'mixed':'local',...(oidc?{STARTER_OIDC_CONFIG:'/fixture/oidc.json',STARTER_PROVIDER_SECRET_KEY:randomBytes(32).toString('base64'),STARTER_SESSION_KEY:randomBytes(32).toString('base64')}:{}),STARTER_PREVIEW_INSTANCE:d.instanceId,...pgTrust,...(key==='control'?{SSL_CERT_FILE:'/fixture/trust.crt'}:oidc?{SSL_CERT_FILE:'/fixture/idp-ca.crt'}:{})}
  const policy=oidc?{allowedHttpsPorts:[8443],allowedPrivateTargets:[{host:idpHost,port:8443,cidrs:[networks.public.subnet,...(key==='control'?[]:[networks['egress-'+key].subnet])]}]}:null
  if(oidc)await materials.config('starter-'+key,'oidc.json','config:oidc-'+key,{'provider-secret-key-env':'STARTER_PROVIDER_SECRET_KEY','session-key-env':'STARTER_SESSION_KEY',ssrf:policy})
  if(key==='control'){
   Object.assign(env,{STARTER_TUNNEL_CONFIG:'/fixture/tunnel.json'})
   await materials.config('starter-control','tunnel.json','config:control',{...(profile.shared?{sharedEntryDigests:config.sharedEntryDigests}:{}),applicationHosts:hosts.filter(host=>host!==new URL(origins.control).host),agentBundleDirectory:'/release'})
  }
  const environmentResources={STARTER_DATABASE_DSN:'db-app:'+key}
  for(const name of ['STARTER_OBSERVE_TOKEN',...(oidc?['STARTER_PROVIDER_SECRET_KEY','STARTER_SESSION_KEY']:[])]){const id='runtime:'+key+':'+name;materials.secret(id,'starter-'+key,env[name]);environmentResources[name]=id}
  config.runtimeEnvironments[key]=env;await write(join(privateRoot,'config.json'),config)
  const ref=await resources.container('starter-'+key,{image:images.postgres.reference,network,offset:3,aliases:['starter-'+key],environment:env,environmentResources,args:[...common('starter-'+key),...noAnonymousPGVolume,'--memory=256m','--entrypoint','sh'],command:['-c','trap "exit 0" TERM INT; while [ ! -e /tmp/start-app ]; do sleep .1; done; exec /release/starterd']})
  await resources.connect(ref,networks[key==='control'?'public':'egress-'+key],3)
  await resources.exec(ref,['touch','/tmp/start-app'])
  await readiness(resources,ref,async()=>{const r=JSON.parse(await resources.exec(ref,['/release/tunnel-fixture','-probe-stdin'],{input:JSON.stringify({mode:'probe',targets:[env.STARTER_LISTEN]})}));return r.probes[0].connected})
  if(oidc){
  const {issuer,realm,clients}=config
  const provider=JSON.parse(await resources.exec(ref,['/release/tunnel-fixture','-identity-stdin'],{environment:{FIXTURE_OPERATOR_PASSWORD:config.fixtureOperators[key].password,FIXTURE_CLIENT_SECRET:clients[key].secret},input:JSON.stringify({mode:'identity',identity:{action:'provider',component:key,issuer,clientId:clients[key].clientId,policy}})}))
  if(!/^[a-f0-9-]{36}$/.test(provider.providerId)||provider.checkMode!=='introspection')fail('real Keycloak online provider configuration incomplete')
  clients[key].providerId=provider.providerId;clients[key].checkMode=provider.checkMode
  const clientPath='/admin/realms/'+realm+'/clients/'+clients[key].id,current=await tunnelIdPRequest(resources,issuer,clientPath,{headers:authHeaders})
  if(current.status!==200||current.body.id!==clients[key].id)fail('owned client identity changed before callback update')
  const changed=await tunnelIdPRequest(resources,issuer,clientPath,{method:'PUT',headers:{...authHeaders,'Content-Type':'application/json'},body:JSON.stringify({...current.body,redirectUris:[origins[key]+'/api/starter/auth/oidc/'+provider.providerId+'/callback'],webOrigins:[origins[key]]})})
  if(changed.status!==204)fail('owned exact provider callback registration failed')
  const registered=await tunnelIdPRequest(resources,issuer,clientPath,{headers:authHeaders})
  verifyRegisteredClient(registered,clients[key])
  await write(join(privateRoot,'config.json'),config)
  }
 }
 await materials.config('front','front.json','config:front',{mode:'frontend',listen:'0.0.0.0:8443',directory:'/fixture/tls',hosts,backend:'http://'+resources.ip(networks.control,3)+':8080'})
 await portFree(d.slot)
 const front=await resources.container('front',{image:images.postgres.reference,network:networks.public,offset:2,aliases:hostNames,args:[...common('front'),...noAnonymousPGVolume,'--memory=64m','-p',`127.0.0.1:${d.slot}:8443`,'--entrypoint','/release/tunnel-fixture'],command:['/fixture/front.json']})
 await resources.published(front,'8443/tcp',d.slot);await resources.connect(front,networks.control,2)
 for(const key of ['a','b']){
  await resources.connect(front,networks['egress-'+key],2,hostNames)
  await materials.config('edge-tls-'+key,'front.json','config:edge-tls-'+key,{mode:'frontend',listen:resources.ip(networks['edge-'+key],9)+':8444',directory:'/fixture/tls',hosts:[new URL(origins[key]).host],backend:'http://'+resources.ip(networks['edge-'+key],3)+':8080'})
  await resources.container('edge-tls-'+key,{image:images.postgres.reference,network:networks['edge-'+key],offset:9,aliases:['app-'+key+'.internal'],args:[...common('edge-tls-'+key),...noAnonymousPGVolume,'--memory=64m','--entrypoint','/release/tunnel-fixture'],command:['/fixture/front.json']})
  await materials.config('echo-'+key,'echo.json','config:echo-'+key,{mode:'echo',listen:resources.ip(networks['edge-'+key],6)+':8081',names:[key]})
  await resources.container('echo-'+key,{image:images.postgres.reference,network:networks['edge-'+key],offset:6,aliases:['echo-'+key+'.internal'],args:[...common('echo-'+key),...noAnonymousPGVolume,'--memory=64m','--entrypoint','/release/tunnel-fixture'],command:['/fixture/echo.json']})
  const rules=[{cidr:networks['edge-'+key].subnet,host:'app-'+key+'.internal',ports:[8444]},{cidr:networks['edge-'+key].subnet,host:'echo-'+key+'.internal',ports:[8081]}]
  if(profile.shared){
   const component='issues-'+key,network=networks['edge-'+key],target=config.issues[key]
   const environment={ISSUES_PRIVATE_IP:resources.ip(network,8),ISSUES_TENANT:key==='a'?'alpha':'beta',ISSUES_CAPTION:target.caption,ISSUES_ORIGIN:origins.shared,...(profile.nativeOIDC?{ISSUES_OIDC_CONFIG:'/fixture/native-oidc.json',SSL_CERT_FILE:'/fixture/idp-ca.crt'}:{ISSUES_WRITER:target.writer,ISSUES_READER:target.reader})}
   const environmentResources=profile.nativeOIDC?{}:{ISSUES_WRITER:component+':writer',ISSUES_READER:component+':reader'}
   if(profile.nativeOIDC){
    const client=config.sharedOIDC.clients[key]
    await materials.stage(component,'idp-ca.crt','ca:idp')
    await materials.config(component,'native-oidc.json','secret:issues-native-'+key,{issuer:config.issuer,clientId:client.clientId,clientSecret:client.secret,callbackURL:client.callback,allowedIPs:[resources.ip(networks['egress-'+key],7)],subjects:{[people.alice.sub]:key==='a',[people.unbound.sub]:key==='a'}},'secret')
   }
   const issues=await resources.container(component,{image:images.postgres.reference,network,offset:8,aliases:[component+'.internal'],environment,environmentResources,args:[...common(component),...noAnonymousPGVolume,'--memory=128m','--entrypoint',profile.nativeOIDC?'sh':'/release/tunnel-issues'],command:profile.nativeOIDC?['-c','trap "exit 0" TERM INT; while [ ! -e /tmp/start-issues ]; do sleep .1; done; exec /release/tunnel-issues serve']:['serve']})
   if(profile.nativeOIDC){await resources.connect(issues,networks['egress-'+key],8);await resources.exec(issues,['touch','/tmp/start-issues'])}
   rules.push({cidr:network.subnet,host:component+'.internal',ports:[8082]})
  }
  await materials.config('agent-'+key,'edge.json','config:agent-'+key,{controlURL:origins.control,credentialFile:'/agent-state/credential.json',rules})
  const agent=await resources.container('agent-'+key,{image:images.postgres.reference,network:networks['edge-'+key],offset:5,environment:{SSL_CERT_FILE:'/fixture/tls/ca.crt'},args:[...common('agent-'+key),...noAnonymousPGVolume,'--memory=128m','--entrypoint','sh'],command:['-c','trap "exit 0" TERM INT; while [ ! -e /tmp/start-agent ]; do sleep .1; done; exec /release/starteredge run -config /fixture/edge.json']})
  await resources.connect(agent,networks['egress-'+key],5)
 }
 await readiness(resources,front,async()=>{const r=JSON.parse(await resources.exec(browser,['node','/fixture/fetch-trusted.mjs'],{environment:{NODE_EXTRA_CA_CERTS:'/fixture/tls/ca.crt'},input:JSON.stringify({url:origins.control+'/api/starter/auth/providers',options:{}})}));return r.status===200&&r.body.code===0})
 await materials.recheckBeforeLogin(resources)
 d.tunnel.phase='processes-ready';d.tunnel.interfaces=[]
 for(const ref of d.tunnel.containers)d.tunnel.interfaces.push({key:ref.key,containerId:ref.id,endpoints:await resources.endpoints(ref)})
 d.tunnel.preview={origin:origins.control,frontLoopbackPort:d.slot,browserEndpoint:d.tunnel.browserEndpoint,credentialsFile:join(privateRoot,'config.json')}
 d.origins={local:origins.control,public:originsSource?origins.control:null};await initializeTunnelLifecycle(manager,d,materials);await probeTunnel(manager,d);d.state='ready';d.activeBuildId=b.buildId;d.readiness.local='ready';await manager.save(d)
 return d
}

export async function probeTunnel(manager,d){
 if(d.targetKind!=='tunnel-topology'||!d.build||!d.tunnel?.identityProof)fail('incomplete finite tunnel allocation')
 const {resources}=await retainedTunnel(manager,d),browser=d.tunnel.containers.find(item=>item.key==='browser')
 for(const ref of d.tunnel.containers){const c=await resources.inspectContainer(ref);if(!c.State.Running)fail('owned tunnel component is stopped');await resources.endpoints(ref)}
 await resources.published(browser,'9223/tcp',d.slot+200)
 await resources.published(d.tunnel.containers.find(item=>item.key==='front'),'8443/tcp',d.slot)
 const r=JSON.parse(await resources.exec(browser,['node','/fixture/fetch-trusted.mjs'],{environment:{NODE_EXTRA_CA_CERTS:'/fixture/tls/ca.crt'},input:JSON.stringify({url:d.tunnel.origins.control+'/__starter/preview',options:{}})})),m=r.body
 if(r.status!==200||m.instanceId!==d.instanceId||m.buildId!==d.build.buildId||m.sourceHash!==d.build.source.sourceHash||m.revision!==d.build.source.commit||m.assetManifestHash!==d.build.manifest.files['assets.json'])fail('actual control process Build/Source identity mismatch')
 d.tunnel.controlBuildProof=m;d.tunnel.executionBuildProofs=await probeExecutionSources(resources,d);await probeTunnelStatic(resources,d)
 return 'processes-ready; agents require explicit approved registration'
}

export async function proveRealmBeforeRetirement(manager,d,config){
 if(tunnelFixtureProfile(d.fixture).authentication==='local')return
 if(!d.tunnel.identityProof)return // Before successful discovery: fresh exclusive intent only.
 const resources=new TunnelResources(manager,d),idp=d.tunnel.containers.find(item=>item.key==='idp'),actual=await resources.inspectContainer(idp,{allowAbsent:true})
 const proof=d.tunnel.realmRetirementProof
 if(!actual){if(proof?.containerId===idp.id&&proof.realmId===config.realmId)return;fail('absent IdP lacks exact realm retirement proof')}
 if(!actual.State.Running){
  if(proof?.containerId===idp.id&&proof.realmId===config.realmId&&proof.startedAt===actual.State.StartedAt&&proof.finishedAt===actual.State.FinishedAt)return
  fail('stopped IdP requires exact live realm verification before retirement')
 }

 {
  const auth=await tunnelIdPRequest(resources,config.issuer,'/realms/master/protocol/openid-connect/token',{method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:new URLSearchParams({grant_type:'password',client_id:'admin-cli',username:config.idpAdmin.username,password:config.idpAdmin.password}).toString()})
  if(auth.status!==200||!auth.body.access_token)fail('realm retirement authentication unavailable')
  const headers={Authorization:'Bearer '+auth.body.access_token},r=await tunnelIdPRequest(resources,config.issuer,'/admin/realms/'+config.realm,{headers})
  if(r.status!==200||r.body.id!==config.realmId)fail('realm changed; cleanup refused')
  for(const client of Object.values(config.clients)){const c=await tunnelIdPRequest(resources,config.issuer,'/admin/realms/'+config.realm+'/clients?clientId='+encodeURIComponent(client.clientId),{headers});if(c.status!==200||c.body.length!==1||c.body[0].id!==client.id)fail('client changed; cleanup refused')}
  d.tunnel.realmRetirementProof={containerId:idp.id,realmId:config.realmId,clientIds:Object.values(config.clients).map(c=>c.id),startedAt:actual.State.StartedAt,verifiedAt:new Date().toISOString()};await manager.save(d)
 }
}

export async function stopTunnel(manager,d){
 if(d.targetKind!=='tunnel-topology')fail('wrong topology stop kind')
 if(d.state==='stopped'){const {actuals}=await retainedTunnel(manager,d,{allowStopped:true});if(Object.values(actuals).some(a=>a.State.Running))fail('stopped allocation contains running components');return d}
 if(d.state!=='ready')fail('known ready topology required; recover pending operations explicitly')
 const {resources}=await sealTunnelStop(manager,d)
 await proveRealmBeforeRetirement(manager,d,await tunnelPrivate(d))
 d.state='stopping';d.readiness.local='not-ready';d.tunnel.readiness={url:'configured',processes:'stopping',static:'not-checked',smoke:'not-run'};await manager.save(d)
 for(const ref of d.tunnel.containers.toReversed()){const actual=await resources.inspectContainer(ref,{allowAbsent:true});if(actual?.State.Running)await resources.stop(ref);if(ref.key==='idp'&&actual){const after=await resources.inspectContainer(ref);d.tunnel.realmRetirementProof.finishedAt=after.State.FinishedAt;await manager.save(d)}}
 d.state='stopped';d.readiness.local='not-ready';d.tunnel.readiness={url:'configured',processes:'stopped',static:'not-checked',smoke:'not-run'};await manager.save(d)
}
export async function destroyTunnel(manager,d){
 const resources=new TunnelResources(manager,d)
 // Cluster/OID checks precede graceful stopping/removal; stopped datasets are
 // retained for explicit diagnosis rather than silently initializing anything.
 const configPath=join(d.root,'private/tunnel/config.json')
 if(await fs.stat(configPath).then(()=>true,()=>false)){
  const config=await json(configPath)
  if(config.instanceId!==d.instanceId||config.allocationId!==d.allocationId)fail('private topology allocation mismatch')
  await proveRealmBeforeRetirement(manager,d,config)
  // Raw credentials/realm definitions stay private with original failure evidence;
  // the normal public retirement path may then remove runtime credential files.
  if(!d.tunnel.privateEvidence){
   const evidence=join(d.root,'runtime','tunnel-private-'+uuid());await fs.mkdir(evidence,{recursive:true,mode:0o700})
   for(const [name,path]of [['config.json',configPath],['realm.json',join(d.root,'private/tunnel-components/idp/realm.json')],['materials.json',join(d.root,'private/tunnel/materials.json')]]){
    if(!await fs.stat(path).then(()=>true,()=>false))continue
    await fs.writeFile(join(evidence,name),await fs.readFile(path),{mode:0o600,flag:'wx'})
   }
   d.tunnel.privateEvidence={directory:evidence,classification:'private credentials and original realm; never publish as CI artifact'};await manager.save(d)
  }
  for(const db of Object.values(config.databases)){
   const ref=d.tunnel.containers.find(item=>item.id===db.containerId);if(!ref)fail('missing owned Dataset container')
   const actual=await resources.inspectContainer(ref,{allowAbsent:true}),proof=d.tunnel.datasetCleanupProof?.find(p=>p.containerId===db.containerId&&p.systemIdentifier===db.systemIdentifier&&p.objectIdentity===db.objectIdentity)
   if(!actual){if(proof)continue;fail('absent Dataset lacks completed identity proof')}
   const directory=await fs.lstat(db.dataDirectory)
   if(db.dataDirectory!==join(d.root,'private/tunnel-data',ref.key)||await fs.realpath(db.dataDirectory)!==db.dataDirectory||!directory.isDirectory()||directory.uid!==process.getuid()||directory.mode&0o077||!actual.Mounts.some(m=>m.Type==='bind'&&m.Source===db.dataDirectory&&m.Destination==='/var/lib/postgresql/data'))fail('Dataset data mount/path identity mismatch')
   if(!actual.State.Running){
    for(const name of ['PG_VERSION','global/pg_control']){const s=await fs.lstat(join(db.dataDirectory,name));if(!s.isFile()||s.isSymbolicLink()||s.size===0)fail('existing PG identity files absent; never initialize a replacement cluster')}
    await run('docker',['start',ref.id]);await readiness(resources,ref,async()=>{await resources.exec(ref,['pg_isready','-h','127.0.0.1','-U','operator','-d','postgres']);return true})
   }
   const sql=async input=>(await resources.exec(ref,['psql','-X','-U','operator','-d','postgres','-At','-v','ON_ERROR_STOP=1'],{input})).toString();if((await sql('SELECT system_identifier FROM pg_control_system();')).trim()!==db.systemIdentifier||await sql("SELECT datname||':'||oid FROM pg_database WHERE datname='business' UNION ALL SELECT rolname||':'||oid FROM pg_roles WHERE rolname IN ('owner','app') ORDER BY 1;")!==db.objectIdentity)fail('Dataset cluster/OID identity mismatch')
   d.tunnel.datasetCleanupProof||=[];if(!proof)d.tunnel.datasetCleanupProof.push({containerId:db.containerId,systemIdentifier:db.systemIdentifier,objectIdentity:db.objectIdentity,verifiedAt:new Date().toISOString()});await manager.save(d)
  }
 }
 for(const name of ['commands.json','idp-operator-commands.json']){
  const commands=join(d.root,'private/tunnel',name)
  if(d.tunnel.privateEvidence&&await fs.stat(commands).then(()=>true,()=>false)){
   const raw=await fs.readFile(commands),path=join(d.tunnel.privateEvidence.directory,name);await fs.writeFile(path,raw,{mode:0o600})
   d.tunnel.commandEvidence||=[];d.tunnel.commandEvidence.push({path,sha256:hash(raw),count:JSON.parse(raw).length});await manager.save(d)
  }
 }
 await resources.cleanup()
}

export {recoverTunnel}

// Refresh recreates only these five execution compartments. Recipes remain
// code-owned; no persisted command/argument/path is executed as configuration.
export async function recreateTunnelExecution(manager,d,key,materials,resources){
 const starter=key.match(/^starter-(control|a|b)$/),agent=key.match(/^agent-(a|b)$/)
 if(!starter&&!agent)fail('fixed execution component required')
 const saved=materials.boundary.plans.get(key)?.environment;if(!saved)fail('original receiver values missing')
 materials.boundary.plans.delete(key)
 const network=name=>{const ref=d.tunnel.networks.find(r=>r.key===name);if(!ref)fail('owned fixed network missing');return ref}
 let ref
 if(starter){
  const name=starter[1],primary=network(name==='control'?'control':'edge-'+name)
  ref=await resources.container(key,{image:d.tunnel.images.postgres.reference,network:primary,offset:3,aliases:[key],environment:saved.values,environmentResources:saved.resourceIds,args:[...common(key),...noAnonymousPGVolume,'--memory=256m','--entrypoint','sh'],command:['-c','trap "exit 0" TERM INT; while [ ! -e /tmp/start-app ]; do sleep .1; done; exec /release/starterd']})
  await resources.connect(ref,network(name==='control'?'public':'egress-'+name),3)
  await resources.exec(ref,['touch','/tmp/start-app'])
 }else{
  const name=agent[1]
  ref=await resources.container(key,{image:d.tunnel.images.postgres.reference,network:network('edge-'+name),offset:5,environment:saved.values,environmentResources:saved.resourceIds,args:[...common(key),...noAnonymousPGVolume,'--memory=128m','--entrypoint','sh'],command:['-c','trap "exit 0" TERM INT; while [ ! -e /tmp/start-agent ]; do sleep .1; done; exec /release/starteredge run -config /fixture/edge.json']})
  await resources.connect(ref,network('egress-'+name),5)
  const seal=await json(join(d.root,'private/tunnel/lifecycle.json'));if(seal.agents[key]?.started)await resources.exec(ref,['touch','/tmp/start-agent'])
 }
 return ref
}
