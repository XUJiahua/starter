import {registrationCommand, startCommand} from './runtime-env/tunnel-registration.mjs'
import {platform,fixtureBytes,arch} from './tests/release-fixture.mjs'
import {test} from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {tmpdir} from 'node:os'
import {fileURLToPath} from 'node:url'
import {registerHooks} from 'node:module'
import {hash,write,uuid} from './runtime-env/core.mjs'
import {fixtureOwner} from './runtime-env/tunnel-identity.mjs'
import {TunnelMaterials,readTunnelPrivate} from './runtime-env/tunnel-materials.mjs'
import {TunnelResources,nextTunnelIdentityProofs} from './runtime-env/tunnel-resources.mjs'
import {assertTunnelCandidate,liveTunnelDatabases,tunnelRoutes,refreshTunnel} from './runtime-env/tunnel-lifecycle.mjs'
import {tunnelFixtureFiles} from './runtime-env/tunnel-source.mjs'
import {referencedBuilds} from './runtime-env/retention.mjs'
import {publicState} from './runtime-env/state.mjs'
import {previewTunnel} from './preview-tunnel.mjs'

async function directory(t){const root=await fs.mkdtemp(join(tmpdir(),'starter-tunnel-lifecycle-'));await fs.chmod(root,0o700);t.after(()=>fs.rm(root,{recursive:true}));return root}
async function materials(t){
 const root=await directory(t),d={root,instanceId:uuid(),allocationId:uuid(),worktree:root,fixture:'tunnel-local/v1',tunnel:{authentication:'local',runtimeOwner:fixtureOwner()},build:{releaseDirectory:join(root,'release'),source:{files:[]},manifest:{files:{'tunnel-fixture':hash('fixture unit bytes')}}}}
 await fs.mkdir(d.build.releaseDirectory,{mode:0o700});await fs.writeFile(join(d.build.releaseDirectory,'tunnel-fixture'),'fixture unit bytes',{mode:0o755})
 const m=new TunnelMaterials(d),key='echo-a';await fs.mkdir(m.operator,{recursive:true,mode:0o700})
 await m.config(key,'echo.json','config:echo-a',{mode:'echo'})
 m.secret('echo-password',key,'private-unit-secret-not-for-report')
 const env=m.environment(key,{PASSWORD:'private-unit-secret-not-for-report'},{PASSWORD:'echo-password'}),{plan}=await m.plan(key,env)
 const actual={Id:'a'.repeat(64),State:{Running:false},Config:{User:process.getuid()+':'+process.getgid(),Env:['PASSWORD=private-unit-secret-not-for-report']},Mounts:plan.bindings.map(b=>({Type:b.type,Source:b.source,Destination:b.target,RW:b.rw}))}
 const proof=await m.boundary.assert(key,actual);proof.environmentSHA256=hash(JSON.stringify(actual.Config.Env));d.tunnel.preflights=[proof]
 await m.receipt();d.tunnel.materialsSHA256=hash(await readTunnelPrivate(join(root,'private/tunnel/materials.json')));d.tunnel.runtimeSourcesSHA256=hash(await readTunnelPrivate(join(root,'private/tunnel/runtime-sources.json')))
 return {d,m,actual}
}
test('original material receivers restore from trusted private source, never Docker Env',async t=>{
 const {d,m,actual}=await materials(t),restored=await new TunnelMaterials(d).restore();actual.State.Running=true
 await restored.boundary.retained('echo-a',actual,d.tunnel.preflights[0])
 assert.equal(restored.boundary.plans.get('echo-a').environment.values.PASSWORD,'private-unit-secret-not-for-report')
 actual.Config.Env=['PASSWORD=foreign-private-value'];await assert.rejects(restored.boundary.retained('echo-a',actual,d.tunnel.preflights[0]),/original proof/)
 await fs.appendFile(join(m.operator,'materials/config-echo-a.json'),' ');await assert.rejects(new TunnelMaterials(d).restore(),/original material changed/)
})
test('private source rejects symlink, hardlink, public mode and changed receipt rather than sealing it',async t=>{
 const {d}=await materials(t),path=join(d.root,'private/tunnel/runtime-sources.json'),other=path+'.other'
 await fs.link(path,other);await assert.rejects(readTunnelPrivate(path),/owner\/type\/mode/);await fs.unlink(other)
 await fs.rename(path,other);await fs.symlink(other,path);await assert.rejects(readTunnelPrivate(path),/symlink/);await fs.unlink(path);await fs.rename(other,path)
 await fs.chmod(path,0o644);await assert.rejects(readTunnelPrivate(path),/owner\/type\/mode/);await fs.chmod(path,0o600)
 await fs.appendFile(path,' ');await assert.rejects(new TunnelMaterials(d).restore(),/source identity/)
})
test('candidate refuses ledger/grants/recipe changes before any stop or manager save',async()=>{
 const paths=[...tunnelFixtureFiles,'contracts/advanced/tunnel.json','scripts/runtime-env/tunnel-profile.mjs','scripts/runtime-env/tunnel-identity.mjs',...['environment','resources','materials','mounts','lifecycle'].map(n=>'scripts/runtime-env/tunnel-'+n+'.mjs')]
 const b={buildId:uuid(),source:{dirty:false,files:paths.map(path=>({path,mode:0o644,sha256:hash(path)}))},manifest:{migrations:{'0001.sql':hash('sql')},files:{starteredge:hash('edge'),'tunnel-fixture':hash('fixture'),'runtime-grants.sql':hash('runtime')}}},d={fixture:'tunnel/v1',state:'ready',build:b,tunnel:{fixtureBuild:b}}
 assertTunnelCandidate(d,structuredClone(b))
 assert.throws(()=>assertTunnelCandidate({...d,fixture:'unknown/v1'},b),/unknown finite tunnel fixture/)
 for(const mutation of ['ledger','grants','recipe','dirty']){
  const c=structuredClone(b)
  if(mutation==='ledger')c.manifest.migrations['0002.sql']=hash('new')
  if(mutation==='grants')c.manifest.files['runtime-grants.sql']=hash('new')
  if(mutation==='recipe')c.source.files[0].mode=0o755
  if(mutation==='dirty')c.source.dirty=true
  let saves=0;await assert.rejects(refreshTunnel({save:async()=>saves++},d,c));assert.equal(saves,0);assert.equal(d.state,'ready')
 }
})
test('actual lifecycle integration preflight declares its finite local fixture before allocation',async()=>{
 const paths=[...tunnelFixtureFiles,'contracts/advanced/tunnel.json','scripts/runtime-env/tunnel-profile.mjs','scripts/runtime-env/tunnel-identity.mjs',...['environment','resources','materials','mounts','lifecycle'].map(n=>'scripts/runtime-env/tunnel-'+n+'.mjs')]
 const original={buildId:uuid(),source:{dirty:false,files:paths.map(path=>({path,mode:0o644,sha256:hash(path)}))},manifest:{migrations:{'0001.sql':hash('sql')},files:{starteredge:hash('edge'),'tunnel-fixture':hash('fixture'),'runtime-grants.sql':hash('runtime')}}}
 const candidate={...structuredClone(original),buildId:uuid()},sentinel=Error('allocation boundary reached'),seen=[]
 const key='starter.lifecycle-entry.'+uuid(),url=new URL('./runtime-env/tunnel-integration.mjs',import.meta.url),prefix='starter-lifecycle-entry:'+key+'/'
 globalThis[Symbol.for(key)]={
  loadArtifact:async name=>{seen.push(name);assert.ok(['original','candidate'].includes(name));return name==='original'?original:candidate},
  Environment:class{constructor(){throw sentinel}}
 }
 const hooks=registerHooks({
  resolve(name,context,next){
   if(context.parentURL?.startsWith(url.href)&&['./artifact.mjs','./environment.mjs'].includes(name))return {url:prefix+name,shortCircuit:true}
   return next(name,context)
  },
  load(target,context,next){
   if(!target.startsWith(prefix))return next(target,context)
   const name=target.endsWith('/artifact.mjs')?'loadArtifact':'Environment'
   return {format:'module',source:'export const '+name+'=globalThis[Symbol.for('+JSON.stringify(key)+')].'+name,shortCircuit:true}
  }
 })
 try{
  const {verifyTunnelLifecycle}=await import(url.href+'?entry='+key)
  await assert.rejects(verifyTunnelLifecycle('original','candidate'),error=>error===sentinel)
  assert.deepEqual(seen,['original','candidate'])
 }finally{hooks.deregister();delete globalThis[Symbol.for(key)]}
})
test('three actual PG identities, ledgers and minimum privileges are checked independently',async t=>{
 const root=await directory(t),files=['runtime-grants.sql'];for(const name of files)await fs.copyFile(new URL('../deploy/starter/'+name,import.meta.url),join(root,name))
 const build={releaseDirectory:root,manifest:{migrations:{'0001_projects.sql':hash('migration'),'v2/0001_accounts_postgres.sql':hash('pg-baseline')}}},config={databases:{}},d={tunnel:{containers:[]}},calls=[]
 for(const key of ['control','a','b']){const id=hash(key);config.databases[key]={containerId:id,systemIdentifier:'system-'+key,objectIdentity:'business:'+key+'\n'};d.tunnel.containers.push({key:'pg-'+key,id})}
 let bad=null
 const resources={exec:async(ref,args,{input})=>{
  const key=ref.key.slice(3);calls.push({key,input})
  if(input.includes('pg_control_system'))return Buffer.from(bad===key?'foreign':'system-'+key+'\n')
  if(input.includes('UNION ALL'))return Buffer.from(config.databases[key].objectIdentity)
  if(input.startsWith("SELECT version||':'||checksum"))return Buffer.from('sql/0001_projects.sql:'+hash('migration')+'\nsql/v2/0001_accounts_postgres.sql:'+hash('pg-baseline')+'\n')
  return Buffer.from('true\n')
 }}
 const proof=await liveTunnelDatabases(resources,d,config,build);assert.deepEqual(Object.keys(proof),['control','a','b'])
 for(const key of ['control','a','b'])assert.ok(calls.some(c=>c.key===key&&c.input.includes('has_schema_privilege')))
 for(const key of ['control','a','b'])assert.ok(calls.some(c=>c.key===key&&c.input.includes('pg_advisory_xact_lock')))
 bad='b';await assert.rejects(liveTunnelDatabases(resources,d,config,build),/cluster\/OID/)
 assert.ok(calls.every(c=>!/^\s*(CREATE|GRANT|ALTER|DROP|UPDATE|INSERT|DELETE)/i.test(c.input)))
})
test('successive recover/refresh identity inventories remain bounded without increasing 64',()=>{
 let proofs=[]
 for(let cycle=0;cycle<80;cycle++)for(const component of ['starter-control','starter-a','starter-b','agent-a','agent-b','browser']){
  const ref={key:component,id:hash(component+cycle)},next=nextTunnelIdentityProofs(proofs,ref,{component,phase:'started',pid:cycle+1,startedAt:String(cycle)})
  if(cycle)assert.ok(next.obsolete.length);proofs=next.current;assert.ok(proofs.length<=6)
 }
 assert.throws(()=>nextTunnelIdentityProofs(Array.from({length:64},(_,i)=>({component:'unrelated-'+i})),{key:'browser',id:'id'},{component:'browser',phase:'started'}),/limit/)
})
test('fixture anchor, stopped/current/previous/pending/component and journal builds remain referenced',()=>{
 const b=id=>({buildId:id}),d={state:'stopped',build:b('D'),previousBuild:b('C'),pendingBuild:b('E'),tunnel:{fixtureBuild:b('A'),componentBuilds:{browser:b('A'),control:b('D'),agent:b('B')},refreshJournal:{oldBuild:b('C'),candidate:b('E')}}}
 assert.deepEqual([...referencedBuilds([d])].sort(),['A','B','C','D','E'])
 const pub=publicState(d);assert.equal(pub.tunnel.fixtureBuild.buildId,'A');assert.equal(pub.tunnel.refreshJournal.candidate.buildId,'E');assert.equal(pub.tunnel.refreshJournal.oldRefs,undefined)
})
test('routes distinguish private URL, per-component Build, process/static/smoke and unconfigured public',()=>{
 const d={targetKind:'tunnel-topology',instanceId:uuid(),allocationId:uuid(),root:'/owned',slot:40001,source:{sourceHash:hash('A')},build:{buildId:uuid()},state:'refreshing',tunnel:{origins:{control:'https://control.tunnel.test:8443'},readiness:{url:'configured',processes:'refreshing',static:'not-checked',smoke:'not-run'},componentBuilds:{front:{buildId:'A',source:{sourceHash:hash('A')}},control:{buildId:'B',source:{sourceHash:hash('B')}}},refreshJournal:{operationId:uuid(),phase:'creating'}}}
 const r=tunnelRoutes(d);assert.equal(r.public.url,null);assert.equal(r.public.status,'not-configured');assert.equal(r.readiness.smoke,'not-run');assert.equal(r.components.front.buildId,'A');assert.equal(r.components.control.buildId,'B');assert.match(r.nextAction,/recover --operation /)
})
test('finite CLI dispatches only existing methods with exact owned allocation; errors are original',async()=>{
 const instance=uuid(),allocation=uuid(),d={targetKind:'tunnel-topology',instanceId:instance,allocationId:allocation,root:'/owned',state:'ready',slot:40000,build:{buildId:uuid()},tunnel:{origins:{control:'https://control.tunnel.test:8443'},readiness:{processes:'ready'}}},calls=[],primary=new Error('private-operation-error')
 const manager={init:async()=>{},select:async()=>d,routes:async i=>{calls.push(['routes',i]);return {public:{status:'not-configured'}}},recover:async(...v)=>{calls.push(['recover',...v]);return d},stop:async()=>{throw primary},status:async()=>[d]}
 const args=['--instance',instance,'--allocation',allocation]
 await previewTunnel(['routes',...args],manager);assert.deepEqual(calls.shift(),['routes',instance])
 const operation=uuid();await previewTunnel(['recover',...args,'--operation',operation],manager);assert.deepEqual(calls.shift(),['recover',instance,undefined,operation])
 await assert.rejects(previewTunnel(['stop',...args],manager),e=>e===primary)
 await assert.rejects(previewTunnel(['routes','--instance',instance,'--allocation',uuid()],manager),/exact owned/)
 await assert.rejects(previewTunnel(['routes',...args,'--artifact','untrusted'],manager),/option not valid/)
})

// These are owned byte/JSON fixtures and domain-method stubs, NOT executable
// releases, Docker observations or native proof. They exercise the real public
// lifecycle producer and its persistence/publication/error ordering.
async function lifecycleFixture(t){
 const {mock}=t,root=await directory(t),{loadArtifact}=await import('./runtime-env/artifact.mjs'),{initializeTunnelLifecycle}=await import('./runtime-env/tunnel-lifecycle.mjs'),{tunnelProfile}=await import('./runtime-env/tunnel-profile.mjs')
 const paths=[...tunnelFixtureFiles,'contracts/advanced/tunnel.json','server/internal/starter/tunnel/agentartifact/bundle.go','scripts/runtime-env/tunnel-profile.mjs','scripts/runtime-env/tunnel-identity.mjs',...['environment','resources','materials','mounts','lifecycle'].map(n=>'scripts/runtime-env/tunnel-'+n+'.mjs')]
 const files=paths.map(path=>({path,mode:0o644,sha256:hash(path)})),source={format:'starter-source/v1',commit:'a'.repeat(40),dirty:false,sourceDateEpoch:1,files,sourceHash:hash(JSON.stringify(files))}
 async function artifact(){
  const buildId=uuid(),dir=join(root,'build-'+buildId),bytes={starterd:'unit-server-'+buildId,starterctl:'unit-ctl',starteredge:'unit-edge-'+buildId,'tunnel-fixture':'unit-fixture','assets.json':'{}','e2e-fixture.py':'# unit','starter_fixture.py':'# unit','tunnel.json':'{}','tunnel-edge.example.json':'{}','source.json':JSON.stringify(source)}
  for(const name of Object.keys(bytes))bytes[name]=fixtureBytes(name,bytes[name])
  const info={revision:source.commit,sourceHash:source.sourceHash,buildId,goos:'linux',goarch:arch,protocol:'starter-tunnel/2',capability:'starter-edge-admission/2'}
  bytes['starteredge-version.json']=JSON.stringify({...info,command:'starteredge'})
  bytes['starteredge-artifact.json']=JSON.stringify({format:'starter-edge-artifact/v1',filename:'starteredge',info,goVersion:platform.toolchain.go.split(' ')[2],size:Buffer.byteLength(bytes.starteredge),sha256:hash(bytes.starteredge)})
  for(const name of ['runtime-grants.sql'])bytes[name]=await fs.readFile(new URL('../deploy/starter/'+name,import.meta.url),'utf8')
  await fs.mkdir(dir,{mode:0o700});const modes={},digests={}
  for(const [name,raw]of Object.entries(bytes)){modes[name]=['starterd','starterctl','starteredge','tunnel-fixture'].includes(name)?0o755:0o644;await fs.writeFile(join(dir,name),raw,{mode:modes[name]});await fs.chmod(join(dir,name),modes[name]);digests[name]=hash(raw)}
  await write(join(dir,'manifest.json'),{format:'starter-release/v1',...platform,buildId,sourceHash:source.sourceHash,revision:source.commit,sourceDateEpoch:1,files:digests,modes,migrations:{'0001_projects.sql':hash('migration'),'v2/0001_accounts_postgres.sql':hash('pg-baseline')}})
  return loadArtifact(join(dir,'manifest.json'))
 }
 const A=await artifact(),B=await artifact(),C=await artifact(),profile=tunnelProfile('tunnel'),d={root,worktree:root,instanceId:uuid(),allocationId:uuid(),managerId:uuid(),task:'unit',targetKind:'tunnel-topology',mode:'test',fixture:profile.fixture,state:'ready',slot:40001,build:A,source:A.source,readiness:{local:'ready'},dataset:{datasetId:uuid()},tunnel:{authentication:'local',identityProof:{authentication:'local'},runtimeOwner:fixtureOwner(),origins:{control:'https://control.tunnel.test:8443',a:'https://edge-a.tunnel.test:8443',b:'https://edge-b.tunnel.test:8443'},images:{postgres:{reference:'fixed-unit-image'}},networks:['control','public','edge-a','edge-b','egress-a','egress-b'].map(key=>({key,id:hash(key)})),containers:[],preflights:[]}},states=new Map(),events=[],snapshots=[],fault={candidate:false,rollback:false,static:false}
 const config={instanceId:d.instanceId,allocationId:d.allocationId,buildId:A.buildId,runtimeEnvironments:{},origins:d.tunnel.origins,databases:{}}
 for(const key of profile.components){const ref={key,id:hash(key),name:key};d.tunnel.containers.push(ref);states.set(ref.id,{State:{Running:true}});d.tunnel.preflights.push({component:key,containerId:ref.id});if(key.startsWith('pg-')||key.startsWith('agent-')){const dir=join(root,'private/tunnel-data',key);await fs.mkdir(join(dir,'global'),{recursive:true,mode:0o700});if(key.startsWith('pg-')){await fs.writeFile(join(dir,'PG_VERSION'),'17',{mode:0o600});await fs.writeFile(join(dir,'global/pg_control'),'unit existing control',{mode:0o600})}}}
 for(const key of ['control','a','b']){config.runtimeEnvironments[key]={STARTER_LISTEN:'10.0.0.3:8080',STARTER_PUBLIC_URL:d.tunnel.origins[key]};config.databases[key]={containerId:hash('pg-'+key),systemIdentifier:'system-'+key,objectIdentity:'business:'+key+'\n'}}
 await write(join(root,'private/tunnel/config.json'),config)
 const manager={save:async()=>{snapshots.push(structuredClone(d));events.push('save:'+d.state)},registry:async()=>({managerId:d.managerId,task:d.task,slots:[d.slot],instances:[{instanceId:d.instanceId,allocationId:d.allocationId,slot:d.slot}]})}
 d.tunnel.browserEndpoint='http://127.0.0.1:'+(d.slot+200)
 const cdpPath=join(root,'private/tunnel/operator/materials/config-browser-cdp.json');await write(cdpPath,{mode:'cdp',listen:'0.0.0.0:9223',hosts:['127.0.0.1:'+(d.slot+200)]})
 const cdpMaterial={id:'config:browser-cdp',owner:'browser',kind:'config',path:cdpPath,sha256:hash(await fs.readFile(cdpPath))}
 const makeMaterials=()=>({boundary:{materials:new Map([[cdpMaterial.id,cdpMaterial]]),plans:new Map(profile.components.map(component=>[component,{environment:{values:{STARTER_LISTEN:'10.0.0.3:8080',STARTER_PUBLIC_URL:d.tunnel.origins[component.slice('starter-'.length)]},resourceIds:{}}}])),retained:async()=>{}},receipt:async()=>{for(const name of ['materials.json','runtime-sources.json'])await write(join(root,'private/tunnel',name),{unit:true})}})
 mock.method(TunnelMaterials.prototype,'restore',async function(){return makeMaterials()})
 mock.method(TunnelResources.prototype,'inspectNetwork',async()=>({}))
 mock.method(TunnelResources.prototype,'inspectContainer',async function(ref,{allowAbsent=false}={}){if(!states.has(ref.id)){if(allowAbsent)return null;throw Error('unit missing owned reference')}return states.get(ref.id)})
 mock.method(TunnelResources.prototype,'endpoints',async()=>[])
 mock.method(TunnelResources.prototype,'published',async()=>{})
 mock.method(TunnelResources.prototype,'identity',async()=>({}))
 mock.method(TunnelResources.prototype,'start',async ref=>{events.push('start:'+ref.key);states.get(ref.id).State.Running=true})
 mock.method(TunnelResources.prototype,'stop',async ref=>{events.push('stop:'+ref.key);states.get(ref.id).State.Running=false})
 mock.method(TunnelResources.prototype,'retire',async ref=>{events.push('retire:'+ref.key);states.delete(ref.id)})
 const first=new Error('first candidate failure; private'),rollbackError=new Error('rollback failure; private')
 mock.method(TunnelResources.prototype,'container',async function(key){
  const ref={key,id:uuid(),name:key+'-'+d.tunnel.refreshJournal.operationId};d.tunnel.containers.push(ref);d.tunnel.refreshJournal.newRefs.push(ref);states.set(ref.id,{State:{Running:true}});this.materials.boundary.plans.set(key,{environment:{values:{STARTER_LISTEN:'10.0.0.3:8080',STARTER_PUBLIC_URL:d.tunnel.origins[key.slice('starter-'.length)]},resourceIds:{}}});d.tunnel.preflights=d.tunnel.preflights.filter(p=>p.component!==key);d.tunnel.preflights.push({component:key,containerId:ref.id});await manager.save(d)
  if(fault.candidate&&d.tunnel.refreshJournal.phase==='creating'&&key==='starter-a'){fault.candidate=false;throw first}
  if(fault.rollback&&d.tunnel.refreshJournal.phase==='rollback-creating'&&key==='starter-a')throw rollbackError
  return ref
 })
 mock.method(TunnelResources.prototype,'connect',async()=>{})
 mock.method(TunnelResources.prototype,'executionMetadata',async ref=>{const b=d.tunnel.componentBuilds[ref.key];events.push('source:'+ref.key);return {instanceId:d.instanceId,buildId:b.buildId,sourceHash:b.source.sourceHash,revision:b.source.commit,assetManifestHash:b.manifest.files['assets.json']}})
 mock.method(TunnelResources.prototype,'exec',async function(ref,args,{input}={}){
  if(args[0]==='test'&&args.at(-1)==='/tmp/start-agent')throw Object.assign(new Error('not previously started'),{exitCode:1})
  if(args[0]==='psql'){
   if(input.includes('pg_control_system'))return Buffer.from(config.databases[ref.key.slice(3)].systemIdentifier+'\n')
   if(input.startsWith("SELECT a.generation||':'||a.credential_hash")){for(const key of ['agent-a','agent-b']){try{const c=JSON.parse(await fs.readFile(join(root,'private/tunnel-data',key,'credential.json')));if(input.includes(c.agentId))return Buffer.from(c.generation+':'+hash('starter-tunnel/1\0device\0'+c.secret)+'\n')}catch{/* Unregistered peer has no credential in this domain stub. */}}return Buffer.from('')}
   if(input.includes('UNION ALL'))return Buffer.from(config.databases[ref.key.slice(3)].objectIdentity)
   if(input.startsWith("SELECT version||':'||checksum"))return Buffer.from('sql/0001_projects.sql:'+hash('migration')+'\nsql/v2/0001_accounts_postgres.sql:'+hash('pg-baseline')+'\n')
   return Buffer.from('true\n')
  }
  if(args.includes('--input-type=module')){events.push('static');if(fault.static){fault.static=false;throw first}return Buffer.from(JSON.stringify({status:'passed',html:true,entries:1}))}
  return Buffer.from('{}')
 })
 await initializeTunnelLifecycle(manager,d,makeMaterials());events.length=0;snapshots.length=0
 return {root,A,B,C,d,manager,states,events,snapshots,fault,first,rollbackError}
}
test('real lifecycle producer supports two refreshes and two stop/recover cycles without reseed',async t=>{
 const f=await lifecycleFixture(t),{d,manager,A,B,C,snapshots,events}=f,{stopTunnel}=await import('./runtime-env/tunnel-environment.mjs'),{recoverTunnel}=await import('./runtime-env/tunnel-lifecycle.mjs')
 const pg=d.tunnel.containers.filter(r=>r.key.startsWith('pg-')).map(r=>r.id),datasetId=d.dataset.datasetId
 for(const candidate of [B,C]){
  await refreshTunnel(manager,d,candidate);assert.equal(d.build.buildId,candidate.buildId);assert.equal(d.tunnel.fixtureBuild.buildId,A.buildId);assert.equal(d.tunnel.containers.length,14)
  assert.equal(d.tunnel.componentBuilds.front.buildId,A.buildId);assert.equal(d.tunnel.componentBuilds['starter-control'].buildId,candidate.buildId)
  assert.deepEqual(d.tunnel.containers.filter(r=>r.key.startsWith('pg-')).map(r=>r.id),pg)
  for(let n=0;n<2;n++){await stopTunnel(manager,d);const count=events.filter(e=>e.startsWith('stop:')).length;await stopTunnel(manager,d);assert.equal(events.filter(e=>e.startsWith('stop:')).length,count);await recoverTunnel(manager,d);assert.equal(d.state,'ready');assert.equal(d.readiness.local,'ready');assert.equal(d.dataset.datasetId,datasetId)}
 }
 assert.ok(snapshots.some(s=>s.state==='refreshing'&&s.tunnel.readiness.processes==='refreshing'&&s.readiness.local==='not-ready'))
 for(const s of snapshots.filter(s=>s.state==='ready'))for(const key of ['starter-control','starter-a','starter-b','agent-a','agent-b'])assert.equal(s.tunnel.componentBuilds[key].buildId,s.build.buildId)
 assert.ok(events.includes('static'));assert.equal(d.tunnel.readiness.smoke,'not-run')
})
test('partial candidate creation is retired before rollback and primary error is retained',async t=>{
 const f=await lifecycleFixture(t);f.fault.candidate=true
 await assert.rejects(refreshTunnel(f.manager,f.d,f.B),error=>error===f.first)
 assert.equal(f.d.state,'ready');assert.equal(f.d.build.buildId,f.A.buildId);assert.equal(f.d.pendingBuild,null);assert.equal(f.d.tunnel.refreshJournal.phase,'rolled-back');assert.equal(f.d.tunnel.containers.length,14)
 assert.equal(f.d.runtimeFailures.length,1);assert.equal((await fs.readdir(join(f.root,'runtime'))).filter(p=>p.startsWith('runtime-failure-')&&p.endsWith('.json')).length,1)
 assert.ok(f.events.filter(e=>e==='retire:starter-a').length>=2)
})
test('failed rollback remains recovery-required with actual mixed components, exact operation required',async t=>{
 const f=await lifecycleFixture(t);f.fault.candidate=true;f.fault.rollback=true
 await assert.rejects(refreshTunnel(f.manager,f.d,f.B),error=>error===f.first)
 assert.equal(f.d.state,'recovery-required');assert.equal(f.d.tunnel.readiness.processes,'unknown');assert.equal(f.d.runtimeFailures.length,2)
 const {rollbackTunnelRefresh}=await import('./runtime-env/tunnel-lifecycle.mjs')
 const oldEvents=f.events.length;await assert.rejects(rollbackTunnelRefresh(f.manager,f.d,uuid()),/exact known refresh/);assert.equal(f.events.length,oldEvents)
 f.fault.rollback=false;await rollbackTunnelRefresh(f.manager,f.d,f.d.tunnel.refreshJournal.operationId);assert.equal(f.d.state,'ready');assert.equal(f.d.build.buildId,f.A.buildId)
})

test('stopped publication checks original HostConfig while running requires the actual live binding',async t=>{
 const actual={State:{Running:false},NetworkSettings:{Ports:{}},HostConfig:{PortBindings:{'8443/tcp':[{HostIp:'127.0.0.1',HostPort:'40001'}]}}}
 const resources=new TunnelResources({},{tunnel:{runtimeOwner:fixtureOwner()}})
 t.mock.method(resources,'inspectContainer',async()=>actual)
 await resources.published({},'8443/tcp',40001,{allowStopped:true})
 actual.State.Running=true;await assert.rejects(resources.published({},'8443/tcp',40001,{allowStopped:true}),/publication/)
 actual.State.Running=false;actual.HostConfig.PortBindings['8443/tcp'][0].HostIp='0.0.0.0';await assert.rejects(resources.published({},'8443/tcp',40001,{allowStopped:true}),/publication/)
})

test('first stop never adopts an arbitrary valid current credential; original register/start provenance is required',async t=>{
 const f=await lifecycleFixture(t),{noteTunnelAgentOperation,sealTunnelStop}=await import('./runtime-env/tunnel-lifecycle.mjs'),ref=f.d.tunnel.containers.find(r=>r.key==='agent-a'),file=join(f.root,'private/tunnel-data/agent-a/credential.json'),credential={format:'starter-edge-credential/v1',controlOrigin:f.d.tunnel.origins.control,agentId:uuid(),generation:1,secret:Buffer.alloc(32,1).toString('base64url')}
 await write(file,credential)
 await assert.rejects(sealTunnelStop(f.manager,f.d),/lacks original registration provenance/)
 const resources=new TunnelResources(f.manager,f.d),registration=registrationCommand(credential.agentId,f.d.tunnel.origins.control)
 await noteTunnelAgentOperation(resources,ref,registration,Buffer.from('{"status":"registered"}'))
 assert.equal(f.d.tunnel.registrations['agent-a'].credential.agentId,credential.agentId)
 await noteTunnelAgentOperation(resources,ref,startCommand(credential.agentId),Buffer.from(''))
 assert.deepEqual(f.d.tunnel.startedAgents['agent-a'],{agentId:credential.agentId,generation:1})
 // A later credential that the control stub accepts is insufficient by itself.
 await write(file,{...credential,generation:2,secret:Buffer.alloc(32,2).toString('base64url')})
 await assert.rejects(noteTunnelAgentOperation(resources,ref,startCommand(credential.agentId),Buffer.from('')),/original authenticated registration provenance/)
 await assert.rejects(sealTunnelStop(f.manager,f.d),/lacks original registration provenance/)
})

test('integration verification uses only the last actual online status versions and never retries a mutation',async t=>{
 const {verifyRefreshedAgents}=await import('./runtime-env/tunnel-integration.mjs'),id=uuid(),sites={a:{agent:{id,version:999,approvalVersion:999}}}
 for(const mode of ['online','zero-approval','missing','invalid','conflict','forbidden','request-error'])await t.test(mode,async()=>{
  const calls=[],original=new Error('private original request failure');let reads=0
  const h={page:{waitForTimeout:async ms=>assert.equal(ms,100),evaluate:async(_producer,request)=>{
   calls.push(request)
   if(request.method==='GET')return {status:200,body:{data:++reads===1?{online:false,agentVersion:3,approvalVersion:1}:{online:true,...(mode==='missing'?{}:{agentVersion:mode==='invalid'?0:17,approvalVersion:mode==='zero-approval'?0:4})}}}
   if(mode==='request-error')throw original
   assert.deepEqual(request.body,{agentVersion:17,approvalVersion:mode==='zero-approval'?0:4})
   return {status:mode==='conflict'?409:mode==='forbidden'?403:200,body:{data:{state:'admitted'}}}
  }}}
  if(mode==='online'||mode==='zero-approval')await verifyRefreshedAgents(h,sites)
  else await assert.rejects(verifyRefreshedAgents(h,sites),mode==='request-error'?error=>error===original:mode==='conflict'||mode==='forbidden'?error=>error.code==='ERR_ASSERTION'&&error.actual===(mode==='conflict'?409:403)&&error.expected===200:undefined)
  const posts=calls.filter(c=>c.method==='POST')
  assert.equal(posts.length,['missing','invalid'].includes(mode)?0:1)
  assert.equal(reads,2);assert.equal(calls.at(-1).path.includes('?'),false)
 })
})

test('rollback reload rejects self-consistent changed old artifact or inventory before any resource action',async t=>{
 const {rollbackTunnelRefresh}=await import('./runtime-env/tunnel-lifecycle.mjs'),{loadArtifact}=await import('./runtime-env/artifact.mjs')
 for(const kind of ['server-bytes','other-file','inventory'])await t.test(kind,async t=>{
  const f=await lifecycleFixture(t);f.fault.candidate=true;f.fault.rollback=true
  await assert.rejects(refreshTunnel(f.manager,f.d,f.B),error=>error===f.first)
  f.fault.rollback=false
  const operationId=f.d.tunnel.refreshJournal.operationId,path=join(f.A.releaseDirectory,'manifest.json'),manifest=JSON.parse(await fs.readFile(path)),inventory=f.d.tunnel.containers.map(r=>r.id)
  const name=kind==='server-bytes'?'starterd':kind==='other-file'?'assets.json':'extra.txt',bytes=fixtureBytes(name,kind==='other-file'?'{}\n':'different owned fixture bytes')
  await fs.writeFile(join(f.A.releaseDirectory,name),bytes,{mode:0o644})
  if(kind==='inventory'){
   // The fixture deliberately declares this new file as public artifact bytes;
   // create it exactly even when the CI diagnostic wrapper uses umask 077.
   await fs.chmod(join(f.A.releaseDirectory,name),0o644);manifest.modes[name]=0o644
  }
  manifest.files[name]=hash(bytes);await write(path,manifest)
  // The original loader DOES accept this new self-consistent manifest. The
  // historical rollback pin, rather than relaxed loader validation, must refuse.
  const reloaded=await loadArtifact(path);assert.equal(reloaded.buildId,f.A.buildId);assert.equal(reloaded.source.sourceHash,f.A.source.sourceHash)
  const events=f.events.length,saves=f.snapshots.length
  await assert.rejects(rollbackTunnelRefresh(f.manager,f.d,operationId),/rollback Build identity changed/)
  assert.equal(f.events.length,events);assert.equal(f.snapshots.length,saves);assert.deepEqual(f.d.tunnel.containers.map(r=>r.id),inventory)
 })
})

// Independent expected input: reproduce the release's recursive SQL inventory
// and Go walkCurrent's filesystem selection, not the consumer's new projector.
async function checkoutPGLedger(){
 const root=new URL('../server/internal/starter/migrate/sql/',import.meta.url),migrations={}
 const inventory=async(directory,prefix='')=>{for(const entry of await fs.readdir(directory,{withFileTypes:true})){const name=prefix+entry.name,url=new URL(entry.name+(entry.isDirectory()?'/':''),directory);if(entry.isDirectory())await inventory(url,name+'/');else if(entry.isFile()&&entry.name.endsWith('.sql'))migrations[name]=hash(await fs.readFile(url))}}
 await inventory(root)
 const flat=(await fs.readdir(root,{withFileTypes:true})).filter(e=>e.isFile()&&e.name.endsWith('.sql')&&e.name!=='0004_platform_admin.sql').map(e=>e.name)
 const selected=['v2/0001_accounts_postgres.sql',...flat].sort(),rows=[]
 for(const name of selected)rows.push('sql/'+name+':'+hash(await fs.readFile(new URL(name,root))))
 const config={databases:{}},d={tunnel:{containers:[]}},calls=[],ledger={}
 for(const key of ['control','a','b']){const id=hash('checkout-pg-'+key);config.databases[key]={containerId:id,systemIdentifier:'system-'+key,objectIdentity:'business:'+key+'\n'};d.tunnel.containers.push({key:'pg-'+key,id});ledger[key]=[...rows]}
 const resources={exec:async(ref,args,{input})=>{
  const key=ref.key.slice(3);calls.push({key,input})
  if(input.includes('pg_control_system'))return Buffer.from(config.databases[key].systemIdentifier+'\n')
  if(input.includes('UNION ALL'))return Buffer.from(config.databases[key].objectIdentity)
  if(input.startsWith("SELECT version||':'||checksum"))return Buffer.from(ledger[key].join('\n')+'\n')
  return Buffer.from('true\n')
 }}
 return {build:{releaseDirectory:fileURLToPath(new URL('../deploy/starter/',import.meta.url)),manifest:{migrations}},config,d,resources,ledger,calls,rows}
}

test('canonical checkout PostgreSQL lineage accepts its v2 baseline and all applied checksums on three databases',async()=>{
 const f=await checkoutPGLedger(),proof=await liveTunnelDatabases(f.resources,f.d,f.config,f.build)
 assert.deepEqual(Object.keys(proof),['control','a','b'])
 assert.ok(f.rows.some(r=>r.startsWith('sql/v2/0001_accounts_postgres.sql:')))
 assert.ok(Object.hasOwn(f.build.manifest.migrations,'v2/0001_accounts_sqlite.sql'))
 assert.ok(Object.hasOwn(f.build.manifest.migrations,'0004_platform_admin.sql'))
 for(const key of ['control','a','b']){assert.equal(proof[key].grantsChecked,true);assert.ok(f.calls.some(c=>c.key===key&&c.input.includes('has_schema_privilege')))}
})

test('canonical PostgreSQL ledger is closed against wrong lineage duplicate missing and damaged rows in any database',async t=>{
 for(const key of ['control','a','b'])for(const kind of ['sqlite','legacy','unknown','nested','duplicate','missing','bad-checksum','mismatch'])await t.test(key+'/'+kind,async()=>{
  const f=await checkoutPGLedger(),rows=f.ledger[key],first=rows[0]
  if(kind==='sqlite')rows.push('sql/v2/0001_accounts_sqlite.sql:'+f.build.manifest.migrations['v2/0001_accounts_sqlite.sql'])
  if(kind==='legacy')rows.push('sql/0004_platform_admin.sql:'+f.build.manifest.migrations['0004_platform_admin.sql'])
  if(kind==='unknown')rows.push('sql/9999_unknown.sql:'+hash('unknown'))
  if(kind==='nested')rows.push('sql/v2/9999_unknown.sql:'+hash('unknown'))
  if(kind==='duplicate')rows.push(first)
  if(kind==='missing')rows.pop()
  if(kind==='bad-checksum')rows[0]=first.split(':')[0]+':not-a-sha'
  if(kind==='mismatch')rows[0]=first.split(':')[0]+':'+hash('different migration bytes')
  await assert.rejects(liveTunnelDatabases(f.resources,f.d,f.config,f.build),/retained ledger/)
  assert.ok(f.calls.some(c=>c.key===key&&c.input.startsWith("SELECT version||':'||checksum")))
  assert.ok(f.calls.every(c=>!/^\s*(CREATE|GRANT|ALTER|DROP|UPDATE|INSERT|DELETE)/i.test(c.input)))
 })
 for(const kind of ['dot-segment','leading-space','trailing-space'])await t.test(kind,async()=>{
  const f=await checkoutPGLedger()
  if(kind==='dot-segment')f.ledger.control.push('sql/v2/../0001_projects.sql:'+f.build.manifest.migrations['0001_projects.sql'])
  if(kind==='leading-space')f.ledger.control[0]=' '+f.ledger.control[0]
  if(kind==='trailing-space')f.ledger.control[f.ledger.control.length-1]+=' '
  await assert.rejects(liveTunnelDatabases(f.resources,f.d,f.config,f.build),/invalid retained ledger/)
 })
})

test('noncanonical release migration inventory or missing PG baseline refuses before any DB read',async t=>{
 for(const kind of ['missing-pg','unknown-v2','traversal','double-prefix','bad-checksum','array-checksum'])await t.test(kind,async()=>{
  const f=await checkoutPGLedger(),m=f.build.manifest.migrations
  if(kind==='missing-pg')delete m['v2/0001_accounts_postgres.sql']
  if(kind==='unknown-v2')m['v2/0001_accounts_mysql.sql']=hash('unknown dialect')
  if(kind==='traversal')m['../0001_projects.sql']=m['0001_projects.sql']
  if(kind==='double-prefix')m['sql/0001_projects.sql']=m['0001_projects.sql']
  if(kind==='bad-checksum')m['0001_projects.sql']='invalid'
  if(kind==='array-checksum')m['0001_projects.sql']=[m['0001_projects.sql']]
  await assert.rejects(liveTunnelDatabases(f.resources,f.d,f.config,f.build),/migration (?:inventory|baseline|release checksum)/)
  assert.equal(f.calls.length,0)
 })
})

test('canonical appended migration is not rejected by a hardcoded original inventory count',async()=>{
 const f=await checkoutPGLedger(),name='9998_additive_example.sql',checksum=hash('owned test append-only migration metadata')
 f.build.manifest.migrations[name]=checksum
 for(const key of ['control','a','b'])f.ledger[key].push('sql/'+name+':'+checksum)
 assert.deepEqual(Object.keys(await liveTunnelDatabases(f.resources,f.d,f.config,f.build)),['control','a','b'])
})


function businessRequestFixture(){
 const ownerId='gva:'+uuid(),sites={},rows=new Map(),overrides=new Map(),expected=[],calls=[]
 for(const key of ['a','b']){
  const site={id:uuid(),tenantId:'alpha',ownerId,title:'Retained site '+key,enabled:true},applications=[
   {id:uuid(),tenantId:'alpha',ownerId,siteId:site.id,title:'Private application '+key,enabled:true,publicHost:'edge-'+key+'.tunnel.test:8443',targetURL:'https://app-'+key+'.internal:8444'},
   {id:uuid(),tenantId:'alpha',ownerId,siteId:site.id,title:'Transport application '+key,enabled:true,publicHost:'stream-'+key+'.tunnel.test:8443',targetURL:'http://echo-'+key+'.internal:8081'}]
  sites[key]={site:{...site,version:1,safetyRevision:1},applications:applications.map((app,index)=>({...app,version:1,routingRevision:1,transport:index===1}))}
  rows.set('/api/starter/tenants/alpha/tunnel/sites/'+site.id,{...site,version:5,safetyRevision:3,createdAt:'2026-12-15T00:00:00Z'})
  for(const app of applications)rows.set('/api/starter/tenants/alpha/tunnel/applications/'+app.id,{...app,version:7,routingRevision:2,updatedAt:'2026-12-15T01:00:00Z'})
  expected.push({site,applications})
 }
 const h={d:{runId:uuid()},c:{subjects:{control:{alice:ownerId}}},page:{evaluate:async(_producer,request)=>{
  calls.push(request)
  // The real control Alice fixture supplies tunnel.read, never projects.*.
  if(request.path.includes('/projects')||request.method!=='GET')return {status:403,body:{code:7}}
  if(overrides.has(request.path))return overrides.get(request.path)
  if(!rows.has(request.path))return {status:404,body:{code:7}}
  return {status:200,body:{code:0,data:structuredClone(rows.get(request.path))}}
 }}}
 return {h,sites,rows,overrides,expected,calls}
}
test('integration retained business snapshot uses authorized site/application GET values, never project writes',async()=>{
 const {readTunnelBusiness}=await import('./runtime-env/tunnel-integration.mjs'),f=businessRequestFixture()
 assert.deepEqual(await readTunnelBusiness(f.h,f.sites),f.expected)
 assert.equal(f.calls.length,6);assert.ok(f.calls.every(r=>r.method==='GET'&&r.body===undefined&&!r.path.includes('/projects')))
})

test('retained business snapshot rejects changed scoped data or unsuccessful GET without writes or retry',async t=>{
 const {readTunnelBusiness}=await import('./runtime-env/tunnel-integration.mjs')
 const mutations=[
  ...['site','application'].flatMap(kind=>['id','tenantId','ownerId','title','enabled'].map(field=>({name:kind+' '+field,kind,change:row=>{row[field]=field==='enabled'?false:field==='id'?uuid():'changed'}}))),
  ...['siteId','publicHost','targetURL'].map(field=>({name:'application '+field,kind:'application',change:row=>{row[field]='changed'}})),
  ...['site','application'].map(kind=>({name:kind+' missing field',kind,change:row=>{delete row.title}})),
  ...['site','application'].flatMap(kind=>[403,404].map(status=>({name:kind+' HTTP '+status,kind,response:{status,body:{code:7}}}))),
  {name:'missing row',kind:'application',missing:true},
  {name:'error code despite HTTP200',kind:'application',response:{status:200,body:{code:7,data:{}}}},
  {name:'missing success data',kind:'application',response:{status:200,body:{code:0}}}
 ]
 for(const mutation of mutations)await t.test(mutation.name,async()=>{
  const f=businessRequestFixture(),initial=await readTunnelBusiness(f.h,f.sites);assert.deepEqual(initial,f.expected);f.calls.length=0
  // Change B, after A's successful reads, to prove partial snapshots do not pass.
  const id=mutation.kind==='site'?f.sites.b.site.id:f.sites.b.applications[1].id,path='/api/starter/tenants/alpha/tunnel/'+(mutation.kind==='site'?'sites':'applications')+'/'+id
  if(mutation.change)mutation.change(f.rows.get(path))
  if(mutation.response)f.overrides.set(path,mutation.response)
  if(mutation.missing)f.rows.delete(path)
  await assert.rejects(readTunnelBusiness(f.h,f.sites))
  assert.equal(f.calls.filter(r=>r.path===path).length,1);assert.ok(f.calls.every(r=>r.method==='GET'&&r.body===undefined&&!r.path.includes('/projects')))
 })
})
test('retained business snapshot preserves exact values while observations, versions and timestamps can change',async()=>{
 const {readTunnelBusiness}=await import('./runtime-env/tunnel-integration.mjs'),f=businessRequestFixture(),initial=await readTunnelBusiness(f.h,f.sites)
 for(const row of f.rows.values())Object.assign(row,{online:false,admitted:false,updatedAt:'2026-12-16T00:00:00Z',version:99,safetyRevision:8,routingRevision:9})
 assert.deepEqual(await readTunnelBusiness(f.h,f.sites),initial);assert.deepEqual(initial,f.expected)
 assert.equal(f.calls.length,12);assert.ok(f.calls.every(r=>r.method==='GET'&&r.body===undefined))
})
test('retained business snapshot propagates the original request error and rejects missing seeded scope',async()=>{
 const {readTunnelBusiness}=await import('./runtime-env/tunnel-integration.mjs'),f=businessRequestFixture(),original=new Error('original private read failure'),evaluate=f.h.page.evaluate
 f.h.page.evaluate=async(...args)=>{if(args[1].path.endsWith(f.sites.a.site.id))throw original;return evaluate(...args)}
 await assert.rejects(readTunnelBusiness(f.h,f.sites),error=>error===original)
 await assert.rejects(readTunnelBusiness(f.h,{}));assert.equal(f.calls.length,0)
})


// Only the child HTTP transport maps the production fixed port to an owned
// ephemeral server. No host 9223/slot service, Docker or Chromium is contacted.
async function cdpCommandFixture(t){
 const root=await directory(t),id=uuid(),allocation=uuid(),managerId=uuid(),authority='127.0.0.1:19310',d={root,instanceId:id,allocationId:allocation,managerId,task:'owned-cdp-unit',slot:19110,tunnel:{containers:[{key:'browser',id:hash('browser')}],browserEndpoint:'http://'+authority}}
 const registry={managerId,task:d.task,slots:[19110,19127],instances:[{instanceId:id,allocationId:allocation,slot:19110}]},path=join(root,'private/tunnel/operator/materials/config-browser-cdp.json')
 await write(path,{mode:'cdp',listen:'0.0.0.0:9223',hosts:[authority]})
 const material={id:'config:browser-cdp',owner:'browser',kind:'config',path,sha256:hash(await fs.readFile(path))},calls=[]
 const resources={manager:{registry:async()=>registry},materials:{boundary:{materials:new Map([[material.id,material]])}},published:async(...v)=>calls.push(v)},requests=[],statuses=[]
 const {createServer}=await import('node:http'),server=createServer((req,res)=>{requests.push({method:req.method,path:req.url,host:req.headers.host});res.setHeader('content-type','application/json');const status=req.headers.host===authority?200:421;statuses.push(status);res.writeHead(status);res.end('{}')})
 const sockets=new Set();server.on('connection',s=>{sockets.add(s);s.once('close',()=>sockets.delete(s))})
 await new Promise((yes,no)=>{server.once('error',no);server.listen({host:'127.0.0.1',port:0,exclusive:true},yes)})
 t.after(async()=>{for(const socket of sockets)socket.destroy();await new Promise((yes,no)=>server.close(error=>error?no(error):yes()))})
 const preload=join(root,'http-boundary.mjs'),port=server.address().port
 await fs.writeFile(preload,`import assert from 'node:assert/strict';import http from 'node:http';const request=http.request,fetch=globalThis.fetch;
 http.request=(options,cb)=>{assert.equal(options.hostname,'127.0.0.1');assert.equal(options.port,9223);assert.equal(options.path,'/json/version');return request({...options,port:${port}},cb)};
 globalThis.fetch=(url,options={})=>{assert.equal(url,'http://127.0.0.1:9223/json/version');return fetch('http://127.0.0.1:${port}/json/version',{...options,headers:{Host:'127.0.0.1:9223',...options.headers}})};`,{mode:0o600})
 const execute=async args=>{const {run}=await import('./runtime-env/core.mjs');assert.equal(args[0],'node');return run(process.execPath,['--import',preload,...args.slice(1)])}
 return {root,d,registry,material,path,resources,calls,requests,statuses,execute,authority}
}
test('recovery CDP command sends the original allowed Host through an actual owned HTTP guard',async t=>{
 const {browserCDPProbeCommand}=await import('./runtime-env/tunnel-lifecycle.mjs'),f=await cdpCommandFixture(t)
 let primary;try{await f.execute(await browserCDPProbeCommand(f.resources,f.d))}catch(error){primary=error}
 assert.deepEqual(f.statuses,[200]);if(primary)throw primary
 assert.deepEqual(f.requests,[{method:'GET',path:'/json/version',host:f.authority}])
 assert.deepEqual(f.calls,[[f.d.tunnel.containers[0],'9223/tcp',19310]])
})

test('recovery CDP command keeps a wrong wire authority rejected by the actual HTTP guard',async t=>{
 const {browserCDPProbeCommand}=await import('./runtime-env/tunnel-lifecycle.mjs'),f=await cdpCommandFixture(t),args=await browserCDPProbeCommand(f.resources,f.d)
 // Deliberately corrupt the test copy after the production producer; its valid
 // private material is unchanged and never authorizes this alternate Host.
 const wrong=[...args.slice(0,-1),'127.0.0.1:19327']
 await assert.rejects(f.execute(wrong),error=>error.exitCode===1&&String(error.cause).includes('browser CDP status 421'))
 assert.deepEqual(f.statuses,[421]);assert.equal(f.requests[0].host,'127.0.0.1:19327')
})
test('recovery CDP producer rejects inconsistent trusted authority before any HTTP or publication',async t=>{
 for(const kind of ['material-host','registry-slot','browser-endpoint','tampered-material','material-owner'])await t.test(kind,async sub=>{
  const {browserCDPProbeCommand}=await import('./runtime-env/tunnel-lifecycle.mjs'),f=await cdpCommandFixture(sub)
  if(kind==='material-host'){await write(f.path,{mode:'cdp',listen:'0.0.0.0:9223',hosts:['127.0.0.1:19327']});f.material.sha256=hash(await fs.readFile(f.path))}
  if(kind==='registry-slot')f.registry.instances[0].slot=19127
  if(kind==='browser-endpoint')f.d.tunnel.browserEndpoint='http://127.0.0.1:19327'
  if(kind==='tampered-material')await fs.appendFile(f.path,' ')
  if(kind==='material-owner')f.material.owner='starter-control'
  await assert.rejects(browserCDPProbeCommand(f.resources,f.d),/CDP/)
  assert.equal(f.calls.length,0);assert.equal(f.requests.length,0)
 })
})
test('recovery CDP producer retains original registry and publication errors',async t=>{
 const {browserCDPProbeCommand}=await import('./runtime-env/tunnel-lifecycle.mjs'),f=await cdpCommandFixture(t),original=new Error('private original CDP check failure'),registry=f.resources.manager.registry
 f.resources.manager.registry=async()=>{throw original};await assert.rejects(browserCDPProbeCommand(f.resources,f.d),error=>error===original)
 f.resources.manager.registry=registry;f.resources.published=async()=>{throw original};await assert.rejects(browserCDPProbeCommand(f.resources,f.d),error=>error===original)
 assert.equal(f.requests.length,0)
})

test('lifecycle binds the first provider response and actual document to each explicit login',async()=>{
 const {observeTunnelPage}=await import('./runtime-env/tunnel-attribution.mjs')
 const {verifyLifecycleLogin}=await import('./runtime-env/tunnel-integration.mjs')
 const {EventEmitter}=await import('node:events')
 const origin='https://control.tunnel.test',provider='/api/starter/auth/providers',error=Error('private secret')
 for(const fault of ['none','script','provider','stale','stored','login']){
  const page=new EventEmitter(),records=[]
  const request=(path,type='xhr')=>({failure:()=>null,url:()=>origin+path+'?private',resourceType:()=>type,method:()=> 'GET'})
  const respond=(path,status,type)=>page.emit('response',{request:()=>request(path,type),status:()=>status})
  page.url=()=> 'about:blank'
  page.evaluate=async(fn,expected)=>{assert.equal(expected.buildId,'current');assert.equal(expected.origin,origin);return fault!=='stale'}
  let calls=0
  const h={page,context:{cookies:async()=>fault==='stored'?[{value:'private'}]:[]},c:{origins:{control:origin}},d:{build:{buildId:'current'}},login:async()=>{
   calls++
   respond('/#/',200,'document')
   if(fault==='script')page.emit('requestfailed',request('/private.js','script'))
   if(fault==='provider')respond(provider,503)
   respond(provider,200)
   if(fault==='login')throw error
  }}
  h.controllerObserver=observeTunnelPage(page,origin)
  const operation=verifyLifecycleLogin(h,records)
  if(fault==='none')await operation
  else await assert.rejects(operation,e=>fault==='login'?e===error:true)
  assert.equal(calls,fault==='stored'?0:1)
  assert.equal(records.length,1)
  assert.equal(records[0].passed,fault==='none')
  if(fault==='provider')assert.equal(records[0].provider,503)
  assert.doesNotMatch(JSON.stringify(records),/private|secret|https:/)
  h.controllerObserver.close()
  assert.deepEqual(page.eventNames(),[])
 }
})
