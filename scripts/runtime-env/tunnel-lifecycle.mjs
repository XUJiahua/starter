import {registrationCommand, startCommand} from './tunnel-registration.mjs'
// Retained lifecycle of the existing finite topology; no bootstrap/DDL/seed.
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {isDeepStrictEqual} from 'node:util'
import {hash,json,write,fail,uuid,withCleanup,throwIfCancelled} from './core.mjs'
import {loadArtifact,releasePath} from './artifact.mjs'
import {TunnelResources,executionSourcePending} from './tunnel-resources.mjs'
import {TunnelMaterials,readTunnelPrivate,validateRetainedCertificateValidity} from './tunnel-materials.mjs'
import {recordRuntimeFailure} from './runtime-failure.mjs'
import {tunnelFixtureProfile} from './tunnel-profile.mjs'
import {tunnelFixtureFiles} from './tunnel-source.mjs'

export const executionComponents=Object.freeze(['starter-control','starter-a','starter-b','agent-a','agent-b'])
const canonical=v=>typeof v==='string'&&/^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(v)
const exact=(a,b)=>isDeepStrictEqual(a,b)
const componentBuild=b=>({buildId:b.buildId,releaseDirectory:b.releaseDirectory,directory:b.directory,artifactSHA256:b.artifactSHA256,source:{commit:b.source.commit,sourceHash:b.source.sourceHash,dirty:b.source.dirty},manifest:{files:b.manifest.files}})
const lifecyclePath=d=>join(d.root,'private/tunnel/lifecycle.json')
async function saveLifecycle(manager,d,seal){await write(lifecyclePath(d),seal);d.tunnel.lifecycleSHA256=hash(await readTunnelPrivate(lifecyclePath(d)));await manager.save(d)}
async function originalConfig(d){const raw=await readTunnelPrivate(join(d.root,'private/tunnel/config.json'));if(hash(raw)!==d.tunnel.operatorConfigSHA256)fail('original operator configuration changed');return JSON.parse(raw)}
async function publishConfig(d,build){const config=await originalConfig(d);config.buildId=build.buildId;config.source=build.source;await write(join(d.root,'private/tunnel/config.json'),config);d.tunnel.operatorConfigSHA256=hash(await readTunnelPrivate(join(d.root,'private/tunnel/config.json')))}
const grantFiles=['runtime-grants.sql']
export function tunnelRoutes(d){
 if(d.targetKind!=='tunnel-topology')fail('finite tunnel allocation required')
 const explicitPublic=Boolean(d.tunnel.originsSource&&d.origins?.public&&d.origins.public===d.tunnel.origins.control)
 return {status:d.observedState==='blocked'?'blocked':d.state==='ready'?'processes-ready':d.state,owner:d.task,managerId:d.managerId,instanceId:d.instanceId,allocationId:d.allocationId,source:d.source,buildId:d.build.buildId,...(d.tunnel.certificateValidityHours!==undefined?{certificateValidityHours:d.tunnel.certificateValidityHours,certificateNotAfter:d.tunnel.certificateNotAfter}:{}),local:{origin:d.tunnel.origins.control,frontLoopbackPort:d.slot,classification:explicitPublic?'explicit operator-provided origins; public DNS/TLS/source readiness verified separately':'private TLS origin; no public DNS/route assertion'},public:explicitPublic?{status:'configured',url:d.origins.public}:{status:'not-configured',url:null},credentials:{status:'private-explicit-read',file:join(d.root,'private/tunnel/config.json')},readiness:{...d.tunnel.readiness},state:d.state,components:Object.fromEntries(Object.entries(d.tunnel.componentBuilds||{}).map(([key,b])=>[key,{buildId:b.buildId,sourceHash:b.source.sourceHash}])),operation:d.tunnel.retirement?{id:d.tunnel.retirement.operationId,phase:d.tunnel.retirement.phase||d.tunnel.retirement.state,action:'retire-stop'}:d.tunnel.refreshJournal?{id:d.tunnel.refreshJournal.operationId,phase:d.tunnel.refreshJournal.phase}:null,retirement:d.tunnel.retirement||null,nextAction:d.tunnel.retirement?d.tunnel.retirement.nextAction:d.observedState==='blocked'?'status':d.state==='stopped'?'recover':d.state==='ready'?'smoke':d.tunnel.refreshJournal&&!['complete','rolled-back'].includes(d.tunnel.refreshJournal.phase)?'recover --operation '+d.tunnel.refreshJournal.operationId:'status'}
}
export async function directorySeal(path){
 const s=await fs.lstat(path);if(!s.isDirectory()||s.isSymbolicLink()||await fs.realpath(path)!==path||s.uid!==process.getuid()||s.mode&0o077)fail('retained private directory identity invalid')
 return {device:s.dev,inode:s.ino,uid:s.uid,gid:s.gid,mode:s.mode&0o777}
}
export async function credentialSeal(d,key){
 const path=join(d.root,'private/tunnel-data',key,'credential.json')
 let s;try{s=await fs.lstat(path)}catch(e){if(e.code==='ENOENT')return null;throw e}
 if(!s.isFile()||s.isSymbolicLink()||s.nlink!==1||s.uid!==process.getuid()||(s.mode&0o777)!==0o600||s.size>4096)fail('retained credential owner/type/mode invalid')
 const raw=await readTunnelPrivate(path,4096),value=JSON.parse(raw)
 if(!exact(Object.keys(value).sort(),['agentId','controlOrigin','format','generation','secret'])||value.format!=='starter-edge-credential/v1'||value.controlOrigin!==d.tunnel.origins.control||!canonical(value.agentId)||!Number.isSafeInteger(value.generation)||value.generation<1||typeof value.secret!=='string'||!/^[A-Za-z0-9_-]{43}$/.test(value.secret)||Buffer.from(value.secret,'base64url').toString('base64url')!==value.secret||Buffer.from(value.secret,'base64url').length!==32)fail('retained credential identity invalid')
 return {agentId:value.agentId,generation:value.generation,sha256:hash(raw),credentialHash:hash('starter-tunnel/1\0device\0'+value.secret),device:s.dev,inode:s.ino}
}
export function assertTunnelCandidate(d,candidate){
 const anchor=d.tunnel.fixtureBuild||d.build
 if(candidate.source.dirty||!candidate.manifest.files.starteredge||!candidate.manifest.files['tunnel-fixture'])fail('complete clean tunnel candidate required')
 if(!exact(candidate.manifest.migrations,anchor.manifest.migrations)||!grantFiles.every(name=>candidate.manifest.files[name]===anchor.manifest.files[name]))fail('needs-offline-plan: tunnel ledger or grants differ; current preserved')
 if(tunnelFixtureProfile(d.fixture).shared&&!exact(candidate.manifest.sharedExample,anchor.manifest.sharedExample))fail('new-allocation-required: reviewed shared example changed')
 const recipes=[...tunnelFixtureFiles,'contracts/advanced/tunnel.json','scripts/runtime-env/tunnel-profile.mjs','scripts/runtime-env/tunnel-identity.mjs','scripts/runtime-env/tunnel-environment.mjs','scripts/runtime-env/tunnel-resources.mjs','scripts/runtime-env/tunnel-materials.mjs','scripts/runtime-env/tunnel-mounts.mjs','scripts/runtime-env/tunnel-lifecycle.mjs']
 for(const path of recipes){const from=anchor.source.files.find(f=>f.path===path),to=candidate.source.files.find(f=>f.path===path);if(!from||!to||from.sha256!==to.sha256||from.mode!==to.mode)fail('new-allocation-required: finite fixture/recipe source changed')}
}
// The release inventories both dialects and retained historical SQL. Only the
// current PostgreSQL lineage selected by migrate.walkCurrent can be applied.
function expectedPostgresLedger(inventory){
 if(!inventory||typeof inventory!=='object'||Array.isArray(inventory))fail('invalid migration release inventory')
 const expected=new Map()
 for(const [name,checksum]of Object.entries(inventory)){
  if(typeof checksum!=='string'||!/^[a-f0-9]{64}$/.test(checksum))fail('invalid migration release checksum')
  if(name==='v2/0001_accounts_sqlite.sql'||name==='0004_platform_admin.sql')continue
  if(name!=='v2/0001_accounts_postgres.sql'&&!/^[a-z0-9_]+\.sql$/.test(name))fail('noncanonical PostgreSQL migration inventory path')
  expected.set('sql/'+name,checksum)
 }
 if(!expected.has('sql/v2/0001_accounts_postgres.sql'))fail('PostgreSQL migration baseline missing')
 if(expected.size>256)fail('finite retained ledger exceeded')
 return expected
}
export async function liveTunnelDatabases(resources,d,config,build){
 const expected=expectedPostgresLedger(build.manifest.migrations),results={}
 for(const key of ['control','a','b']){
  const db=config.databases[key],ref=d.tunnel.containers.find(r=>r.key==='pg-'+key)
  if(!ref||ref.id!==db.containerId)fail('retained database resource mismatch')
  const sql=async(input,database='postgres')=>(await resources.exec(ref,['psql','-X','-U','operator','-d',database,'-At','-v','ON_ERROR_STOP=1'],{input})).toString()
  if((await sql('SELECT system_identifier FROM pg_control_system();')).trim()!==db.systemIdentifier||await sql("SELECT datname||':'||oid FROM pg_database WHERE datname='business' UNION ALL SELECT rolname||':'||oid FROM pg_roles WHERE rolname IN ('owner','app') ORDER BY 1;")!==db.objectIdentity)fail('retained database cluster/OID changed')
  const raw=await sql("SELECT version||':'||checksum FROM starter_v2_schema_migrations ORDER BY version LIMIT 257;",'business'),rows=raw===''?[]:(raw.endsWith('\n')?raw.slice(0,-1):raw).split('\n'),seen=new Set(),migrations={}
  if(rows.length>256)fail('finite retained ledger exceeded')
  for(const row of rows){
   const [version,checksum,...extra]=row.split(':')
   if(extra.length||seen.has(version)||!expected.has(version)||!/^[a-f0-9]{64}$/.test(checksum))fail('invalid retained ledger')
   if(checksum!==expected.get(version))fail('needs-offline-plan: actual retained ledger differs')
   seen.add(version);migrations[version.slice(4)]=checksum
  }
  if(seen.size!==expected.size)fail('needs-offline-plan: actual retained ledger differs')
  let statements=["has_schema_privilege('app','public','USAGE')","has_database_privilege('app','business','CONNECT')"]
  for(const name of grantFiles){
   const text=await fs.readFile(releasePath(build,name),'utf8')
   for(const match of text.matchAll(/GRANT\s+(SELECT(?:\s*,\s*(?:INSERT|UPDATE|DELETE))*|UPDATE\([a-z_]+\))\s+ON\s+([a-z0-9_,\s]+?)\s+TO\s+:"app_role";/g)){
    for(const table of match[2].replace(/\s/g,'').split(','))for(const privilege of match[1].split(',')){
     if(!/^starter_[a-z0-9_]+$/.test(table))fail('unsupported finite grant')
     const column=privilege.match(/^UPDATE\(([a-z_]+)\)$/)
     statements.push(column?`has_column_privilege('app','${table}','${column[1]}','UPDATE')`:`has_table_privilege('app','${table}','${privilege}')`)
    }
   }
  }
  statements.push("has_function_privilege('app','pg_catalog.pg_advisory_xact_lock(integer,integer)','EXECUTE')","NOT has_table_privilege('app','starter_tunnel_agent_catalog','INSERT,UPDATE,DELETE')","NOT has_table_privilege('app','starter_tunnel_entries','INSERT,UPDATE,DELETE')");statements.push("NOT has_schema_privilege('app','public','CREATE')","NOT has_database_privilege('app','business','TEMP')","NOT pg_has_role('app','owner','MEMBER')")
  if(statements.length<=5)fail('missing finite runtime grants')
  const flags=(await sql("SELECT (NOT rolsuper AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolbypassrls AND NOT rolinherit AND rolcanlogin)::text FROM pg_roles WHERE rolname='app';")).trim()
  if(flags!=='true'||(await sql('SELECT ('+statements.join(' AND ')+')::text;','business')).trim()!=='true')fail('retained minimum runtime grants changed')
  results[key]={systemIdentifier:db.systemIdentifier,objectIdentity:db.objectIdentity,ledgerSHA256:hash(JSON.stringify(migrations)),grantsChecked:true}
 }
 return results
}
async function materialPins(d){
 d.tunnel.materialsSHA256=hash(await readTunnelPrivate(join(d.root,'private/tunnel/materials.json')))
 d.tunnel.runtimeSourcesSHA256=hash(await readTunnelPrivate(join(d.root,'private/tunnel/runtime-sources.json')))
}
export async function initializeTunnelLifecycle(manager,d,materials){
 await materials.receipt();await materialPins(d)
 d.tunnel.fixtureBuild=d.build;d.tunnel.componentBuilds=Object.fromEntries(d.tunnel.containers.map(ref=>[ref.key,componentBuild(d.build)]))
 const directories={};for(const ref of d.tunnel.containers.filter(r=>r.key.startsWith('pg-')||r.key.startsWith('agent-')))directories[ref.key]=await directorySeal(join(d.root,'private/tunnel-data',ref.key))
 d.tunnel.operatorConfigSHA256=hash(await readTunnelPrivate(join(d.root,'private/tunnel/config.json')))
 const resources=new TunnelResources(manager,d),config=await originalConfig(d)
 const databases=await liveTunnelDatabases(resources,d,config,d.build)
 await saveLifecycle(manager,d,{format:'starter-tunnel-lifecycle/v1',instanceId:d.instanceId,allocationId:d.allocationId,datasetId:d.dataset.datasetId,...(d.tunnel.certificateValidityHours!==undefined?{certificateValidityHours:d.tunnel.certificateValidityHours,certificateNotAfter:d.tunnel.certificateNotAfter}:{}),directories,databases,agents:{},stop:null})
 d.tunnel.readiness={url:'configured',processes:'ready',static:'not-checked',smoke:'not-run'};await manager.save(d)
}
export async function retainedTunnel(manager,d,{allowStopped=false,allowCredentialChange=false}={}){
 if(!d.tunnel?.materialsSHA256||d.cleanupJournal||d.state==='destroyed')fail('retained lifecycle unavailable; never adopt an unknown allocation')
 const raw=await readTunnelPrivate(lifecyclePath(d));if(hash(raw)!==d.tunnel.lifecycleSHA256)fail('original lifecycle seal changed');const seal=JSON.parse(raw),config=await originalConfig(d);if(seal.format!=='starter-tunnel-lifecycle/v1'||seal.instanceId!==d.instanceId||seal.allocationId!==d.allocationId||seal.datasetId!==d.dataset.datasetId)fail('retained lifecycle owner mismatch');validateRetainedCertificateValidity({descriptor:d.tunnel,config,seal})
 const resources=new TunnelResources(manager,d),materials=await new TunnelMaterials(d).restore();resources.materials=materials
 const profile=tunnelFixtureProfile(d.fixture)
 if(!exact([...d.tunnel.containers.map(r=>r.key)].sort(),[...profile.components].sort()))fail('retained active component inventory changed')
 const builds=new Map();for(const ref of d.tunnel.containers){const expected=d.tunnel.componentBuilds[ref.key];if(!expected)fail('missing retained component Build');if(!builds.has(expected.buildId))builds.set(expected.buildId,await loadArtifact(releasePath(expected,'manifest.json')));const build=builds.get(expected.buildId);if(build.artifactSHA256!==expected.artifactSHA256||build.source.sourceHash!==expected.source.sourceHash)fail('retained component artifact changed')}
 for(const network of d.tunnel.networks)await resources.inspectNetwork(network)
 const actuals={}
 for(const ref of d.tunnel.containers){const actual=await resources.inspectContainer(ref);actuals[ref.key]=actual;if(!allowStopped&&!actual.State.Running)fail('retained component stopped');await resources.endpoints(ref,{allowStopped});const proof=d.tunnel.preflights.find(p=>p.component===ref.key&&p.containerId===ref.id);await materials.boundary.retained(ref.key,actual,proof);if(actual.State.Running)await resources.identity(ref,ref.key==='browser'&&(!allowStopped||d.state==='ready')?'ready':'started',{record:false})}
 for(const [component,pin]of Object.entries(seal.directories))if(!exact(await directorySeal(join(d.root,'private/tunnel-data',component)),pin))fail('retained mutable directory replaced')
 for(const [component,pin]of Object.entries(seal.agents)){if(!allowCredentialChange&&!exact(await credentialSeal(d,component),pin.credential))fail('retained registered credential changed')}
 await resources.published(d.tunnel.containers.find(r=>r.key==='front'),'8443/tcp',d.slot,{allowStopped})
 await resources.published(d.tunnel.containers.find(r=>r.key==='browser'),'9223/tcp',d.slot+200,{allowStopped})
 return {resources,materials,seal,actuals}
}
async function acceptCredential(resources,d,credential){
 const sql="SELECT a.generation||':'||a.credential_hash FROM starter_tunnel_agents a JOIN starter_tunnel_sites s ON s.id=a.site_id AND s.tenant_id=a.tenant_id AND s.owner_id=a.owner_id WHERE a.id='"+credential.agentId+"' AND a.enabled=true AND a.deleted=false AND s.enabled=true AND s.deleted=false;"
 const actual=(await resources.exec(d.tunnel.containers.find(r=>r.key==='pg-control'),['psql','-X','-U','operator','-d','business','-At','-v','ON_ERROR_STOP=1'],{input:sql})).toString().trim()
 if(actual!==String(credential.generation)+':'+credential.credentialHash)fail('registered credential not accepted by current control')
}
// Provenance is captured at the original successful register/start callsite,
// never manufactured by a first stop from arbitrary current filesystem bytes.
export async function noteTunnelAgentOperation(resources,ref,args,result){
 const {d}=resources,key=ref.key
 if(!/^agent-[ab]$/.test(key))return
 const registration=args[0]==='/release/starteredge'&&args[1]==='register',start=args[3]==='start-agent'
 if(!registration&&!start)return
 if(!d.tunnel.lifecycleSHA256||!d.tunnel.identityProof)fail('original lifecycle creation provenance required')
 const credential=await credentialSeal(d,key);if(!credential)fail('successful agent operation has no credential')
 if(!exact(args,registration?registrationCommand(credential.agentId,d.tunnel.origins.control):startCommand(credential.agentId)))fail('agent command differs from selected instance or origin')
 await acceptCredential(resources,d,credential)
 if(registration){
  if(JSON.parse(result).status!=='registered')fail('original registration response unavailable')
  const old=d.tunnel.registrations?.[key]
  if(old)await write(join(d.root,'runtime','tunnel-registration-'+uuid()+'.json'),old)
  ;(d.tunnel.registrations||={})[key]={instanceId:d.instanceId,allocationId:d.allocationId,component:key,containerId:ref.id,credential}
 }else{
  const original=d.tunnel.registrations?.[key]
  if(original?.instanceId!==d.instanceId||original.allocationId!==d.allocationId||!exact(original.credential,credential))fail('start lacks original authenticated registration provenance')
  ;(d.tunnel.startedAgents||={})[key]={agentId:credential.agentId,generation:credential.generation}
 }
 await resources.save()
}
export async function sealTunnelStop(manager,d){
 const state=await retainedTunnel(manager,d,{allowCredentialChange:true}),config=await originalConfig(d)
 state.seal.databases=await liveTunnelDatabases(state.resources,d,config,d.build)
 for(const ref of d.tunnel.containers.filter(r=>r.key.startsWith('agent-'))){
  let started=true;try{await state.resources.exec(ref,['test','-e','/tmp/start-agent'])}catch(e){if(e.exitCode!==1)throw e;started=false}
  const credential=await credentialSeal(d,ref.key),original=d.tunnel.registrations?.[ref.key]
  if(original&&!credential)fail('original registered credential missing')
  if(credential&&(!original||original.instanceId!==d.instanceId||original.allocationId!==d.allocationId||!exact(original.credential,credential)))fail('credential lacks original registration provenance')
  if(started!==Boolean(d.tunnel.startedAgents?.[ref.key]))fail('agent startup marker differs from original explicit start')
  if(started&&!credential)fail('started agent has no registered credential')
  if(credential){
   await acceptCredential(state.resources,d,credential)
  }
  state.seal.agents[ref.key]={started,credential}
 }
 state.seal.stop={operationId:uuid(),source:d.source,buildId:d.build.buildId};await saveLifecycle(manager,d,state.seal);return state
}
// This is executed only inside the already-owned browser compartment. The
// socket address is fixed; Host comes from its original CDP material, not input.
const browserCDPRequest=String.raw`
const http=require('node:http'),authority=process.argv[1];
if(!/^127\.0\.0\.1:\d{4,5}$/.test(authority))throw Error('invalid fixed CDP authority');
let timer,response,done=false;
const finish=error=>{if(done)return;done=true;clearTimeout(timer);if(error){response?.destroy();request.destroy();console.error(error);process.exitCode=1}};
const request=http.request({hostname:'127.0.0.1',port:9223,path:'/json/version',method:'GET',headers:{Host:authority},agent:false,proxyEnv:{},maxHeaderSize:4096},r=>{
 response=r;r.once('error',finish);
 if(r.statusCode!==200){finish(Error('browser CDP status '+r.statusCode));return}
 let size=0;r.on('data',b=>{size+=b.length;if(size>65536)finish(Error('browser CDP response exceeded'))});
 r.once('aborted',()=>finish(Error('browser CDP response interrupted')));r.once('end',()=>finish());
});
request.once('error',finish);timer=setTimeout(()=>finish(Error('browser CDP request deadline exceeded')),3000);request.end();`
export async function browserCDPProbeCommand(resources,d){
 const registry=await resources.manager.registry(),entries=registry.instances.filter(r=>r.instanceId===d.instanceId&&r.allocationId===d.allocationId)
 if(registry.managerId!==d.managerId||(registry.task||'starter-preview')!==d.task||entries.length!==1||entries[0].destroyed||entries[0].slot!==d.slot||!registry.slots.includes(d.slot)||!Number.isSafeInteger(d.slot)||d.slot<1025||d.slot>65335)fail('original CDP registry slot required')
 const authority='127.0.0.1:'+(d.slot+200),material=resources.materials.boundary.materials.get('config:browser-cdp')
 if(d.tunnel.browserEndpoint!=='http://'+authority||!material||material.id!=='config:browser-cdp'||material.owner!=='browser'||material.kind!=='config'||material.path!==join(d.root,'private/tunnel/operator/materials/config-browser-cdp.json'))fail('original CDP endpoint/material required')
 const raw=await readTunnelPrivate(material.path,8192)
 if(hash(raw)!==material.sha256||!exact(JSON.parse(raw),{mode:'cdp',listen:'0.0.0.0:9223',hosts:[authority]}))fail('original CDP material/authority changed')
 const browsers=d.tunnel.containers.filter(r=>r.key==='browser');if(browsers.length!==1)fail('one owned browser required')
 await resources.published(browsers[0],'9223/tcp',d.slot+200)
 return ['node','-e',browserCDPRequest,authority]
}
export async function recoverTunnel(manager,d,buildId,expectedOperation){
 if(buildId&&buildId!==d.build.buildId)fail('recover never selects a new Build; use refresh')
 if(d.tunnel.refreshJournal&&!['complete','rolled-back'].includes(d.tunnel.refreshJournal.phase))return rollbackTunnelRefresh(manager,d,expectedOperation)
 const state=await retainedTunnel(manager,d,{allowStopped:true});if(d.state==='ready')return d;if(!state.seal.stop)fail('known explicit stop required before retained recovery')
 d.state='recovering';d.tunnel.readiness={url:'configured',processes:'starting',static:'not-checked',smoke:'not-run'};await manager.save(d)
 try{
  for(const ref of d.tunnel.containers){if(ref.key.startsWith('pg-')){const dir=join(d.root,'private/tunnel-data',ref.key);for(const name of ['PG_VERSION','global/pg_control']){const file=await fs.lstat(join(dir,name));if(!file.isFile()||file.isSymbolicLink()||!file.size)fail('retained PG data missing; no initialization allowed')}}await state.resources.start(ref)}
  await waitTunnelDatabases(state.resources,d,await originalConfig(d),d.build)
  for(const pin of Object.values(state.seal.agents))if(pin.credential)await acceptCredential(state.resources,d,pin.credential)
  const browser=d.tunnel.containers.find(r=>r.key==='browser')
  await waitForComponent(state.resources,browser,()=>state.resources.exec(browser,['test','-e','/tmp/nss-ready']))
  await state.resources.exec(browser,['touch','/tmp/start-browser'])
  for(const ref of d.tunnel.containers.filter(r=>r.key.startsWith('starter-')))await state.resources.exec(ref,['touch','/tmp/start-app'])
  for(const ref of d.tunnel.containers.filter(r=>r.key.startsWith('agent-')))if(state.seal.agents[ref.key]?.started)await state.resources.exec(ref,startCommand(state.seal.agents[ref.key].credential.agentId))
  const cdpProbe=await browserCDPProbeCommand(state.resources,d)
  await waitForComponent(state.resources,browser,()=>state.resources.exec(browser,cdpProbe))
  await state.resources.identity(browser,'ready');const {proveRealmBeforeRetirement}=await import('./tunnel-environment.mjs');await proveRealmBeforeRetirement(manager,d,await originalConfig(d));d.tunnel.executionBuildProofs=await probeExecutionSources(state.resources,d);await probeTunnelStatic(state.resources,d);d.state='ready';d.readiness.local='ready';d.tunnel.readiness.processes='ready';await manager.save(d);return d
 }catch(error){d.state='recovery-required';d.tunnel.readiness.processes='failed';try{await manager.save(d)}catch{/* Preserve original recovery failure; never publish success. */}throw error}
}
async function waitForComponent(resources,ref,check){for(let n=0;n<120;n++){const actual=await resources.inspectContainer(ref);if(!actual.State.Running)fail('retained process exited');try{await check();return}catch(error){if(n===119)throw error}await new Promise(r=>setTimeout(r,500))}}
async function waitTunnelDatabases(resources,d,config,build){
 for(const ref of d.tunnel.containers.filter(r=>r.key.startsWith('pg-')))await waitForComponent(resources,ref,()=>resources.exec(ref,['pg_isready','-h','127.0.0.1','-U','operator','-d','postgres']))
 return liveTunnelDatabases(resources,d,config,build)
}

const staticRequest=String.raw`
let input='';for await(const c of process.stdin){input+=c;if(input.length>2*1024**2)throw Error('input exceeded')}
const {origin,expectedOrigin,assets,buildId}=JSON.parse(input),{createHash}=await import('node:crypto');if(typeof expectedOrigin!=='string'||origin!==expectedOrigin||new URL(origin).protocol!=='https:')throw Error('fixed control origin required');
const read=async(path,type,limit)=>{const u=new URL(path,origin);if(u.origin!==origin||u.search||u.hash)throw Error('fixed same origin path required');const r=await fetch(u,{redirect:'error',signal:AbortSignal.timeout(3000)});if(r.status!==200||!r.headers.get('content-type')?.includes(type))throw Error('static status/type');let size=0,parts=[];for await(const c of r.body){size+=c.length;if(size>limit)throw Error('static bytes exceeded');parts.push(c)}return Buffer.concat(parts)},sha=b=>createHash('sha256').update(b).digest('hex');
const html=await read('/','text/html',2*1024**2);if(sha(html)!==assets['index.html']||!html.includes('name="starter-build" content="'+buildId+'"'))throw Error('HTML identity');const scripts=[...html.toString().matchAll(/<script[^>]+src="([^"?#]+\.js)"/g)].map(m=>m[1]);if(!scripts.length||scripts.length>16)throw Error('entry inventory');for(const path of scripts){const bytes=await read(path,'javascript',32*1024**2),u=new URL(path,origin);if(sha(bytes)!==assets[u.pathname.slice(1)]||!bytes.includes('starter-build:'+buildId))throw Error('JS identity')};console.log(JSON.stringify({status:'passed',html:true,entries:scripts.length}));`
export async function probeTunnelStatic(resources,d){
 const browser=d.tunnel.containers.find(r=>r.key==='browser'),assets=await json(releasePath(d.build,'assets.json'))
 const report=JSON.parse(await resources.exec(browser,['node','--input-type=module','-e',staticRequest],{environment:{NODE_EXTRA_CA_CERTS:'/fixture/tls/ca.crt'},input:JSON.stringify({origin:d.tunnel.origins.control,expectedOrigin:d.tunnel.origins.control,assets,buildId:d.build.buildId})}))
 if(report.status!=='passed'||report.html!==true||!Number.isSafeInteger(report.entries)||report.entries<1)fail('actual tunnel static identity unavailable')
 d.tunnel.readiness||={url:'configured',processes:'ready',static:'not-checked',smoke:'not-run'};d.tunnel.readiness.static='ready'
 return report
}
export async function smokeTunnel(manager,d){
 if(d.state!=='ready')fail('smoke requires retained ready processes')
 await retainedTunnel(manager,d)
 // OIDC's actual login needs its existing browser/TOTP flow. Do not invent a
 // local-password fallback for that profile or call IdP admin as a human.
 if(d.tunnel.authentication!=='local')fail('OIDC smoke requires existing explicit browser suite; no implicit identity login')
 const resources=new TunnelResources(manager,d),browser=d.tunnel.containers.find(r=>r.key==='browser'),config=await originalConfig(d)
 const request=async(path,options={})=>JSON.parse(await resources.exec(browser,['node','/fixture/fetch-trusted.mjs'],{environment:{NODE_EXTRA_CA_CERTS:'/fixture/tls/ca.crt'},input:JSON.stringify({url:config.origins.control+path,options})}))
 const person=config.people.alice,login=await request('/api/base/login',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({username:person.username,password:person.password})}),token=login.body?.data?.token
 if(login.body?.code!==0||typeof token!=='string'||!token)fail('explicit preview login failed')
 let me,primary,logoutError
 try{me=await request('/api/starter/me',{headers:{'x-token':token}});if(me.body?.code!==0||!me.body.data?.account?.id)fail('explicit preview account context failed')}catch(error){primary=error}
 try{const logout=await withCleanup(()=>request('/api/starter/auth/logout',{method:'POST',headers:{'x-token':token}}));if(logout.status!==200)fail('explicit smoke session cleanup failed')}catch(error){logoutError=error}
 if(primary)throw primary
 if(logoutError)throw logoutError
 d.tunnel.readiness.smoke='passed';d.tunnel.smoke={status:'passed',sourceHash:d.source.sourceHash,buildId:d.build.buildId,accountId:me.body.data.account.id,classification:'explicit local login/context only; agent admission/target/business authorization remain independent'}
 await manager.save(d);return d.tunnel.smoke
}

export async function probeExecutionSources(resources,d){
 const config=await originalConfig(d),proofs=[]
 for(const key of ['control','a','b']){
  const ref=d.tunnel.containers.find(r=>r.key==='starter-'+key),expected=d.tunnel.componentBuilds[ref.key]
  if(config.runtimeEnvironments[key].STARTER_PUBLIC_URL!==resources.materials?.boundary.plans.get(ref.key)?.environment.values.STARTER_PUBLIC_URL||config.origins?.[key]!==d.tunnel.origins[key])fail('original execution public origin changed')
  const m=await waitExecutionIdentity(resources,ref,config.runtimeEnvironments[key].STARTER_LISTEN,d.instanceId,expected)
  if(!exact(config,await originalConfig(d)))fail('original execution configuration changed during read')
  proofs.push({component:ref.key,containerId:ref.id,sourceHash:m.sourceHash,buildId:m.buildId,revision:m.revision,assetManifestHash:m.assetManifestHash})
 }
 return proofs
}
async function waitExecutionIdentity(resources,ref,address,id,build){
 if(address!==resources.materials?.boundary.plans.get(ref.key)?.environment.values.STARTER_LISTEN)fail('original execution listen configuration changed')
 // Preserve the original 120 attempts/500ms readiness ceiling, with a fixed
 // total deadline and a 3s HTTP subdeadline. Permanent failures never loop.
 const signal=AbortSignal.timeout(60000)
 for(let n=0;n<120;n++){
  throwIfCancelled()
  try{
   const result=await resources.executionMetadata(ref,{signal})
   if(result.instanceId!==id||result.buildId!==build.buildId||result.sourceHash!==build.source.sourceHash||result.revision!==build.source.commit||result.assetManifestHash!==build.manifest.files['assets.json'])fail('actual execution Source/Build mismatch')
   return result
  }catch(error){if(!executionSourcePending(error)||signal.aborted||n===119)throw error}
  await new Promise(r=>setTimeout(r,500))
 }
}
async function retireExecution(manager,d,resources,refs){
 for(const ref of refs.toReversed()){
  await resources.retire(ref)
  d.tunnel.containers=d.tunnel.containers.filter(r=>r!==ref&&!(r.id&&ref.id&&r.id===ref.id))
  await manager.save(d)
 }
}
async function createExecution(manager,d,resources,materials,build){
 const {recreateTunnelExecution}=await import('./tunnel-environment.mjs')
 for(const key of executionComponents){d.tunnel.componentBuilds[key]=componentBuild(build);await manager.save(d);await recreateTunnelExecution(manager,d,key,materials,resources)}
 await materialPins(d);await manager.save(d)
 return probeExecutionSources(resources,d)
}
export async function rollbackTunnelRefresh(manager,d,expectedOperation){
 const j=d.tunnel.refreshJournal
 if(!j||j.operationId!==expectedOperation||!['retiring','creating','rollback-retiring','rollback-creating'].includes(j.phase))fail('exact known refresh operation required; mixed state blocked')
 const old=await loadArtifact(releasePath(j.oldBuild,'manifest.json'));if(old.buildId!==j.oldBuild.buildId||old.source.sourceHash!==j.oldBuild.source.sourceHash||old.source.commit!==j.oldBuild.source.commit||old.artifactSHA256!==j.oldBuild.artifactSHA256||!exact(old.manifest,j.oldBuild.manifest))fail('rollback Build identity changed')
 const resources=new TunnelResources(manager,d),config=await originalConfig(d)
 await liveTunnelDatabases(resources,d,config,old)
 // No previous safety files, DB snapshot or credential values are restored.
 // Restore only the original trusted receiver plan; it describes the same
 // immutable files and existing mutable mounts, not an old database.
 j.phase='rollback-retiring';await manager.save(d)
 await retireExecution(manager,d,resources,d.tunnel.containers.filter(r=>executionComponents.includes(r.key)))
 for(const [name,sha]of Object.entries(j.planFiles)){
  const raw=await readTunnelPrivate(join(d.root,'private/tunnel',j.operationId+'-'+name));if(hash(raw)!==sha)fail('original rollback material plan changed');await write(join(d.root,'private/tunnel',name),JSON.parse(raw))
 }
 d.tunnel.materialsSHA256=j.oldMaterialSHA256;d.tunnel.runtimeSourcesSHA256=j.oldSourcesSHA256
 for(const key of executionComponents)d.tunnel.componentBuilds[key]=componentBuild(old)
 const materials=await new TunnelMaterials(d).restore();resources.materials=materials
 j.phase='rollback-creating';j.newRefs=[];await manager.save(d)
 d.tunnel.executionBuildProofs=await createExecution(manager,d,resources,materials,old)
 await probeTunnelStatic(resources,{...d,build:old});await publishConfig(d,old)
 d.pendingBuild=null;d.readiness.local='ready';d.build=old;d.source={commit:old.source.commit,sourceHash:old.source.sourceHash,dirty:false};d.activeBuildId=old.buildId;d.state='ready';j.phase='rolled-back';d.tunnel.readiness={url:'configured',processes:'ready',static:'ready',smoke:'not-run'};await manager.save(d);return d
}
export async function refreshTunnel(manager,d,candidate){
 if(!['ready','stopped'].includes(d.state)||d.tunnel.refreshJournal&&!['complete','rolled-back'].includes(d.tunnel.refreshJournal.phase))fail('known ready/stopped tunnel required')
 assertTunnelCandidate(d,candidate)
 const wasStopped=d.state==='stopped'
 // A stopped topology first recovers its exact old sources; no bootstrap or
 // candidate may exploit an unchecked quiescent Dataset as compatibility.
 if(wasStopped)await recoverTunnel(manager,d,d.build.buildId)
 const state=await sealTunnelStop(manager,d),config=await originalConfig(d)
 await liveTunnelDatabases(state.resources,d,config,candidate)
 const old=d.build,operationId=uuid(),planFiles={}
 for(const name of ['materials.json','runtime-sources.json']){const raw=await readTunnelPrivate(join(d.root,'private/tunnel',name));planFiles[name]=hash(raw);await fs.writeFile(join(d.root,'private/tunnel',operationId+'-'+name),raw,{mode:0o600,flag:'wx'})}
 if(d.tunnel.refreshJournal)await write(join(d.root,'runtime','tunnel-refresh-'+uuid()+'.json'),d.tunnel.refreshJournal)
 d.tunnel.refreshJournal={format:'starter-tunnel-refresh/v1',operationId,phase:'retiring',oldBuild:old,candidate,oldRefs:d.tunnel.containers.filter(r=>executionComponents.includes(r.key)),newRefs:[],oldMaterialSHA256:d.tunnel.materialsSHA256,oldSourcesSHA256:d.tunnel.runtimeSourcesSHA256,planFiles}
 d.state='refreshing';d.pendingBuild=candidate;d.tunnel.readiness={url:'configured',processes:'refreshing',static:'not-checked',smoke:'not-run'};d.readiness.local='not-ready';await manager.save(d)
 try{
  await retireExecution(manager,d,state.resources,d.tunnel.refreshJournal.oldRefs)
  d.tunnel.refreshJournal.phase='creating';await manager.save(d)
  const proofs=await createExecution(manager,d,state.resources,state.materials,candidate)
  const candidateView={...d,build:candidate,source:candidate.source};await probeTunnelStatic(state.resources,candidateView)
  await publishConfig(d,candidate);d.tunnel.executionBuildProofs=proofs;d.previousBuild=old;d.build=candidate;d.source={commit:candidate.source.commit,sourceHash:candidate.source.sourceHash,dirty:false};d.activeBuildId=candidate.buildId;d.pendingBuild=null;d.tunnel.refreshJournal.phase='complete';d.state='ready';d.readiness.local='ready';d.tunnel.readiness={url:'configured',processes:'ready',static:'ready',smoke:'not-run'};await manager.save(d);return d
 }catch(error){
  try{await recordRuntimeFailure(manager,d,candidate,{phase:'tunnel-refresh',error})}catch{d.tunnel.refreshJournal.failureEvidence='unavailable'}d.tunnel.refreshJournal.failure='candidate-execution-failed';d.state='recovery-required';d.readiness.local='failed';try{await manager.save(d)}catch{/* Preserve the original operation failure. */}
  try{await rollbackTunnelRefresh(manager,d,operationId)}catch(rollback){try{await recordRuntimeFailure(manager,d,old,{phase:'tunnel-refresh-rollback',error:rollback})}catch{d.tunnel.refreshJournal.rollbackEvidence='unavailable'}d.state='recovery-required';d.tunnel.refreshJournal.rollback='failed-or-unknown';d.tunnel.readiness={url:'configured',processes:'unknown',static:'unknown',smoke:'not-run'};try{await manager.save(d)}catch{/* Preserve the original operation failure. */}}
  throw error
 }
}

// Read-only continuity evidence for the existing disposable integration. Hashes
// identify retained account/credential/trust bytes, never export their values.
export async function readTunnelContinuity(manager,d){
 if(d.mode!=='test'||d.targetKind!=='tunnel-topology'||d.state!=='ready')fail('continuity proof requires a new owned ready test allocation')
 const {resources,materials}=await retainedTunnel(manager,d,{allowCredentialChange:true}),config=await originalConfig(d),accounts={}
 const databases=await liveTunnelDatabases(resources,d,config,d.build)
 for(const key of ['control','a','b']){
  const raw=(await resources.exec(d.tunnel.containers.find(r=>r.key==='pg-'+key),['psql','-X','-U','operator','-d','business','-At','-v','ON_ERROR_STOP=1'],{input:'SELECT id FROM starter_accounts ORDER BY id LIMIT 257;'})).toString().trim(),ids=raw?raw.split('\n'):[]
  if(!ids.length||ids.length>256||new Set(ids).size!==ids.length||ids.some(id=>!canonical(id)))fail('finite actual account identity inventory invalid')
  accounts[key]={count:ids.length,sha256:hash(raw)}
 }
 const agents={}
 for(const key of ['agent-a','agent-b']){const proof=await credentialSeal(d,key);if(!proof||!exact(d.tunnel.registrations?.[key]?.credential,proof))fail('integration requires original authenticated registered agents');await acceptCredential(resources,d,proof);agents[key]=proof}
 return {datasetId:d.dataset.datasetId,slot:d.slot,origin:d.tunnel.origins.control,databases,accounts,agents,trust:Object.fromEntries([...materials.boundary.materials.values()].filter(m=>/^(ca|leaf|bundle):/.test(m.id)).map(m=>[m.id,m.sha256]))}
}
