import {platform,fixtureBytes,arch,foreign} from './tests/release-fixture.mjs'
import './release-evidence.test.mjs'
import {sessionCookieName,secureCookiePrefix} from './runtime-env/identity-contract.mjs'
import {retiredContract} from './retired-identity-contract.mjs'
import { test } from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { createServer } from 'node:http'
import { fileURLToPath } from 'node:url'
import { hash, run, lock, identity, stopProcess, alive, privateRoot } from './runtime-env/core.mjs'
import { snapshot, fingerprint } from './runtime-env/source.mjs'
import { selectSuites } from './runtime-env/suites.mjs'
import { Environment, loopbackRuntime } from './runtime-env/environment.mjs'

async function temp(t){const p=await fs.mkdtemp(join(tmpdir(),'starter-preview-test-'));t.after(()=>fs.rm(p,{recursive:true,force:true}));return p}
test('trusted HTTP helper accepts only explicitly expected empty 204 and rejects malformed or unexpected responses',async t=>{
 const server=createServer((request,response)=>{
  if(request.url==='/empty'){response.writeHead(204);response.end()}
  else if(request.url==='/framed-empty'){response.writeHead(204,{'Content-Length':'1'});response.end()}
  else if(request.url==='/error'){response.writeHead(503,{'Content-Type':'application/json'});response.end('{}')}
  else if(request.url==='/redirect'){response.writeHead(302,{Location:'/json'});response.end()}
  else {response.writeHead(200,{'Content-Type':'application/json'});response.end(request.url==='/json'?'{}':'invalid')}
 })
 await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve))
 t.after(()=>new Promise(resolve=>server.close(resolve)))
 const request=async(path,contract={})=>JSON.parse(await run(process.execPath,[fileURLToPath(new URL('./runtime-env/fetch-trusted.mjs',import.meta.url))],{input:JSON.stringify({url:`http://127.0.0.1:${server.address().port}${path}`,options:{},...contract})}))
 assert.deepEqual(await request('/empty',{expectedStatus:204,expectEmpty:true}),{status:204,body:null})
 assert.deepEqual(await request('/json'),{status:200,body:{}})
 await assert.rejects(request('/empty'))
 await assert.rejects(request('/empty',{expectedStatus:204}))
 await assert.rejects(request('/framed-empty',{expectedStatus:204,expectEmpty:true}))
 await assert.rejects(request('/error'))
 await assert.rejects(request('/bad'))
 await assert.rejects(request('/redirect'))
})
test('service log publication rejects current and retired external cookie names',async t=>{
 const {publishServiceLogs}=await import('./runtime-env/evidence.mjs'),root=await temp(t),runtime=join(root,'runtime'),evidence=join(root,'evidence')
 await fs.mkdir(runtime);await fs.mkdir(evidence)
 for(const name of [sessionCookieName(false),sessionCookieName(true),retiredContract().retiredCookieName,secureCookiePrefix+retiredContract().retiredCookieName]){
  await fs.writeFile(join(runtime,'service.log'),`${name}=private-cookie-value`)
  await assert.rejects(publishServiceLogs({root},evidence,[]),/redaction failed/)
  assert.deepEqual(await fs.readdir(evidence),[])
 }
 await fs.writeFile(join(runtime,'service.log'),'service ready\n')
 assert.equal((await publishServiceLogs({root,dataset:{datasetId:'test'},source:{sourceHash:'test'}},evidence,[])).length,1)
})
test('explicit suites reject unknown, empty, duplicate selections',()=>{
 for(const s of ['',',','app,','APP','app,app','unknown'])assert.throws(()=>selectSuites(s))
 assert.deepEqual(selectSuites('app,roles'),['app','roles'])
})
test('real flock excludes concurrent callers and releases after exception',async t=>{
 const p=await temp(t);let inside
 const gate=new Promise(r=>{inside=r});let release
 const wait=new Promise(r=>{release=r})
 const held=lock(join(p,'lock'),async()=>{inside();await wait})
 await gate;await assert.rejects(lock(join(p,'lock'),()=>assert.fail('entered held lock')))
 release();await held
 await assert.rejects(lock(join(p,'lock'),()=>{throw new Error('fail')}))
 assert.equal(await lock(join(p,'lock'),()=>7),7)
})
test('PID identity never signals foreign start identity; real child stops',async t=>{
 const child=spawn(process.execPath,['-e','setInterval(()=>{},1000)'],{stdio:'ignore'});await once(child,'spawn')
 t.after(()=>{if(child.exitCode===null)child.kill()})
 const id=await identity(child.pid)
 await assert.rejects(stopProcess({...id,start:'invalid'}));assert.equal(await alive(id),true)
 await assert.rejects(stopProcess({...id,boot:'foreign-boot-id'}));assert.equal(await alive(id),true)
 await stopProcess(id);assert.equal(await alive(id),false)
})
test('snapshot includes dirty/new files, excludes ignored/secrets, refuses symlinks, does not touch source',async t=>{
 const p=await temp(t), repo=join(p,'repo');await fs.mkdir(repo)
 for(const args of [['init','-q'],['config','user.email','preview@example.invalid'],['config','user.name','Preview']])await run('git',args,{cwd:repo})
 await fs.writeFile(join(repo,'tracked'),'base');await fs.writeFile(join(repo,'.gitignore'),'ignored\n')
 await run('git',['add','.'],{cwd:repo});await run('git',['commit','-qm','base'],{cwd:repo})
 await fs.writeFile(join(repo,'tracked'),'dirty');await fs.writeFile(join(repo,'new'),'new');await fs.writeFile(join(repo,'ignored'),'ignored');await fs.writeFile(join(repo,'.env.local'),'secret')
 const before=await fingerprint(repo), s=await snapshot(repo,join(p,'snapshot'))
 assert.equal(s.dirty,true);assert.deepEqual(s.files.map(f=>f.path),['.gitignore','new','tracked']);assert.equal((await fingerprint(repo)).sourceHash,before.sourceHash)
 await assert.rejects(snapshot(repo,join(p,'clean'),{clean:true}))
 await fs.symlink('/etc/passwd',join(repo,'escape'));await assert.rejects(snapshot(repo,join(p,'escaped')))
})
test('private root refuses symlink and world readable directory',async t=>{
 const p=await temp(t),open=join(p,'open');await fs.mkdir(open,{mode:0o755});await fs.chmod(open,0o755);await assert.rejects(privateRoot(open));await fs.symlink(p,join(p,'link'));await assert.rejects(privateRoot(join(p,'link')))
})
test('recovery Dataset selects fixed PG17 while ordinary fixtures retain PG16',async()=>{
 const {datasetFixtureProfile}=await import('./runtime-env/dataset.mjs')
 for(const mode of ['test','preview'])assert.deepEqual(datasetFixtureProfile(mode,'none'),{imageKey:'postgres16',purpose:'baseline-dataset',seed:false})
 assert.deepEqual(datasetFixtureProfile('test','roles-basic'),{imageKey:'postgres16',purpose:'baseline-dataset',seed:true})
 assert.deepEqual(datasetFixtureProfile('test','tunnel-restore'),{imageKey:'postgres',purpose:'tunnel-restore-dataset',seed:false})
 for(const [mode,fixture] of [['preview','tunnel-restore'],['test','postgres:latest'],['test','unknown']])assert.throws(()=>datasetFixtureProfile(mode,fixture),/unknown explicit fixture/)
})
test('recovery fixture refuses nonisolated allocations and application start before side effects',async t=>{
 const p=await temp(t),root=join(p,'never-created'),env=new Environment(root)
 const valid={mode:'test',fixture:'tunnel-restore',prepareOnly:true,build:{verified:true}}
 for(const extra of [{mode:'preview'},{prepareOnly:false},{build:null},{targetKind:'tunnel-topology'},{reuseDataset:{}},{restoreBackup:{}}])await assert.rejects(env.up({...valid,...extra}),/isolated prepare-only/)
 await assert.rejects(env.up({...valid,tls:true}),/preview TLS mode was removed/)
 await assert.rejects(env.start({fixture:'tunnel-restore'},{}),/Dataset-only/)
 assert.equal(await fs.stat(root).then(()=>true,()=>false),false)
})
test('main checkout and unknown slots are rejected without starting a process',async t=>{
 const p=await temp(t),repo=join(p,'repo'),root=join(p,'registry');await fs.mkdir(repo)
 await run('git',['init','-q'],{cwd:repo});await fs.mkdir(root,{mode:0o700});const env=new Environment(root)
 await assert.rejects(env.up({worktree:repo,fixture:'none'}),/main checkout/)
 assert.deepEqual(await env.status(),[])
})

test('oracle browser diagnostics require an exact private owned run; external, reused, unsafe and symlink outputs refuse without repair',async t=>{
 const {ownedOracleEvidence,validatePrivateEvidence}=await import('./runtime-env/oracle-evidence.mjs'),{write,uuid}=await import('./runtime-env/core.mjs'),root=await temp(t),directory=join(root,'oracles','fresh-runtime-'+uuid()),evidence=join(directory,'browser'),personas=join(directory,'personas.json'),d={runId:uuid()}
 await fs.mkdir(directory,{recursive:true,mode:0o700});await write(join(directory,'oracle.json'),{format:'starter-oracle/v1',directory,runId:d.runId});await write(personas,{password:'private-fixture'})
 await assert.rejects(ownedOracleEvidence({root},d,join(root,'external/browser'),personas),/external paths refused/)
 await assert.rejects(ownedOracleEvidence({root},{runId:uuid()},evidence,personas),/run identity mismatch/)
 await assert.rejects(ownedOracleEvidence({root},d,evidence,join(root,'foreign-personas.json')),/personas required/)
 await fs.chmod(directory,0o755);await assert.rejects(ownedOracleEvidence({root},d,evidence,personas),/unsafe oracle parent/);assert.equal((await fs.stat(directory)).mode&0o777,0o755);await fs.chmod(directory,0o700)
 await fs.symlink(root,evidence);await assert.rejects(ownedOracleEvidence({root},d,evidence,personas));await fs.unlink(evidence)
 await ownedOracleEvidence({root},d,evidence,personas);await assert.rejects(ownedOracleEvidence({root},d,evidence,personas),/EEXIST/)
 await write(join(evidence,'raw-result.json'),{actual:'diagnostic'});await validatePrivateEvidence(evidence)
 await fs.chmod(join(evidence,'raw-result.json'),0o644);await assert.rejects(validatePrivateEvidence(evidence),/unsafe oracle evidence file/);assert.equal((await fs.stat(join(evidence,'raw-result.json'))).mode&0o777,0o644)
})

test('existing owned command host creates private files without changing parent umask',async t=>{
 const p=await temp(t),before=process.umask()
 await run('bash',['-c','mkdir "$1/child"; printf diagnostic > "$1/child/raw.log"','owned',p],{privateFiles:true})
 assert.equal(process.umask(),before);assert.equal((await fs.stat(join(p,'child'))).mode&0o777,0o700);assert.equal((await fs.stat(join(p,'child/raw.log'))).mode&0o777,0o600)
 await assert.rejects(run(process.execPath,['-e','process.exit(0)'],{privateFiles:true}),/existing owned command host/)
})

test('fresh oracle creates owned diagnostics and mirrors only structured summaries under002/022/077; unsafe mirrors remain unchanged',async t=>{
 const p=await temp(t),script=`import os,sys,json,pathlib,stat
sys.path.insert(0,str(pathlib.Path.cwd()/'scripts'))
from starter_environment import Environment
root=pathlib.Path(sys.argv[1])
for mask in [0o002,0o022,0o077]:
 os.umask(mask);home=root/str(mask);home.mkdir(mode=0o700);os.environ['STARTER_PREVIEW_HOME']=str(home)
 manager=Environment.owned('fresh-runtime');evidence=manager.directory/'browser';evidence.mkdir(mode=0o700)
 for name in ['result.json','raw-result.json','trace.zip']:
  with os.fdopen(os.open(evidence/name,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600),'w') as f:f.write('{}')
 with os.fdopen(os.open(manager.directory/'cleanup-result.json',os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600),'w') as f:f.write('{}')
 out=home/'external';out.mkdir(mode=0o700);manager.publish_summaries(out/'runtime-lifecycle')
 assert sorted(str(p.relative_to(out)) for p in out.rglob('*') if p.is_file())==['runtime-lifecycle/browser/result.json','runtime-lifecycle/cleanup-result.json']
 assert (manager.directory/'oracle.json').stat().st_mode&0o777==0o600
 try:manager.publish_summaries(out/'runtime-lifecycle');raise AssertionError('overwrote existing result')
 except RuntimeError:pass
 unsafe=home/'unsafe';unsafe.mkdir(mode=0o755);unsafe.chmod(0o755)
 try:manager.publish_summaries(unsafe/'escape');raise AssertionError('used unsafe parent')
 except RuntimeError:pass
 assert unsafe.stat().st_mode&0o777==0o755 and not (unsafe/'escape').exists()
 link=out/'link';link.symlink_to(home,target_is_directory=True)
 try:manager.publish_summaries(link);raise AssertionError('used symlink')
 except RuntimeError:pass
 assert not (home/'cleanup-result.json').exists()
`
 await run('python3',['-c',script,p],{env:{...process.env,PYTHONDONTWRITEBYTECODE:'1'}})
})

test('a delivery replica shares the Dataset but serves its own exact console Host',()=>{
 const allocation=(instanceId,slot)=>({instanceId,slot,origins:{local:'http://127.0.0.1:'+slot}})
 const shared={STARTER_DATABASE_DSN:'shared-test-dataset',STARTER_LOOPBACK_TEST:'1'}
 const primary=Object.freeze(loopbackRuntime(allocation('primary',31601),shared))
 const replica=loopbackRuntime(allocation('replica',31602),primary)
 assert.deepEqual(replica,{...shared,STARTER_LISTEN:'127.0.0.1:31602',STARTER_PUBLIC_URL:'http://127.0.0.1:31602',STARTER_PREVIEW_INSTANCE:'replica'})
 assert.equal(primary.STARTER_PUBLIC_URL,'http://127.0.0.1:31601')
 assert.throws(()=>loopbackRuntime({...allocation('replica',31602),origins:{local:primary.STARTER_PUBLIC_URL}},primary),/allocated slot/)
})

test('linked allocation rejects unknown/full/occupied slots before build and preserves listener',async t=>{
 const {createServer}=await import('node:net')
 const p=await temp(t),repo=join(p,'repo'),linked=join(p,'linked'),root=join(p,'registry');await fs.mkdir(repo)
 for(const args of [['init','-q'],['config','user.email','preview@example.invalid'],['config','user.name','Preview']])await run('git',args,{cwd:repo})
 await fs.writeFile(join(repo,'source'),'x');await run('git',['add','.'],{cwd:repo});await run('git',['commit','-qm','base'],{cwd:repo});await run('git',['worktree','add','--detach',linked],{cwd:repo})
 const listener=createServer(s=>s.end());await new Promise(r=>listener.listen(0,'127.0.0.1',r));t.after(()=>new Promise(r=>listener.close(r)))
 await fs.mkdir(root,{mode:0o700});const port=listener.address().port, env=new Environment(root);await env.init()
 const file=join(root,'registry.json'),registry=JSON.parse(await fs.readFile(file));registry.slots=[port];await fs.writeFile(file,JSON.stringify(registry))
 await assert.rejects(env.up({worktree:linked,fixture:'none',slot:port+1}),/unknown or full/)
 await assert.rejects(env.up({worktree:linked,fixture:'none',slot:port}),/occupied port/)
 registry.instances.push({instanceId:'11111111-1111-1111-1111-111111111111',allocationId:'22222222-2222-2222-2222-222222222222',worktree:'other',slot:port});await fs.writeFile(file,JSON.stringify(registry))
 await assert.rejects(env.up({worktree:linked,fixture:'none'}),/unknown or full/)
 assert.equal(listener.listening,true)
})
test('strict probe rejects wrong-slot, stale build, placeholder HTML and missing/altered JS despite HTTP200',async t=>{
 const {createServer}=await import('node:http'),{probe}=await import('./runtime-env/probe.mjs')
 const p=await temp(t),buildId='11111111-1111-1111-1111-111111111111',instanceId='22222222-2222-2222-2222-222222222222'
 const html=`<html><head><meta name="starter-build" content="${buildId}"></head><body><script src="/app.js"></script></body></html>`,js=`/* starter-build:${buildId} */ actualVueEntry()`
 await fs.mkdir(join(p,'release'));const assetBytes=JSON.stringify({'index.html':hash(html),'app.js':hash(js)});await fs.writeFile(join(p,'release/assets.json'),assetBytes)
 const build={buildId,directory:p,source:{sourceHash:hash('source'),commit:'a'.repeat(40)},manifest:{files:{'assets.json':hash(assetBytes)}}}
 let variant='ok'
 const server=createServer((req,res)=>{
  if(req.url==='/__starter/preview'){res.setHeader('content-type','application/json');res.end(JSON.stringify({instanceId:variant==='slot'?'foreign':instanceId,buildId:variant==='stale'?'stale':buildId,sourceHash:build.source.sourceHash,revision:build.source.commit,assetManifestHash:build.manifest.files['assets.json']}))}
  else if(req.url==='/'){res.setHeader('content-type','text/html');res.end(variant==='html'?'placeholder':html)}
  else if(req.url==='/app.js'){res.setHeader('content-type',variant==='missing'?'text/html':'text/javascript');res.end(variant==='js'?'other':js)}
  else{res.setHeader('content-type','application/json');res.end('{}')}
 });await new Promise(r=>server.listen(0,'127.0.0.1',r));t.after(()=>new Promise(r=>server.close(r)))
 const origin=`http://127.0.0.1:${server.address().port}`
 assert.equal(await probe(origin,{instanceId},build),'ready')
 for(variant of ['slot','stale','html','missing','js'])await assert.rejects(probe(origin,{instanceId},build))
})

test('environment identity has no owner/IdP secrets; control material stays in0700/0600 private state',async t=>{
 const {saveState}=await import('./runtime-env/state.mjs'),p=await temp(t)
 const d={format:'starter-environment/v1',root:p,state:'preparing',instanceId:'11111111-1111-1111-1111-111111111111',dataset:{datasetId:'22222222-2222-2222-2222-222222222222',passwords:{owner:'private-owner-marker'},ownerDSN:'postgres://owner:private-owner-marker@127.0.0.1/business',appDSN:'postgres://app:private-app-marker@127.0.0.1/business'},idp:{realmId:'realm-id',adminPassword:'private-admin-marker',clientSecret:'private-client-marker',password:'private-user-marker'}}
 await saveState(d)
 const publicBytes=await fs.readFile(join(p,'environment.json'),'utf8')
 for(const secret of ['private-owner-marker','private-app-marker','private-admin-marker','private-client-marker','private-user-marker'])assert.equal(publicBytes.includes(secret),false)
 assert.equal((await fs.stat(join(p,'private'))).mode&0o777,0o700)
 assert.equal((await fs.stat(join(p,'private/control.json'))).mode&0o777,0o600)
 assert.ok((await fs.readFile(join(p,'private/control.json'),'utf8')).includes('private-owner-marker'))
})
test('case selection escapes metacharacters and cannot replace a discovered case with another',async()=>{
 const {escapeCaseTitle,requireCaseIdentity}=await import('./runtime-env/results.mjs')
 const title='field [zero].create (reader)+ $scope?'
 const matcher=new RegExp('^'+escapeCaseTitle(title)+'$')
 assert.equal(matcher.test(title),true);assert.equal(matcher.test('field zeroXcreate reader scope'),false)
 assert.throws(()=>requireCaseIdentity([{caseId:'wrong'}],['expected']))
 requireCaseIdentity([{caseId:'expected'}],['expected'])
})
test('invalid/conflicting CLI selection creates no registry or resources',async t=>{
 const {spawnSync}=await import('node:child_process'),p=await temp(t),state=join(p,'never-created')
 for(const [suite,extra] of [['unknown',{}],['app',{STARTER_E2E_SUITE:'roles'}],['app',{STARTER_E2E_ROLES:'1'}]]){
  const result=spawnSync(process.execPath,['scripts/test-e2e.mjs','--suite',suite,'--source','a'.repeat(40)],{env:{PATH:process.env.PATH,HOME:process.env.HOME,STARTER_PREVIEW_HOME:state,...extra},encoding:'utf8'})
  assert.equal(result.status,1);assert.equal(JSON.parse(result.stderr).status,'environment-failed')
 }
 assert.equal(await fs.stat(state).then(()=>true,()=>false),false)
})
test('service log secret detection treats key names as words, not the public Keycloak issuer/name',async()=>{
 const {secretValues}=await import('./runtime-env/evidence.mjs')
 const values=secretValues({STARTER_E2E_KEYCLOAK_ISSUER:'http://127.0.0.1:33333/realms/public-id',STARTER_E2E_KEYCLOAK_ADMIN_USERNAME:'public-test-admin',STARTER_E2E_KEYCLOAK_ADMIN_PASSWORD:'private-password-value',STARTER_E2E_OIDC_KEY:'private-session-key-value'})
 assert.deepEqual(values,['private-password-value','private-session-key-value'])
})

test('snapshot preserves recorded source modes under private umask077',async t=>{
 const p=await temp(t),repo=join(p,'repo');await fs.mkdir(repo)
 for(const args of [['init','-q'],['config','user.email','preview@example.invalid'],['config','user.name','Preview']])await run('git',args,{cwd:repo})
 await fs.writeFile(join(repo,'source'),'content');await fs.chmod(join(repo,'source'),0o644);await run('git',['add','.'],{cwd:repo});await run('git',['commit','-qm','base'],{cwd:repo})
 const old=process.umask(0o077);try{const source=await snapshot(repo,join(p,'snapshot'));assert.equal((await fs.stat(join(p,'snapshot/source'))).mode&0o777,source.files[0].mode)}finally{process.umask(old)}
})

test('source validation remains active with Python optimization and emits no shell',async t=>{
 const p=await temp(t),file=join(p,'source.json');await fs.writeFile(file,JSON.stringify({format:'starter-source/v1',commit:'invalid;echo payload',sourceHash:'a'.repeat(64),sourceDateEpoch:1,files:[]}))
 await assert.rejects(run('python3',['scripts/runtime-env/validate-source.py',file],{env:{...process.env,PYTHONOPTIMIZE:'1'}}),error=>String(error.cause).includes('source identity'))
})

test('exact Docker absence never swallows daemon, permission, network or different-selector errors',async()=>{
 const {absentInspect}=await import('./runtime-env/containers.mjs'),selector='starter-browser-allocated-id',error=cause=>({exitCode:1,stdout:Buffer.from('[]\n'),cause})
 assert.equal(absentInspect(error('error: no such object: '+selector),selector),true)
 assert.equal(absentInspect(error('Error response from daemon: No such container: '+selector),selector),true)
 for(const cause of ['ERROR: NO SUCH OBJECT: '+selector.toUpperCase(),'error: no such object: other','permission denied','network failed: no such object: '+selector,'error: no such object: '+selector+'\ndaemon disconnected'])assert.equal(absentInspect(error(cause),selector),false)
 assert.equal(absentInspect({...error('error: no such object: '+selector),stdout:Buffer.from('network partial response')},selector),false)
})

test('cold fixed official PostgreSQL image accepts only its exact Docker familiar-name absence',async()=>{
 const {fixtureImageMissing}=await import('./runtime-env/tunnel-images.mjs')
 const pin=arch==='arm64'?'a4230815d0ed0963b4273796bd1b271c1c73db36f846c5f29d97fef63eba811e':'9d4105e2fcb1308961d4ee01f0ebc14fdd0497b11243982a4a0935fdb1a8f8dc',reference='docker.io/library/postgres@sha256:'+pin
 const error=cause=>({exitCode:1,stdout:Buffer.from('[]\n'),cause})
 const absent='Error response from daemon: No such image: postgres@sha256:'+pin
 assert.equal(fixtureImageMissing(error(absent),reference),true)
 assert.equal(fixtureImageMissing(error('Error response from daemon: No such image: '+reference),reference),true)
 for(const cause of [absent+'0',absent+'\ndaemon disconnected',absent.replace(pin,'0'.repeat(64)),'permission denied','network failure: '+absent])assert.equal(fixtureImageMissing(error(cause),reference),false)
 assert.equal(fixtureImageMissing({...error(absent),stdout:Buffer.from('null')},reference),false)
 assert.equal(fixtureImageMissing({...error(absent),exitCode:125},reference),false)
 assert.equal(fixtureImageMissing(error(absent),'quay.io/keycloak/keycloak@sha256:'+pin),false)
 assert.equal(fixtureImageMissing(error(absent),'docker.io/library/postgres@sha256:'+'0'.repeat(64)),false)
})

test('private case checkout reproduces artifact modes without changing the secret umask',async t=>{
 const {checkoutSource}=await import('./runtime-env/source.mjs'),p=await temp(t),repo=join(p,'repo');await fs.mkdir(repo)
 for(const args of [['init','-q'],['config','user.email','preview@example.invalid'],['config','user.name','Preview']])await run('git',args,{cwd:repo})
 await fs.writeFile(join(repo,'source'),'content');await fs.chmod(join(repo,'source'),0o600);await run('git',['add','.'],{cwd:repo});await run('git',['commit','-qm','base'],{cwd:repo})
 const commit=(await run('git',['rev-parse','HEAD'],{cwd:repo})).toString().trim(),source={commit,dirty:false,...await fingerprint(repo)},worktree=join(p,'cases'),old=process.umask(0o077)
 try{await checkoutSource(repo,worktree,commit,source);assert.equal(process.umask(),0o077);assert.equal((await fingerprint(worktree)).sourceHash,source.sourceHash);assert.equal((await fs.stat(worktree)).mode&0o777,0o700)}finally{process.umask(old)}
})
test('module suite is discovered only from exact committed ordinary module files',async t=>{
 const {moduleSuite}=await import('./runtime-env/suites.mjs'),p=await temp(t),repo=join(p,'repo'),directory=join(repo,'web/tests/modules/example');await fs.mkdir(directory,{recursive:true})
 for(const args of [['init','-q'],['config','user.email','preview@example.invalid'],['config','user.name','Preview']])await run('git',args,{cwd:repo})
 const suite=join(directory,'suite.json');await fs.writeFile(suite,JSON.stringify({format:'starter-module-suite/v1',module:'example',files:['example.spec.js']}));await fs.writeFile(join(directory,'fixture.json'),'{}');await fs.writeFile(join(directory,'example.spec.js'),'// module-owned case')
 await run('git',['add','.'],{cwd:repo});await run('git',['commit','-qm','module'],{cwd:repo});const sha=(await run('git',['rev-parse','HEAD'],{cwd:repo})).toString().trim()
 assert.deepEqual((await moduleSuite(repo,sha,'module:example')).files,['modules/example/example.spec.js'])
 await assert.rejects(moduleSuite(repo,sha,'module:missing'),/unknown module suite/)
 await fs.writeFile(suite,JSON.stringify({format:'starter-module-suite/v1',module:'example',files:['../../foreign.spec.js']}));await run('git',['add','.'],{cwd:repo});await run('git',['commit','-qm','invalid fixture'],{cwd:repo})
 await assert.rejects(moduleSuite(repo,(await run('git',['rev-parse','HEAD'],{cwd:repo})).toString().trim(),'module:example'),/invalid finite module/)
})
test('Dataset secrets can be removed without deleting retained diagnostics',async t=>{
 const {saveDataset,datasetPrivate}=await import('./runtime-env/state.mjs'),p=await temp(t),d={path:p,privatePath:join(p,'private'),passwords:{owner:'owner-private-marker'},ownerDSN:'postgres://owner:owner-private-marker@localhost/business',appDSN:'postgres://app:app-private-marker@localhost/business',idp:{adminPassword:'admin-private-marker',clientSecret:'client-private-marker'}}
 await saveDataset(d);const publicBytes=await fs.readFile(join(p,'dataset.json'),'utf8');for(const marker of ['owner-private-marker','app-private-marker','admin-private-marker','client-private-marker'])assert.equal(publicBytes.includes(marker),false)
 assert.equal((await fs.stat(datasetPrivate(d))).mode&0o777,0o600);await fs.mkdir(join(p,'runtime'),{mode:0o700});await fs.writeFile(join(p,'runtime/postgres.log'),'diagnostic bytes',{mode:0o600});await fs.rm(d.privatePath,{recursive:true})
 assert.equal(await fs.readFile(join(p,'runtime/postgres.log'),'utf8'),'diagnostic bytes');assert.throws(()=>datasetPrivate({...d,privatePath:join(p,'foreign')}),/directory identity/)
})

test('build retention preserves current/previous/shared references and failed evidence, collects only old payload',async t=>{
 const {collectBuilds}=await import('./runtime-env/retention.mjs'),{write}=await import('./runtime-env/core.mjs'),root=await temp(t),manager={root},d={root:join(root,'instance'),instanceId:'test-instance',allocationId:'test-allocation',managerId:'test-manager'}
 const ids=Array.from({length:5},(_,n)=>'00000000-0000-0000-0000-'+String(n+1).padStart(12,'0')),now=Date.now()
 d.build={buildId:ids[0]};d.previousBuild={buildId:ids[1]}
 for(const [index,id]of ids.entries()){
  const path=join(d.root,'builds',id);await fs.mkdir(join(path,'source'),{recursive:true,mode:0o700});await fs.mkdir(join(path,'release'),{mode:0o700});await fs.writeFile(join(path,'source/file'),'source bytes');await fs.writeFile(join(path,'release/starterd'),'artifact bytes');await write(join(path,'state.json'),{buildId:id,state:index===3?'building':'built',source:{sourceHash:hash('source bytes')}})
  await fs.writeFile(join(path,'original.log'),'original failed diagnostic',{mode:0o600})
  if(index===3)await write(join(path,'failure-00000000-0000-0000-0000-000000000006.json'),{state:'failed'})
 }
 const shared={pendingBuild:{buildId:ids[2]}},plan=await collectBuilds(manager,d,[d,shared],{now});assert.deepEqual(plan.map(x=>x.buildId),[ids[4]])
 const path=join(d.root,'builds',ids[3]);for(const file of ['state.json','failure-00000000-0000-0000-0000-000000000006.json'])await fs.utimes(join(path,file),(now-8*86400000)/1000,(now-8*86400000)/1000)
 const collected=await collectBuilds(manager,d,[d,shared],{dryRun:false,now});assert.deepEqual(collected.map(x=>x.buildId).sort(),[ids[3],ids[4]].sort())
 assert.equal(await fs.readFile(join(path,'original.log'),'utf8'),'original failed diagnostic');assert.equal((await fs.stat(join(path,'state.json'))).isFile(),true);await assert.rejects(fs.stat(join(path,'release')))
 for(const id of ids.slice(0,3))assert.equal((await fs.stat(join(d.root,'builds',id,'release/starterd'))).isFile(),true)
 assert.deepEqual(await collectBuilds(manager,d,[d,shared],{dryRun:false,now}),[])
})

test('runtime rejection retention starts at failure time and every live/reference kind wins over expiry',async t=>{
 const {collectBuilds}=await import('./runtime-env/retention.mjs'),{recordRuntimeFailure}=await import('./runtime-env/runtime-failure.mjs'),{write,uuid}=await import('./runtime-env/core.mjs')
 const root=await temp(t),id=uuid(),d={root:join(root,'instance'),managerId:uuid(),instanceId:uuid(),allocationId:uuid()},manager={root,save:async()=>{}},directory=join(d.root,'builds',id)
 const source={sourceHash:hash('source'),commit:'a'.repeat(40)},b={buildId:id,source,artifactSHA256:hash('artifact')},now=Date.now(),failedAt=new Date(now).toISOString()
 for(const name of ['source','release'])await fs.mkdir(join(directory,name),{recursive:true,mode:0o700})
 await write(join(directory,'state.json'),{...b,state:'built'});await fs.utimes(join(directory,'state.json'),(now-30*86400000)/1000,(now-30*86400000)/1000)
 const event=await recordRuntimeFailure(manager,d,b,{phase:'runtime-exit',failedAt,error:new Error('late failure')})
 assert.deepEqual(await collectBuilds(manager,d,[d],{now}),[])
 const future=now+8*86400000
 for(const ref of [{build:b},{previousBuild:b},{pendingBuild:b},{activeBuildId:id},{artifactContainer:b},{resetJournal:{oldBuild:b}}])assert.deepEqual(await collectBuilds(manager,d,[d,ref],{now:future}),[])
 const plan=await collectBuilds(manager,d,[d],{now:future});assert.equal(plan[0].latestFailureAt,failedAt)
 await collectBuilds(manager,d,[d],{dryRun:false,now:future});await assert.rejects(fs.stat(join(directory,'release')))
 assert.equal(hash(await fs.readFile(event.rawLog)),event.rawSHA256)
 // Unknown provenance cannot authorize deletion even after the retention interval.
 const journal=d.runtimeFailures[0].file,invalid=JSON.parse(await fs.readFile(journal));invalid.allocationId=uuid();await write(journal,invalid)
 await assert.rejects(collectBuilds(manager,d,[d],{now:future}),/identity\/time mismatch/)
})

test('actual fresh unknown-status title is fault-injected in serialized post-run results; project provenance remains separate',async()=>{
 const {caseResults,requireCompleteResult}=await import('./runtime-env/results.mjs')
 const source=await fs.readFile('web/tests/fresh-application.spec.js','utf8'),config=await fs.readFile('web/playwright.application.config.js','utf8')
 assert.ok(config.includes("testMatch: '**/fresh-application.spec.js'"))
 const titles=[...source.matchAll(/^test\('([^']+)'/gm)].map(match=>match[1]);assert.equal(titles.length,4)
 const injected=titles.find(title=>title.includes('identifiable unknown status'));assert.ok(injected)
 assert.ok(source.includes('route.fetch()'));assert.ok(source.includes('route.fulfill({ response, json: body })'))
 const raw={specs:titles.map((title,n)=>({title,file:'fresh-application.spec.js',tests:[{testId:'case-'+n,status:'expected',results:[{retry:0,status:'passed',duration:1}]}]})),stats:{unexpected:0,skipped:0}}
 const rows=caseResults(raw,'downstream'),report=JSON.parse(JSON.stringify({cases:rows}))
 assert.equal(report.cases.find(row=>row.title===injected).networkMode,'fault-injected-live')
 assert.equal(report.cases.filter(row=>row.networkMode==='live').length,3)
 assert.equal(requireCompleteResult(raw,4).find(row=>row.title===injected).networkMode,'fault-injected-live')
 for(const projectName of ['frontend-integration','presentation','app','oidc']){
  const actual={specs:[{title:injected,tests:[{projectName,results:[]}]}]}
  const [row]=caseResults(actual,'wrong-fallback');assert.equal(row.project,projectName)
  assert.equal(row.networkMode,['frontend-integration','presentation'].includes(projectName)?'mocked':'fault-injected-live')
 }
})

test('manager GC includes completed tombstones and retains incomplete retirement diagnostics',async t=>{
 const {write,uuid}=await import('./runtime-env/core.mjs'),root=await temp(t),env=new Environment(root);await env.init()
 const registry=await env.registry(),ids=[uuid(),uuid()],builds=[uuid(),uuid()]
 for(const [index,instanceId]of ids.entries()){
  const allocationId=uuid(),directory=join(root,'instances',instanceId),build=join(directory,'builds',builds[index])
  registry.instances.push({instanceId,allocationId,worktree:root,destroyed:new Date().toISOString()})
  await write(join(directory,'environment.json'),{root:directory,managerId:registry.managerId,instanceId,allocationId,state:'destroyed',destroyed:new Date().toISOString(),cleanupJournal:{stage:index===0?'resources-removed':'stopping'}})
  await fs.mkdir(join(build,'release'),{recursive:true,mode:0o700});await fs.writeFile(join(build,'release/starterd'),'payload');await write(join(build,'state.json'),{buildId:builds[index],state:'built'});await fs.writeFile(join(build,'original.log'),'retained raw diagnostic')
 }
 await write(join(root,'registry.json'),registry)
 assert.deepEqual((await env.gc({dryRun:true})).map(row=>row.buildId),[builds[0]])
 await env.gc({dryRun:false});await assert.rejects(fs.stat(join(root,'instances',ids[0],'builds',builds[0],'release')))
 assert.equal(await fs.readFile(join(root,'instances',ids[0],'builds',builds[0],'original.log'),'utf8'),'retained raw diagnostic')
 assert.equal(await fs.readFile(join(root,'instances',ids[1],'builds',builds[1],'release/starterd'),'utf8'),'payload')
})

test('owned process identity survives shell exec and stops its real listener group',async t=>{
 const {startProcess,waitReady}=await import('./runtime-env/process.mjs'),{createServer}=await import('node:net'),p=await temp(t),probe=createServer()
 await new Promise(r=>probe.listen(0,'127.0.0.1',r));const port=probe.address().port;await new Promise(r=>probe.close(r))
 const file=join(p,'listener.mjs');await fs.writeFile(file,`import {createServer} from 'node:net';createServer(s=>s.end()).listen(${port},'127.0.0.1')`)
 const owned=await startProcess('bash',['-c','exec "$1" "$2"','owned',process.execPath,file],{env:process.env,cwd:p,log:join(p,'raw.log')});t.after(async()=>{if(await alive(owned))await stopProcess(owned)})
 await waitReady(owned,async()=>{const net=await import('node:net');await new Promise((yes,no)=>{const c=net.connect(port,'127.0.0.1');c.once('connect',()=>{c.destroy();yes()});c.once('error',no)})})
 assert.equal(await alive(owned),true);await stopProcess(owned)
 await new Promise((yes,no)=>{probe.once('error',no);probe.listen(port,'127.0.0.1',()=>probe.close(yes))});assert.equal(await alive(owned),false)
})

test('process tree includes a real Go child created by a different OS thread',async t=>{
 const {startProcess,processChildren}=await import('./runtime-env/process.mjs'),p=await temp(t),source=join(p,'thread-child.go'),marker=join(p,'child.pid')
 await fs.writeFile(source,`package main\nimport("runtime";"os/exec";"os";"strconv")\nfunc main(){runtime.LockOSThread();go func(){runtime.LockOSThread();c:=exec.Command("sleep","60");if c.Start()!=nil{os.Exit(2)};os.WriteFile(os.Args[1],[]byte(strconv.Itoa(c.Process.Pid)),0600);c.Wait()}();select{}}\n`)
 const root=await startProcess('go',['run',source,marker],{env:process.env,cwd:join(process.cwd(),'server'),log:join(p,'thread.log')});t.after(async()=>{if(await alive(root))await stopProcess(root)})
 let child
 for(let n=0;n<600;n++){if(await fs.stat(marker).then(()=>true,()=>false)){child=Number(await fs.readFile(marker,'utf8'));break}assert.equal(await alive(root),true);await new Promise(r=>setTimeout(r,50))}
 assert.ok(child,'real Go child PID required');const all=[];const visit=async pid=>{for(const id of await processChildren(pid)){all.push(id);await visit(id)}};await visit(root.pid);assert.ok(all.includes(child));const actual=await identity(child);assert.equal(actual.group,root.group);assert.equal(actual.session,root.session)
 await stopProcess(root);assert.equal(await alive(actual),false)
})

test('a real concurrent source edit after copy begins rejects the entire snapshot',async t=>{
 const p=await temp(t),repo=join(p,'repo'),destination=join(p,'snapshot');await fs.mkdir(repo)
 for(const args of [['init','-q'],['config','user.email','preview@example.invalid'],['config','user.name','Preview']])await run('git',args,{cwd:repo})
 await fs.writeFile(join(repo,'a-large'),Buffer.alloc(64*1024**2));await fs.writeFile(join(repo,'z-last'),'original');await run('git',['add','.'],{cwd:repo});await run('git',['commit','-qm','base'],{cwd:repo})
 const watcher=spawn(process.execPath,['--input-type=module','-e',`import {watch,writeFileSync} from 'node:fs';const w=watch(process.argv[1],(_,name)=>{if(name==='snapshot'){writeFileSync(process.argv[2],'concurrent edit');w.close()}});process.stdout.write('ready\\n')`,p,join(repo,'z-last')],{stdio:['ignore','pipe','pipe']});t.after(()=>{if(watcher.exitCode===null)watcher.kill()});await new Promise((yes,no)=>{watcher.stdout.once('data',yes);watcher.once('error',no)})
 await assert.rejects(snapshot(repo,destination),/source changed during snapshot/)
 assert.equal(await fs.readFile(join(repo,'z-last'),'utf8'),'concurrent edit');assert.equal(await fs.stat(join(p,'source.json')).then(()=>true,()=>false),false)
})

test('artifact mode restoration refuses an extra parent path before touching outside files',async t=>{
 const {loadArtifact}=await import('./runtime-env/artifact.mjs'),{write}=await import('./runtime-env/core.mjs'),p=await temp(t),release=join(p,'release'),outside=join(p,'outside');await fs.mkdir(release);await fs.writeFile(outside,'outside marker',{mode:0o600});await fs.chmod(outside,0o600)
 const source={format:'starter-source/v1',commit:'a'.repeat(40),dirty:false,sourceDateEpoch:1,files:[],sourceHash:hash('[]')},manifest={format:'starter-release/v1',...platform,revision:source.commit,sourceDateEpoch:1,buildId:'11111111-1111-1111-1111-111111111111',sourceHash:source.sourceHash,files:{},modes:{}}
 for(const name of ['starterd','starterctl','starteredge','starteredge-version.json','tunnel.json','tunnel-edge.example.json','assets.json','runtime-grants.sql','source.json','e2e-fixture.py','starter_fixture.py']){const bytes=name==='source.json'?JSON.stringify(source):fixtureBytes(name,'fixture bytes');await fs.writeFile(join(release,name),bytes);manifest.files[name]=hash(bytes);manifest.modes[name]=['starterd','starterctl','starteredge'].includes(name)?0o755:0o644}
 manifest.modes['../outside']=0o777;const path=join(release,'manifest.json');await write(path,manifest)
 await assert.rejects(loadArtifact(path,{ignoreModes:true}),/mode inventory/)
 await assert.rejects(run(process.execPath,['scripts/verify-artifact.mjs','--restore-modes',path]));assert.equal((await fs.stat(outside)).mode&0o777,0o600)
 delete manifest.modes['../outside'];await write(path,manifest)
 const binary=join(release,'starterctl')
 await fs.chmod(binary,0o600)
 for(const override of [{GOARCH:foreign},{GOOS:'darwin'},{DOCKER_DEFAULT_PLATFORM:'linux/'+foreign},{GITHUB_ACTIONS:'true',RUNNER_ARCH:arch==='arm64'?'X64':'ARM64'}]){
  await assert.rejects(run(process.execPath,['scripts/verify-artifact.mjs','--restore-modes',path],{env:{...process.env,...override}}),e=>e.exitCode===1&&String(e.cause).includes('requires native linux/'+arch))
  assert.equal((await fs.stat(binary)).mode&0o777,0o600)
 }
 await run(process.execPath,['scripts/verify-artifact.mjs','--restore-modes',path]);assert.equal((await fs.stat(join(release,'starterd'))).mode&0o777,0o755)
 await fs.symlink(release,join(p,'alias'));await assert.rejects(loadArtifact(join(p,'alias/manifest.json')),/symlink/)
})

test('all actual CI needs including release reject failure cancelled skipped and missing',async()=>{
 const {requireAllNeeds}=await import('./require-starter-gates.mjs'),workflow=await fs.readFile('.github/workflows/ci.yaml','utf8'),gate=workflow.split('\n  starter-gate:')[1],jobs=gate.match(/\n    needs: \[([^\]]+)\]/)[1].split(',').map(s=>s.trim())
 assert.equal(new Set(jobs).size,jobs.length);assert.ok(jobs.includes('release'));assert.ok(jobs.includes('tunnel'));assert.ok(gate.includes('STARTER_GATE_NEEDS: ${{ toJSON(needs) }}'));assert.ok(gate.includes('run: node scripts/require-starter-gates.mjs'))
 const declared=[...workflow.split('\njobs:\n')[1].matchAll(/^  ([a-z][a-z0-9-]*):$/gm)].map(match=>match[1]).filter(id=>id!=='starter-gate');assert.deepEqual([...jobs].sort(),declared.sort(),'gate needs must include every declared verification job')
 const {inventory}=await import('./require-starter-gates.mjs')
 const all=Object.fromEntries(jobs.map(id=>[id,{result:[...inventory.docs,...inventory.draft].includes(id)?'skipped':'success',...(id==='changes'?{outputs:{lane:'full'}}:{})}]))
 assert.deepEqual(requireAllNeeds(all,'full'),['changes',...inventory.full])
 assert.throws(()=>requireAllNeeds({...all,'draft-fast':{result:'success'}},'full'),/inactive job must be explicitly skipped/)
 for(const id of ['changes',...inventory.full])for(const result of ['failure','cancelled','skipped',undefined]){
  const invalid={...all,[id]:{result}};assert.throws(()=>requireAllNeeds(invalid,'full'))
  await assert.rejects(run(process.execPath,['scripts/require-starter-gates.mjs'],{env:{...process.env,STARTER_GATE_LANE:'full',STARTER_GATE_NEEDS:JSON.stringify(invalid)}}))
 }
 for(const id of jobs){const missing={...all};delete missing[id];assert.throws(()=>requireAllNeeds(missing,'full'))}
 assert.throws(()=>requireAllNeeds({}));assert.throws(()=>requireAllNeeds(null))
})
test('suite evidence paths round-trip without NTFS hazards or case-fold collisions',async()=>{
 const {suiteDirectory,suiteFromDirectory,suites}=await import('./runtime-env/suites.mjs'),names=[...Object.keys(suites),'module:stocktasks','module:inventory'],paths=names.map(suiteDirectory)
 assert.equal(new Set(paths.map(path=>path.toLowerCase())).size,names.length)
 for(const [index,path]of paths.entries()){assert.match(path,/^suite-[a-f0-9]+$/);assert.equal(/[<>:"/\\|?*\x00-\x1f]/.test(path),false);assert.equal(suiteFromDirectory(path),names[index])}
 for(const name of ['unknown','module:UPPER','module:stocktasks,app','','app,roles'])assert.throws(()=>suiteDirectory(name))
 for(const path of ['module:stocktasks','suite-ff','suite-6170ZZ','../suite-617070'])assert.throws(()=>suiteFromDirectory(path))
})

test('actual Python delivery producer creates private family and leaf under022/077 without repairing unsafe paths',async t=>{
 const p=await temp(t),module=join(process.cwd(),'scripts/verify-delivery.py'),python="import importlib.util,sys,json,os;os.umask(int(sys.argv[2],8));s=importlib.util.spec_from_file_location('delivery_producer',sys.argv[1]);m=importlib.util.module_from_spec(s);s.loader.exec_module(m);print(json.dumps({'directory':str(m.manager.directory),'family':str(m.ORACLES)}))"
 for(const mask of ['002','022','077']){
  const root=join(p,'state-'+mask);await fs.mkdir(root,{mode:0o700});const env={...process.env,PYTHONPATH:join(process.cwd(),'scripts'),PYTHONDONTWRITEBYTECODE:'1',STARTER_PREVIEW_HOME:root},r=JSON.parse(await run('python3',['-c',python,module,mask],{env}))
  for(const path of [r.family,r.directory])assert.equal((await fs.stat(path)).mode&0o777,0o700)
 }
 const bad=join(p,'unsafe'),family=join(bad,'oracles');await fs.mkdir(family,{recursive:true,mode:0o700});await fs.chmod(family,0o755)
 await assert.rejects(run('python3',['-c',python,module,'022'],{env:{...process.env,PYTHONPATH:join(process.cwd(),'scripts'),PYTHONDONTWRITEBYTECODE:'1',STARTER_PREVIEW_HOME:bad}}));assert.equal((await fs.stat(family)).mode&0o777,0o755)
 const outside=join(p,'outside');await fs.mkdir(outside,{mode:0o700});await fs.symlink(outside,join(p,'alias'))
 await assert.rejects(run('python3',['-c','import sys;from starter_environment import private_directory;private_directory(sys.argv[1])',join(p,'alias','new')],{env:{...process.env,PYTHONPATH:join(process.cwd(),'scripts'),PYTHONDONTWRITEBYTECODE:'1'}}));await assert.rejects(fs.stat(join(outside,'new')))
})

test('default-product fault cases retain explicit serialized classification without relabelling normal live cases',async()=>{
 const {caseResults}=await import('./runtime-env/results.mjs')
 const sources=await Promise.all(['scripts/fixtures/qualitytasks-e2e/qualitytasks.spec.js','web/tests/starter-visual.spec.js'].map(file=>fs.readFile(file,'utf8')))
 const titles=sources.flatMap(source=>[...source.matchAll(/^test\('([^']+)'/gm)].map(match=>match[1]))
 const injected=titles.filter(title=>title.startsWith('fault-injected-live ')||title==='login about is static and available when authentication endpoints fail')
 assert.equal(injected.length,5)
 const raw={specs:[...injected,'all actual consumers retain fields and keyboard-scrollable tables'].map(title=>({title,tests:[{projectName:'module-quality',results:[]}]}))}
 const rows=caseResults(raw,'wrong-fallback')
 assert.equal(rows.filter(row=>row.networkMode==='fault-injected-live').length,5)
 assert.equal(rows.at(-1).networkMode,'live')
 assert.ok(rows.every(row=>row.project==='module-quality'))
 assert.ok(caseResults({...raw,specs:raw.specs.map(spec=>({...spec,tests:[{projectName:'frontend-integration',results:[]}]}))}).every(row=>row.networkMode==='mocked'))
 assert.ok(caseResults({...raw,specs:raw.specs.map(spec=>({...spec,tests:[{projectName:'presentation',results:[]}]}))}).every(row=>row.networkMode==='mocked'))
 const internal=caseResults({specs:[{title:'PX09 fault-injected-live committed create with internal 500 locks the draft against replay',tests:[{projectName:'product-experience',results:[]}]}]})
 assert.equal(internal[0].networkMode,'fault-injected-live')
 const uploads=caseResults({specs:['unknown upload locks new uploads and stops the remaining files until outcome review','leaving attachments while an upload is pending stops the remaining queue'].map(title=>({title,tests:[{projectName:'attachments',results:[]}]}))})
 assert.ok(uploads.every(row=>row.networkMode==='fault-injected-live'))
})

test('E+ fault cases retain explicit classification in both browser suites',async()=>{
 const {caseResults}=await import('./runtime-env/results.mjs')
 for(const projectName of ['product-experience','oidc']){
  const source=await fs.readFile('web/tests/'+projectName+'.spec.js','utf8')
  // Include the two literal titles selected by a conditional in a parameterized test.
  const titles=[...source.matchAll(/'(E\+ fault-injected-live [^'\n]+)'/g)].map(match=>match[1])
  assert.ok(titles.length>0)
  const specs=titles.map(title=>({title,tests:[{projectName,results:[]}]}))
  for(const row of caseResults({specs}))assert.equal(row.networkMode,'fault-injected-live',row.title)
 }
})

test('upload fault regressions retain fault provenance while workspace navigation stays live',async()=>{
 const {caseResults}=await import('./runtime-env/results.mjs')
 const source=await fs.readFile('web/tests/attachments.spec.js','utf8')
 const titles=[...source.matchAll(/^test\('([^']+)'/gm)].map(match=>match[1]).filter(title=>title.startsWith('unknown upload ')||title.startsWith('leaving attachments '))
 assert.equal(titles.length,2)
 const specs=titles.map(title=>({title,tests:[{projectName:'attachments',results:[]}]}))
 assert.ok(caseResults({specs}).every(row=>row.networkMode==='fault-injected-live'))
 const [workspace]=caseResults({specs:[{title:'workspace New shortcut opens the editor once and drops the flag',tests:[{projectName:'customers',results:[]}]}]})
 assert.equal(workspace.networkMode,'live')
 const [detail]=caseResults({specs:[{title:'returning from a pending detail keeps the shared list usable',tests:[{projectName:'frontend-integration',results:[]}]}]})
 assert.equal(detail.networkMode,'mocked')
})

test('keyless CI setup reaches real private directory and disk budget preparation without mounting',async t=>{
 const p=await temp(t),action=await fs.readFile('.github/actions/preview-setup/action.yml','utf8'),workflow=await fs.readFile('.github/workflows/ci.yaml','utf8')
 assert.doesNotMatch(action+workflow,/evidence-public-key|STARTER_PREVIEW_EVIDENCE_PUBLIC_KEY|preview-evidence/)
 assert.match(workflow,/contents: read/);assert.doesNotMatch(workflow,/pull_request_target/)
 const script=action.split('      run: |\n')[1].split('\n').map(line=>line.slice(8)).join('\n'),prefix=script.split('sudo mount -t tmpfs')[0]
 assert.ok(prefix.includes('mkdir -m 0700'));assert.ok(script.includes('node scripts/preview-setup.mjs'))
 const env={...process.env,RUNNER_TEMP:p,GITHUB_RUN_ID:'123',GITHUB_RUN_ATTEMPT:'1',GITHUB_JOB:'keyless-setup',GITHUB_ENV:join(p,'github-env'),STARTER_PREVIEW_IMAGE_SUITES:''}
 delete env.STARTER_PREVIEW_EVIDENCE_PUBLIC_KEY
 delete env.STARTER_PREVIEW_TASK
 await run('bash',['-euo','pipefail','-c',prefix],{env})
 const state=join(p,'starter-preview-state'),build=join(p,'starter-preview-build')
 for(const path of [state,build])assert.equal((await fs.stat(path)).mode&0o777,0o700)
 const result=JSON.parse(await run(process.execPath,['scripts/preview-setup.mjs','--budget-only','--json'],{env:{...env,STARTER_PREVIEW_HOME:state,STARTER_PREVIEW_BUILD_HOME:build,STARTER_PREVIEW_BUILD_MODE:'disk'}}))
 assert.equal(result.status,'passed');assert.ok(result.checks.some(value=>value.includes('software budget')))
 // Execute the whole real composite shell from an initially missing TASK.
 // Only the privileged mount boundary and final Node entry point are stubbed.
 const runner=join(p,'runner'),bin=join(p,'bin'),mountArgs=join(p,'mount-args.json')
 for(const path of [runner,bin])await fs.mkdir(path,{mode:0o700})
 await fs.writeFile(join(bin,'sudo'),'#!/bin/bash\n[[ "$1" == mount ]] || exit 99\nshift\nexec "$STUB_BIN/mount" "$@"\n',{mode:0o700})
 await fs.writeFile(join(bin,'mount'),`#!/bin/bash
python3 -c 'import json,os,sys;open(os.environ["STUB_MOUNT_ARGS"],"w").write(json.dumps(sys.argv[1:]))' "$@"
`,{mode:0o700})
 await fs.writeFile(join(bin,'node'),`#!/bin/bash
python3 -c 'import json,os,sys;print(json.dumps({"task":os.environ.get("STARTER_PREVIEW_TASK"),"state":os.environ.get("STARTER_PREVIEW_HOME"),"build":os.environ.get("STARTER_PREVIEW_BUILD_HOME"),"args":sys.argv[1:]}))' "$@"
`,{mode:0o700})
 const initial={...env,PATH:bin+':'+env.PATH,RUNNER_TEMP:runner,GITHUB_ENV:join(runner,'github-env'),STARTER_PREVIEW_IMAGE_SUITES:'oidc',STUB_BIN:bin,STUB_MOUNT_ARGS:mountArgs}
 assert.equal(Object.hasOwn(initial,'STARTER_PREVIEW_TASK'),false)
 const received=JSON.parse(await run('bash',['-euo','pipefail','-c',script],{env:initial})),task='starter-preview-123-1-keyless-setup'
 assert.equal(received.task,task,'same-step setup must receive the newly generated task, not only later GITHUB_ENV consumers')
 assert.equal(received.state,join(runner,'starter-preview-state'));assert.equal(received.build,join(runner,'starter-preview-build'))
 assert.deepEqual(received.args,['scripts/preview-setup.mjs','--json','--suite','oidc','--prepare-images'])
 const exported=Object.fromEntries((await fs.readFile(initial.GITHUB_ENV,'utf8')).trim().split('\n').map(line=>line.split('=')))
 assert.deepEqual(exported,{STARTER_PREVIEW_HOME:received.state,STARTER_PREVIEW_BUILD_HOME:received.build,STARTER_PREVIEW_TASK:task})
 const mounted=JSON.parse(await fs.readFile(mountArgs,'utf8')),ownership=JSON.parse(await fs.readFile(join(received.state,'mount-ownership.json'),'utf8'))
 assert.equal(mounted.at(-2),task);assert.equal(mounted.at(-1),received.build)
 assert.equal(ownership.source,task);assert.equal(ownership.path,received.build)
})

test('admission release requires descriptor exact Source Build platform toolchain size and SHA',async t=>{
 const {loadArtifact}=await import('./runtime-env/artifact.mjs'),{write}=await import('./runtime-env/core.mjs'),p=await temp(t),release=join(p,'release');await fs.mkdir(release)
 const files=['contracts/advanced/tunnel.json','server/internal/starter/tunnel/agentartifact/bundle.go'].map(path=>({path,mode:420,size:1,sha256:'0'.repeat(64)}))
 const source={format:'starter-source/v1',commit:'a'.repeat(40),dirty:false,sourceDateEpoch:1,files,sourceHash:hash(JSON.stringify(files))}
 const manifest={format:'starter-release/v1',...platform,revision:source.commit,sourceDateEpoch:1,buildId:'11111111-1111-4111-8111-111111111111',sourceHash:source.sourceHash,files:{}}
 const info={revision:source.commit,sourceHash:source.sourceHash,buildId:manifest.buildId,goos:'linux',goarch:arch,protocol:'starter-tunnel/2',capability:'starter-edge-admission/2'}
 const binary=fixtureBytes('starteredge','test payload')
 const descriptor={format:'starter-edge-artifact/v1',filename:'starteredge',info,goVersion:platform.toolchain.go.split(' ')[2],size:binary.length,sha256:hash(binary)}
 const put=async(name,value)=>{const b=Buffer.isBuffer(value)?value:typeof value==='object'?JSON.stringify(value):value;await fs.writeFile(join(release,name),b);manifest.files[name]=hash(b)}
 for(const name of ['starterd','starterctl','tunnel-fixture','assets.json','runtime-grants.sql','e2e-fixture.py','starter_fixture.py','tunnel.json','tunnel-edge.example.json'])await put(name,fixtureBytes(name,'test fixture'))
 await put('source.json',source);await put('starteredge',binary);await put('starteredge-version.json',{command:'starteredge',...info});await put('starteredge-artifact.json',descriptor)
 const path=join(release,'manifest.json');await write(path,manifest)
 assert.equal((await loadArtifact(path)).buildId,manifest.buildId)
 const {recheckArtifact}=await import('./runtime-env/artifact.mjs')
 const retained=await loadArtifact(path)
 await recheckArtifact(retained)
 for(const edit of [b=>{b.manifest.target='linux/'+foreign},b=>{b.manifest.files.starterctl='0'.repeat(64)},b=>{b.source.commit='0'.repeat(40)}]){
  const stale=structuredClone(retained);edit(stale)
  await assert.rejects(recheckArtifact(stale),/retained build identity mismatch/)
 }
 const original=await fs.readFile(join(release,'starterctl'))
 await put('starterctl',fixtureBytes('starterd','rehashed'));await write(path,manifest)
 await assert.rejects(loadArtifact(path),/release Go program or platform mismatch/)
 await put('starterctl',original.subarray(0,64));await write(path,manifest)
 await assert.rejects(loadArtifact(path),/unreadable Go build information/)
 await put('starterctl',original);await write(path,manifest)
 for(const change of [{target:undefined},{target:'linux/'+foreign},{target:'linux/s390x'},{toolchain:{go:'go version go1.27.2 linux/'+foreign}}]){
  await write(path,{...manifest,...change})
  await assert.rejects(loadArtifact(path),/target and Go toolchain/)
 }
 for(const name of ['starterd','starterctl','starteredge','tunnel-fixture','tunnel-issues']){
  const previous=manifest.files[name]&&await fs.readFile(join(release,name))
  await put(name,fixtureBytes(name,'foreign',foreign));await write(path,manifest)
  await assert.rejects(loadArtifact(path),/release executable requires native/)
  if(previous)await put(name,previous)
  else delete manifest.files[name]
 }
 for(const edit of [d=>{d.info.buildId='22222222-2222-4222-8222-222222222222'},d=>{d.info.sourceHash='0'.repeat(64)},d=>{d.info.goarch=foreign},d=>{d.filename='../starteredge'},d=>{d.goVersion='go1.0.0'},d=>{d.size++},d=>{d.size=16*1024**2+1},d=>{d.sha256='0'.repeat(64)},d=>{d.unreviewed='extra'}]){
  const bad=structuredClone(descriptor);edit(bad);await put('starteredge-artifact.json',bad);await write(path,manifest)
  await assert.rejects(loadArtifact(path),/agent artifact descriptor/)
 }
 delete manifest.files['starteredge-artifact.json'];await write(path,manifest);await assert.rejects(loadArtifact(path),/inventory missing starteredge-artifact.json/)
})

// Static producer-layout fixtures only. No binary, image or runtime is executed.
async function retentionRegisteredFixture(t){
 const {loadArtifact}=await import('./runtime-env/artifact.mjs'),{write}=await import('./runtime-env/core.mjs')
 const p=await temp(t),root=join(p,'manager'),ids=['11111111-1111-4111-8111-111111111111','22222222-2222-4222-8222-222222222222','33333333-3333-4333-8333-333333333333','44444444-4444-4444-8444-444444444444','55555555-5555-4555-8555-555555555555','66666666-6666-4666-8666-666666666666','77777777-7777-4777-8777-777777777777'],task='r7-static-unit'
 const mkdir=path=>fs.mkdir(path,{recursive:true,mode:0o700})
 await mkdir(join(root,'instances'));await mkdir(join(root,'images'))
 const content=new Map([['contracts/advanced/tunnel.json','unit source declaration'],['server/internal/starter/tunnel/agentartifact/bundle.go','unit source snapshot, never compiled']])
 const files=[...content].map(([path,bytes])=>({path,mode:0o644,size:Buffer.byteLength(bytes),sha256:hash(bytes)})).sort((a,b)=>a.path.localeCompare(b.path))
 const source={format:'starter-source/v1',commit:'a'.repeat(40),dirty:false,sourceDateEpoch:1,files,sourceHash:hash(JSON.stringify(files))}
 async function make(directory,id){
  const release=join(directory,'release');await mkdir(release);await mkdir(join(directory,'source'))
  for(const [path,bytes] of content){const target=join(directory,'source',path);await mkdir(join(target,'..'));await fs.writeFile(target,bytes,{mode:0o644});await fs.chmod(target,0o644)} // match the real snapshot producer, independent of caller umask
  await write(join(directory,'source.json'),source)
  const manifest={format:'starter-release/v1',...platform,revision:source.commit,sourceDateEpoch:1,buildId:id,sourceHash:source.sourceHash,files:{},modes:{}}
  const info={revision:source.commit,sourceHash:source.sourceHash,buildId:id,goos:'linux',goarch:arch,protocol:'starter-tunnel/2',capability:'starter-edge-admission/2'},binary=fixtureBytes('starteredge','unit binary metadata only '+id)
  const put=async(name,value)=>{const b=Buffer.isBuffer(value)?value:typeof value==='object'?JSON.stringify(value):value;await fs.writeFile(join(release,name),b);const mode=['starterd','starterctl','starteredge','tunnel-fixture'].includes(name)?0o755:0o644;await fs.chmod(join(release,name),mode);manifest.files[name]=hash(b);manifest.modes[name]=mode}
  for(const name of ['starterd','starterctl','tunnel-fixture','assets.json','runtime-grants.sql','e2e-fixture.py','starter_fixture.py','tunnel.json','tunnel-edge.example.json'])await put(name,fixtureBytes(name,'unit fixture '+id))
  await put('source.json',source);await put('starteredge',binary);await put('starteredge-version.json',{command:'starteredge',...info});await put('starteredge-artifact.json',{format:'starter-edge-artifact/v1',filename:'starteredge',info,goVersion:platform.toolchain.go.split(' ')[2],size:binary.length,sha256:hash(binary)})
  await write(join(release,'manifest.json'),manifest)
  const names=[...Object.keys(manifest.files),'manifest.json'].sort(),sums=(await Promise.all(names.map(async name=>`${hash(await fs.readFile(join(release,name)))}  ${name}\n`))).join('')
  await fs.writeFile(join(release,'SHA256SUMS'),sums,{mode:0o644})
  const build={...await loadArtifact(join(release,'manifest.json')),scratchDirectory:join(p,'scratch',id)}
  await write(join(directory,'state.json'),{...build,state:'built'})
  return build
 }
 const targetRoot=join(root,'instances',ids[2]),peerRoot=join(root,'instances',ids[5]);await mkdir(targetRoot);await mkdir(peerRoot)
 const shared=await make(join(root,'artifacts',ids[0]),ids[0]),privateBuild=await make(join(targetRoot,'builds',ids[1]),ids[1])
 const target={root:targetRoot,instanceId:ids[2],allocationId:ids[3],managerId:ids[4],task,worktree:join(p,'worktree-target'),mode:'test',targetKind:'artifact',state:'ready',readiness:{local:'ready'},slot:31601,origins:{local:'http://127.0.0.1:31601'},build:privateBuild,activeBuildId:privateBuild.buildId}
 const peer={...target,root:peerRoot,worktree:join(p,'worktree-peer'),instanceId:ids[5],allocationId:ids[6],slot:31602,origins:{local:'http://127.0.0.1:31602'}}
 const states=new Map([[target.instanceId,structuredClone(target)],[peer.instanceId,structuredClone(peer)]]),entries=[target,peer].map(({instanceId,allocationId,worktree})=>({instanceId,allocationId,worktree})),calls=[]
 const manager={root,async registry(){return {managerId:target.managerId,task,instances:structuredClone(entries)}},async select(id){assert.ok(states.has(id));return structuredClone(states.get(id))},async refresh(id,request){assert.deepEqual(Object.keys(request),['build']);assert.equal(request.build.buildId,shared.buildId);calls.push([id,request.build.buildId]);const d=states.get(id);d.previousBuild=d.build;d.build=structuredClone(request.build);d.activeBuildId=d.build.buildId;return structuredClone(d)}}
 const cache=join(root,'images',shared.buildId+'.json');await write(cache,{managerId:target.managerId,buildId:shared.buildId,artifactSHA256:shared.artifactSHA256,id:'sha256:'+'a'.repeat(64),tag:'unit-image-reference-only'})
 return {p,manager,target,peer,shared,privateBuild,states,entries,calls,cache}
}
async function buildReuseFixture(t){
 const f=await retentionRegisteredFixture(t),scratch=join(f.p,'scratch')
 await fs.mkdir(scratch,{mode:0o700})
 const previous=process.env.STARTER_PREVIEW_BUILD_HOME
 process.env.STARTER_PREVIEW_BUILD_HOME=scratch
 t.after(()=>{if(previous===undefined)delete process.env.STARTER_PREVIEW_BUILD_HOME;else process.env.STARTER_PREVIEW_BUILD_HOME=previous})
 return f
}
async function replaceControl(build,other){
 const {loadArtifact}=await import('./runtime-env/artifact.mjs')
 const {write}=await import('./runtime-env/core.mjs')
 const file=join(build.releaseDirectory,'manifest.json'),manifest=structuredClone(build.manifest)
 await fs.copyFile(join(other.releaseDirectory,'starterctl'),join(build.releaseDirectory,'starterctl'))
 manifest.files.starterctl=other.manifest.files.starterctl
 await write(file,manifest)
 const sums=join(build.releaseDirectory,'SHA256SUMS'),hashFromManifest=hash(await fs.readFile(file))
 await fs.writeFile(sums,(await fs.readFile(sums,'utf8')).replace(/^.+  (manifest\.json|starterctl)$/gm,(_,name)=>(name==='starterctl'?manifest.files.starterctl:hashFromManifest)+'  '+name))
 const actual=await loadArtifact(file)
 assert.equal(actual.artifactSHA256,build.artifactSHA256)
 assert.notEqual(actual.manifest.files.starterctl,build.manifest.files.starterctl)
 return actual
}
test('retained recovery refuses a swapped native release, redirected paths and unknown state',async t=>{
 const {resumeBuild}=await import('./runtime-env/build.mjs'),{write}=await import('./runtime-env/core.mjs')
 const {manager,shared:a,privateBuild:b}=await buildReuseFixture(t)
 const resume=()=>resumeBuild(manager.root,a.directory,a.buildId)
 assert.equal((await resume()).buildId,a.buildId)
 const swap=join(a.directory,'swap')
 await fs.rename(a.releaseDirectory,swap);await fs.rename(b.releaseDirectory,a.releaseDirectory)
 await assert.rejects(resume,/retained build identity mismatch/)
 await fs.rename(a.releaseDirectory,b.releaseDirectory);await fs.rename(swap,a.releaseDirectory)
 for(const edit of [{releaseDirectory:b.releaseDirectory},{directory:b.directory},{source:b.source,manifest:b.manifest},{state:'unknown'},{state:'building',phase:'commands',source:{...a.source,dirty:true}}]){
  await write(join(a.directory,'state.json'),{...a,state:'built',...edit})
  await assert.rejects(resume,/retained build identity mismatch|resume build identity mismatch/)
 }
})
test('retained replay refuses a separately valid supplied package with changed starterctl',async t=>{
 const {replayBuild}=await import('./runtime-env/build.mjs')
 const {p,manager,shared,privateBuild}=await buildReuseFixture(t)
 const releaseDirectory=join(p,'external','release')
 await fs.cp(shared.releaseDirectory,releaseDirectory,{recursive:true})
 const supplied=await replaceControl({...shared,releaseDirectory},privateBuild)
 const dest=join(p,'replay')
 await assert.rejects(replayBuild(manager.root,supplied,dest),/retained build identity mismatch/)
 await assert.rejects(fs.stat(dest),{code:'ENOENT'})
})
test('retained candidates and approvals bind starterctl for private and external builds',async t=>{
 const {candidateBuild,fixturePlan,resetPlan}=await import('./runtime-env/fixture-action.mjs')
 const {migrationPlan,migrateDataset}=await import('./runtime-env/migration.mjs')
 const {target,shared,privateBuild:b,p}=await buildReuseFixture(t)
 const d={...target,build:shared,dataset:{datasetId:'dataset',fixtureVersion:'none/v1',migrations:{}}}
 assert.equal((await candidateBuild(d,b.buildId)).buildId,b.buildId)
 const releaseDirectory=join(p,'other','release')
 await fs.cp(b.releaseDirectory,releaseDirectory,{recursive:true})
 const pending={...b,directory:join(p,'other'),releaseDirectory}
 const plans=async pendingBuild=>{
  const env={...d,pendingBuild}
  return Promise.all([migrationPlan(env),fixturePlan(env),resetPlan(env,'none',pendingBuild.buildId)])
 }
 const reviewed=await plans(pending)
 const changed=await replaceControl(pending,shared)
 await assert.rejects(candidateBuild({...d,pendingBuild:pending}),/retained build identity mismatch/)
 await assert.rejects(candidateBuild({...d,pendingBuild:{buildId:b.buildId,artifactSHA256:b.artifactSHA256,releaseDirectory}}),/retained build identity mismatch/)
 const revised=await plans(changed)
 for(const [i,plan] of reviewed.entries())assert.notEqual(plan.planSHA256,revised[i].planSHA256)
 await assert.rejects(migrateDataset(d,changed,reviewed[0].planSHA256),/exact reviewed plan/)
 await assert.rejects(migrateDataset(d,pending,reviewed[0].planSHA256),/retained build identity mismatch/)
 await assert.rejects(candidateBuild({...d,previousBuild:pending},b.buildId,changed),/retained build identity mismatch/)
 const switched=await replaceControl(b,shared)
 await assert.rejects(candidateBuild(d,b.buildId,switched),/retained build identity mismatch/)
 await assert.rejects(candidateBuild(d,b.buildId),/retained build identity mismatch/)
})
test('retention control keeps future shared input protected and only plans expiry of registered private B',async t=>{
 const {preparePrivateRetention}=await import('./runtime-env/retention-control.mjs'),{collectBuilds}=await import('./runtime-env/retention.mjs'),{loadArtifact}=await import('./runtime-env/artifact.mjs'),{write}=await import('./runtime-env/core.mjs')
 async function treeBytes(directory){
  const result=[]
  async function visit(path){for(const item of (await fs.readdir(path,{withFileTypes:true})).sort((a,b)=>a.name.localeCompare(b.name))){const next=join(path,item.name);if(item.isDirectory())await visit(next);else {const st=await fs.lstat(next);result.push({path:next,mode:st.mode,dev:st.dev,ino:st.ino,sha256:hash(await fs.readFile(next))})}}}
  await visit(directory);return result
 }
 const f=await retentionRegisteredFixture(t),sharedBytes=await fs.readFile(join(f.shared.releaseDirectory,'manifest.json')),cacheBytes=await fs.readFile(f.cache),stateBytes=await fs.readFile(join(f.privateBuild.directory,'state.json'))
 for(const build of [f.shared,f.privateBuild])for(const file of build.source.files){
  const source=join(build.directory,'source'),path=join(source,file.path)
  assert.equal((await fs.lstat(path)).mode&0o777,file.mode,'fixture source must materialize its declared mode independent of umask')
  const parts=file.path.split('/');for(let i=0;i<parts.length;i++){const dir=join(source,...parts.slice(0,i)),st=await fs.lstat(dir);assert.ok(st.isDirectory()&&!st.isSymbolicLink());assert.equal(st.uid,process.getuid());assert.equal(st.mode&0o777,0o700)}
 }
 const sharedTree=await treeBytes(f.shared.directory),privateTree=await treeBytes(f.privateBuild.directory)
 const prepared=await preparePrivateRetention(f.manager,f.target,f.shared,f.peer)
 assert.deepEqual(f.calls,[[f.target.instanceId,f.shared.buildId],[f.peer.instanceId,f.shared.buildId],[f.peer.instanceId,f.shared.buildId]])
 assert.equal(prepared.target.build.buildId,f.shared.buildId);assert.equal(prepared.target.previousBuild.buildId,f.privateBuild.buildId)
 assert.equal(prepared.peer.build.buildId,f.shared.buildId);assert.equal(prepared.peer.previousBuild.buildId,f.shared.buildId)
 assert.equal(prepared.candidate.directory,f.privateBuild.directory);assert.equal(prepared.candidate.buildId,f.privateBuild.buildId)
 assert.deepEqual(await fs.readFile(join(f.privateBuild.directory,'state.json')),stateBytes)
 // Model the original explicit good refresh after failure/rollback, releasing previous B.
 const d=await f.manager.refresh(f.target.instanceId,{build:f.shared}),peer=await f.manager.select(f.peer.instanceId)
 const runtime=join(d.root,'runtime');await fs.mkdir(runtime,{mode:0o700});const failedAt=new Date().toISOString()
 await write(join(runtime,'runtime-failure-88888888-8888-4888-8888-888888888888.json'),{format:'starter-runtime-failure/v1',managerId:d.managerId,instanceId:d.instanceId,allocationId:d.allocationId,buildId:f.privateBuild.buildId,sourceHash:f.privateBuild.source.sourceHash,artifactSHA256:f.privateBuild.artifactSHA256,failedAt})
 assert.deepEqual(await collectBuilds(f.manager,d,[d,peer],{dryRun:true}),[])
 const expired=await collectBuilds(f.manager,d,[d,peer],{dryRun:true,now:Date.parse(failedAt)+8*86400000})
 assert.deepEqual(expired.map(entry=>entry.buildId),[f.privateBuild.buildId]);assert.ok(!expired.some(entry=>entry.buildId===f.shared.buildId))
 // Future chaos/TLS/migration inputs retain the exact shared envelope/cache.
 assert.deepEqual((await loadArtifact(join(f.shared.releaseDirectory,'manifest.json'))).manifest,f.shared.manifest)
 assert.deepEqual(await fs.readFile(join(f.shared.releaseDirectory,'manifest.json')),sharedBytes);assert.deepEqual(await fs.readFile(f.cache),cacheBytes)
 assert.deepEqual(await treeBytes(f.shared.directory),sharedTree);assert.deepEqual(await treeBytes(f.privateBuild.directory),privateTree)
 assert.equal((await fs.stat(f.cache)).mode&0o777,0o600)
})
test('retention control rejects foreign unregistered or altered private producer state without accepting arbitrary existing directories',async t=>{
 const {registeredRetentionCandidate}=await import('./runtime-env/retention-control.mjs'),{write,json}=await import('./runtime-env/core.mjs')
 const edits=[
  async f=>{f.target.task='foreign'},async f=>{f.target.allocationId=f.peer.allocationId},async f=>{f.target.worktree+='-foreign'},
  async f=>{f.target.build={...f.privateBuild,directory:f.p}},async f=>{f.target.build={...f.privateBuild,releaseDirectory:f.shared.releaseDirectory}},
  async f=>{const s=await json(join(f.privateBuild.directory,'state.json'));s.state='building';await write(join(f.privateBuild.directory,'state.json'),s)},
  async f=>{const s=await json(join(f.privateBuild.directory,'state.json'));s.control='not a producer registration';await write(join(f.privateBuild.directory,'state.json'),s)},
  async f=>{const s=await json(join(f.privateBuild.directory,'state.json'));s.artifactSHA256='e'.repeat(64);await write(join(f.privateBuild.directory,'state.json'),s)},
  async f=>{const s=await json(join(f.privateBuild.directory,'state.json'));s.manifest.buildId=f.shared.buildId;await write(join(f.privateBuild.directory,'state.json'),s)},
  async f=>{await fs.chmod(join(f.privateBuild.directory,'state.json'),0o644)},
  async f=>{const path=join(f.privateBuild.directory,'state.json');await fs.rename(path,path+'.owned');await fs.symlink(path+'.owned',path)},
  async f=>{await fs.writeFile(join(f.privateBuild.directory,'source/unknown-file'),'foreign marker')},
  async f=>{await fs.writeFile(join(f.privateBuild.directory,'source/contracts/advanced/tunnel.json'),'changed source')},
  async f=>{await fs.chmod(join(f.privateBuild.directory,'source/contracts'),0o755)},
  async f=>{await fs.writeFile(join(f.privateBuild.releaseDirectory,'unknown-file'),'foreign marker')},
  async f=>{await fs.writeFile(join(f.privateBuild.releaseDirectory,'SHA256SUMS'),'changed sums')},
  async f=>{await fs.link(join(f.privateBuild.releaseDirectory,'starterd'),join(f.p,'hardlinked-payload'))},
  async f=>{const path=join(f.privateBuild.directory,'source/contracts/advanced/tunnel.json');await fs.rename(path,path+'.owned');await fs.symlink(path+'.owned',path)},
 ]
 for(const edit of edits){const f=await retentionRegisteredFixture(t);await edit(f);await assert.rejects(registeredRetentionCandidate(f.manager,f.target,f.target.build,f.shared,'build'));assert.deepEqual(f.calls,[])}
 const f=await retentionRegisteredFixture(t)
 await assert.rejects(registeredRetentionCandidate(f.manager,f.target,f.shared,f.shared,'build'))
 await assert.rejects(registeredRetentionCandidate(f.manager,f.target,f.privateBuild,f.shared))
})
test('retention control refuses other live private consumers and verifies peer previous reference release',async t=>{
 const {preparePrivateRetention}=await import('./runtime-env/retention-control.mjs')
 {
  const f=await retentionRegisteredFixture(t),other={...structuredClone(f.peer),instanceId:'88888888-8888-4888-8888-888888888888',allocationId:'99999999-9999-4999-8999-999999999999'}
  f.states.set(other.instanceId,other);f.entries.push({instanceId:other.instanceId,allocationId:other.allocationId,worktree:other.worktree})
  await assert.rejects(preparePrivateRetention(f.manager,f.target,f.shared,f.peer),/another live consumer/);assert.deepEqual(f.calls,[])
 }
 {
  const f=await retentionRegisteredFixture(t),refresh=f.manager.refresh
  f.manager.refresh=async(id,request)=>{const d=await refresh.call(f.manager,id,request);if(id===f.peer.instanceId){d.previousBuild=f.privateBuild;f.states.set(id,structuredClone(d))}return d}
  await assert.rejects(preparePrivateRetention(f.manager,f.target,f.shared,f.peer),/still referenced/)
 }
 for(const edit of [f=>{f.states.get(f.peer.instanceId).mode='preview'},f=>{f.states.get(f.peer.instanceId).managerId=f.peer.instanceId},f=>{f.states.get(f.peer.instanceId).state='stopped'}]){
  const f=await retentionRegisteredFixture(t);edit(f);await assert.rejects(preparePrivateRetention(f.manager,f.target,f.shared,f.peer));assert.deepEqual(f.calls,[])
 }
})

// Real file producer for event JSON/raw bytes; no container or runtime is run.
async function retentionProbeEvidenceFixture(t){
 const {recordRuntimeFailure}=await import('./runtime-env/runtime-failure.mjs'),{captureRetentionEvidence}=await import('./runtime-env/retention-control.mjs')
 const f=retentionRouteFixture(),d={...f.target,root:await temp(t)},candidate=f.candidate
 const manager={async save(){}}
 let sequence=0
 async function append(build,phase,exitCode){
  const containerId=(++sequence).toString(16).padStart(64,'0')
  const event=await recordRuntimeFailure(manager,d,build,{phase,containerId,error:new Error('owned metadata fixture only')})
  const ref=d.runtimeFailures.at(-1),file=join(d.root,'runtime',`artifact-${build.buildId}-${crypto.randomUUID()}.log`),bytes='owned container log fixture '+sequence
  await fs.writeFile(file,bytes,{mode:0o600,flag:'wx'})
  const log={file,sha256:hash(bytes),containerId,buildId:build.buildId,exitCode,outcome:exitCode===null?'stopped':exitCode===0?'exited':'failed',observedAt:new Date().toISOString()}
  ;(d.runtimeLogEvidence||=[]).push(log)
  return {event,ref,log}
 }
 const crashed=await append(candidate,'runtime-exit',137),oldProbe=await append(candidate,'probe',null)
 const baseline=await captureRetentionEvidence(d)
 return {...f,d,candidate,baseline,append,crashed,oldProbe}
}
test('retention control selects only the new probe and container log after same-B exit and older probe',async t=>{
 const {selectRetentionProbeEvidence,assertRetentionEvidenceRetained}=await import('./runtime-env/retention-control.mjs'),f=await retentionProbeEvidenceFixture(t)
 const added=await f.append(f.candidate,'probe',null)
 await f.append(f.target.build,'runtime-exit',137) // unrelated good-Build evidence is not the candidate
 const selected=await selectRetentionProbeEvidence(f.d,f.candidate,f.baseline)
 assert.deepEqual(selected,{eventRef:added.ref,event:added.event,log:added.log})
 assert.equal(f.d.runtimeFailures.length,4);assert.equal(f.d.runtimeLogEvidence.length,4)
 await assertRetentionEvidenceRetained(f.d,f.baseline)
 for(const [file,sha256] of f.baseline.files)assert.equal(hash(await fs.readFile(file)),sha256)
})
test('retention control rejects missing ambiguous or misbound new probe evidence without falling back to history',async t=>{
 const {selectRetentionProbeEvidence}=await import('./runtime-env/retention-control.mjs'),{write}=await import('./runtime-env/core.mjs')
 async function rewrite(added,edit){edit(added.event);await write(added.ref.file,added.event);added.ref.sha256=hash(await fs.readFile(added.ref.file))}
 const cases=[
  ['no new event',async(f,a)=>{f.d.runtimeFailures.pop()}],
  ['only old log',async(f,a)=>{f.d.runtimeLogEvidence.pop();await rewrite(a,e=>{e.containerId=f.oldProbe.event.containerId})}],
  ['wrong container',async(f,a)=>{a.log.containerId='f'.repeat(64)}],
  ['old container in new files',async(f,a)=>{await rewrite(a,e=>{e.containerId=f.oldProbe.event.containerId});a.log.containerId=f.oldProbe.event.containerId}],
  ['two new events',async(f)=>{await f.append(f.candidate,'probe',null)}],
  ['two new logs',async(f,a)=>{const file=join(f.d.root,'runtime',`artifact-${f.candidate.buildId}-${crypto.randomUUID()}.log`);await fs.copyFile(a.log.file,file);await fs.chmod(file,0o600);f.d.runtimeLogEvidence.push({...a.log,file})}],
  ['duplicate reference',async(f,a)=>{f.d.runtimeFailures.push({...a.ref})}],
  ['wrong owner',async(f,a)=>rewrite(a,e=>{e.managerId=f.d.instanceId})],
  ['wrong instance',async(f,a)=>rewrite(a,e=>{e.instanceId=f.d.managerId})],
  ['wrong allocation',async(f,a)=>rewrite(a,e=>{e.allocationId=f.d.managerId})],
  ['wrong Build',async(f,a)=>rewrite(a,e=>{e.buildId=f.target.build.buildId})],
  ['wrong source',async(f,a)=>rewrite(a,e=>{e.sourceHash='e'.repeat(64)})],
  ['wrong commit',async(f,a)=>rewrite(a,e=>{e.sourceCommit='e'.repeat(40)})],
  ['wrong artifact',async(f,a)=>rewrite(a,e=>{e.artifactSHA256='e'.repeat(64)})],
  ['new exit instead of probe',async(f,a)=>rewrite(a,e=>{e.phase='runtime-exit'})],
  ['new log was not running',async(f,a)=>{a.log.exitCode=137;a.log.outcome='failed'}],
  ['new raw bytes changed',async(f,a)=>{await fs.writeFile(a.event.rawLog,'changed') }],
  ['new log bytes changed',async(f,a)=>{await fs.writeFile(a.log.file,'changed')}],
 ]
 for(const [name,edit] of cases){
  const f=await retentionProbeEvidenceFixture(t),added=await f.append(f.candidate,'probe',null)
  await edit(f,added)
  await assert.rejects(selectRetentionProbeEvidence(f.d,f.candidate,f.baseline),undefined,name)
 }
 for(const [where,fields] of [['event',['format','managerId','instanceId','allocationId','buildId','sourceHash','sourceCommit','artifactSHA256','containerId','phase','failedAt','rawLog','rawSHA256']],['ref',['file','sha256','buildId','failedAt']],['log',['file','sha256','containerId','buildId','exitCode','outcome','observedAt']]]){
  for(const field of fields){
   const f=await retentionProbeEvidenceFixture(t),added=await f.append(f.candidate,'probe',null)
   if(where==='event')await rewrite(added,e=>{delete e[field]});else delete added[where][field]
   await assert.rejects(selectRetentionProbeEvidence(f.d,f.candidate,f.baseline),undefined,where+'.'+field)
  }
 }
})
test('retention control preserves every prior evidence reference and bytes even when new probe is valid',async t=>{
 const {selectRetentionProbeEvidence}=await import('./runtime-env/retention-control.mjs'),{write}=await import('./runtime-env/core.mjs')
 const cases=[
  async f=>{f.d.runtimeFailures.shift()},
  async f=>{f.d.runtimeLogEvidence.shift()},
  async f=>{f.crashed.ref.failedAt=new Date(0).toISOString()},
  async f=>{f.crashed.log.exitCode=null;f.crashed.log.outcome='stopped'},
  async f=>{await fs.writeFile(f.crashed.event.rawLog,'changed historical raw')},
  async f=>{await fs.writeFile(f.crashed.log.file,'changed historical log')},
  async f=>{f.crashed.event.phase='probe';await write(f.crashed.ref.file,f.crashed.event);f.crashed.ref.sha256=hash(await fs.readFile(f.crashed.ref.file))},
  async f=>{const bytes='coherently changed historical log';await fs.writeFile(f.crashed.log.file,bytes);f.crashed.log.sha256=hash(bytes)},
 ]
 for(const edit of cases){const f=await retentionProbeEvidenceFixture(t);await f.append(f.candidate,'probe',null);await edit(f);await assert.rejects(selectRetentionProbeEvidence(f.d,f.candidate,f.baseline))}
})

function retentionRouteFixture(){
 const ids=['11111111-1111-4111-8111-111111111111','22222222-2222-4222-8222-222222222222','33333333-3333-4333-8333-333333333333','44444444-4444-4444-8444-444444444444','55555555-5555-4555-8555-555555555555']
 const source={commit:'a'.repeat(40),sourceHash:'b'.repeat(64),dirty:false},good={buildId:ids[0],source,artifactSHA256:'c'.repeat(64)},candidate={buildId:ids[1],source,artifactSHA256:'d'.repeat(64)}
 const target={instanceId:ids[2],allocationId:ids[3],managerId:ids[4],mode:'test',targetKind:'artifact',state:'ready',readiness:{local:'ready'},slot:31601,origins:{local:'http://127.0.0.1:31601'},build:good,activeBuildId:good.buildId}
 const peer={...target,instanceId:ids[3],allocationId:ids[2],slot:31602,origins:{local:'http://127.0.0.1:31602'}}
 const calls=[]
 class RecordingProbe {async probe(d,b){calls.push({instance:d.instanceId,allocation:d.allocationId,origin:d.origins.local,build:b.buildId});return 'unit-only-ready'}}
 return {manager:new RecordingProbe(),target,peer,candidate,calls}
}
test('retention control routes only the exact target candidate through the original probe and restores its method',async()=>{
 const {withOwnedPeerProbe}=await import('./runtime-env/retention-control.mjs'),f=retentionRouteFixture(),original=f.manager.probe
 const other={...f.target,instanceId:f.peer.instanceId,allocationId:f.peer.allocationId}
 const another={...f.candidate,buildId:f.target.instanceId}
 const proof=await withOwnedPeerProbe(f.manager,f.target,f.candidate,f.peer,async()=>{
  await f.manager.probe(f.target,f.candidate)
  await f.manager.probe(f.target,f.target.build)
  await f.manager.probe(other,f.candidate)
  await f.manager.probe(f.target,another)
 })
 assert.deepEqual(proof,{candidateProbes:1,rollbackProbes:1,methodRestored:true})
 assert.deepEqual(f.calls.map(c=>c.origin),[f.peer.origins.local,f.peer.origins.local,f.target.origins.local,f.target.origins.local,f.target.origins.local])
 assert.equal(f.calls[1].instance,f.target.instanceId);assert.equal(f.calls[1].allocation,f.target.allocationId)
 assert.equal(f.calls[1].build,f.candidate.buildId);assert.equal(f.manager.probe,original);assert.equal(Object.hasOwn(f.manager,'probe'),false)
 await f.manager.probe(f.target,f.candidate);assert.equal(f.calls.at(-1).origin,f.target.origins.local)
})
test('retention control rejects unowned or unavailable peer and restores after every operation failure',async()=>{
 const {withOwnedPeerProbe}=await import('./runtime-env/retention-control.mjs')
 for(const edit of [f=>{f.peer.managerId=f.peer.instanceId},f=>{f.peer.instanceId=f.target.instanceId},f=>{f.peer.allocationId=f.target.allocationId},f=>{f.peer.origins.local='http://outside.example'},f=>{f.peer.origins.local+='?context=forged'},f=>{f.peer.state='stopped'},f=>{f.peer.readiness.local='failed'},f=>{f.peer.build={...f.peer.build,source:{...f.peer.build.source,sourceHash:'e'.repeat(64)}}},f=>{f.candidate.buildId=f.target.build.buildId}]){
  const f=retentionRouteFixture(),original=f.manager.probe;edit(f)
  await assert.rejects(withOwnedPeerProbe(f.manager,f.target,f.candidate,f.peer,async()=>assert.fail('must not run')))
  assert.equal(f.manager.probe,original);assert.equal(Object.hasOwn(f.manager,'probe'),false);assert.equal(f.calls.length,0)
 }
 for(const routeFirst of [false,true]){
  const f=retentionRouteFixture(),original=f.manager.probe,error=Error('unit operation failure, never runtime proof')
  await assert.rejects(withOwnedPeerProbe(f.manager,f.target,f.candidate,f.peer,async()=>{if(routeFirst)await f.manager.probe(f.target,f.candidate);throw error}),e=>e===error)
  assert.equal(f.manager.probe,original);assert.equal(Object.hasOwn(f.manager,'probe'),false)
 }
 for(const mode of ['no-probe','no-rollback']){
  const f=retentionRouteFixture(),original=f.manager.probe
  await assert.rejects(withOwnedPeerProbe(f.manager,f.target,f.candidate,f.peer,async()=>{if(mode==='no-rollback')await f.manager.probe(f.target,f.candidate)}),/probe was not reached|rollback did not use/)
  assert.equal(f.manager.probe,original);assert.equal(Object.hasOwn(f.manager,'probe'),false)
 }
 {
  const f=retentionRouteFixture(),error=Error('unit peer availability failure')
  class UnavailablePeer {async probe(){throw error}}
  f.manager=new UnavailablePeer();const original=f.manager.probe
  await assert.rejects(withOwnedPeerProbe(f.manager,f.target,f.candidate,f.peer,async()=>assert.fail('unavailable peer')),e=>e===error)
  assert.equal(f.manager.probe,original);assert.equal(Object.hasOwn(f.manager,'probe'),false)
 }
 const f=retentionRouteFixture(),original=f.manager.probe
 await assert.rejects(withOwnedPeerProbe(f.manager,f.target,f.candidate,f.peer,async()=>{
  await assert.rejects(withOwnedPeerProbe(f.manager,f.target,f.candidate,f.peer,async()=>assert.fail('nested injection must not run')),/override already present/)
  for(let i=0;i<121;i++)await f.manager.probe(f.target,f.candidate)
 }),/finite candidate probe budget/)
 assert.equal(f.manager.probe,original);assert.equal(Object.hasOwn(f.manager,'probe'),false)
})

test('new and retained preview images must bind to the local CPU and the exact owned build',async()=>{
 const {requireArtifactImage}=await import('./runtime-env/artifact-process.mjs')
 const d={task:'test',managerId:'owner'},build={buildId:'build',artifactSHA256:'a'.repeat(64)}
 const image={Id:'sha256:'+'b'.repeat(64),Os:'linux',Architecture:arch,Config:{Labels:{task:d.task,'starter.manager':d.managerId,'starter.build':build.buildId,'starter.artifact':build.artifactSHA256}}}
 for(const ref of [{},{id:image.Id}]){
  requireArtifactImage(image,ref,d,build)
  for(const edit of [x=>{x.Os='windows'},x=>{x.Architecture=foreign},x=>{x.Id='short'},...Object.keys(image.Config.Labels).map(k=>x=>{delete x.Config.Labels[k]})]){
   const broken=structuredClone(image);edit(broken)
   assert.throws(()=>requireArtifactImage(broken,ref,d,build),/image platform or ownership mismatch/)
  }
 }
 assert.throws(()=>requireArtifactImage(image,{id:'sha256:'+'c'.repeat(64)},d,build),/ownership mismatch/)
})
