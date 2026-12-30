import './tests/warm-dependencies.mjs'
import {fixture} from './tests/fixture-image.mjs'
import {arch,foreign} from './tests/release-fixture.mjs'
const pg16='docker.io/library/postgres@sha256:'+(arch==='arm64'?'d0205a117858d3e6cb6b6a47fa4803c92cf14c393efd26dffb5d4f989ddd968c':'e8a7960781a4aeb21928aa4565124f0e469bd27e0bcc4321d8b9102145312f84')
const kc26='quay.io/keycloak/keycloak@sha256:'+(arch==='arm64'?'9d684225c9a4be28edc14739cf6f087c447de8a731e7cf7b651829b7200a346b':'95de2c5998d1992acdaea863aa4c71054cce7ee2e07db80936c8785564308c4e')
import {test} from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {spawnSync,spawn} from 'node:child_process'
import {once} from 'node:events'
import {timed} from './runtime-env/timing.mjs'

test('timing returns original value and preserves failure/cancellation identity without logging secrets',async()=>{
 for(const code of [0,19,130,143]){
  const rows=[],error=Object.assign(new Error('private credential'),{exitCode:code})
  if(code)await assert.rejects(timed('fixture-compile','preparation',()=>Promise.reject(error),r=>rows.push(r)),e=>e===error)
  else assert.equal(await timed('fixture-compile','preparation',async()=>42,r=>rows.push(r)),42)
  assert.equal(rows.length,2);assert.equal(rows[0].event,'start');assert.equal(rows[1].event,'end')
  assert.equal(rows[1].exitCode,code);assert.equal(rows[1].status,code?'failed':'passed')
  assert.ok(rows[1].durationMs>=0);assert.ok(Date.parse(rows[1].endedAt)>=Date.parse(rows[0].startedAt))
  assert.ok(!JSON.stringify(rows).includes('private credential'))
 }
})

test('verify stage timing keeps errexit across frontend subshell and backend; later gates never mask failure',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'starter-local-timing-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 await fs.mkdir(join(root,'scripts'));await fs.mkdir(join(root,'web'));await fs.mkdir(join(root,'bin'))
 await fs.copyFile(new URL('./verify.sh',import.meta.url),join(root,'scripts/verify.sh'))
 const stub='#!/bin/bash\nprintf "%s\\n" "$*" >> "$COMMAND_LOG"\nif [[ -n "${FAIL_ARGS:-}" && "$*" == *"$FAIL_ARGS"* ]]; then exit "$FAIL_CODE"; fi\n'
 for(const name of ['node','python3','corepack'])await fs.writeFile(join(root,'bin',name),stub,{mode:0o700})
 for(const name of ['backend','generated'])await fs.writeFile(join(root,'scripts','verify-'+name+'.sh'),'#!/bin/bash\nif [[ "${1:-}" == --format-only ]]; then exit 0; fi\nexit "${'+name.toUpperCase()+'_CODE:-0}"\n')
 for(const options of [{},{FAIL_ARGS:'scripts/ci-lanes.test.mjs',FAIL_CODE:'17'},{FAIL_ARGS:'scripts/ci-suite-evidence.test.mjs',FAIL_CODE:'18'},{BACKEND_CODE:'23'},{FAIL_ARGS:'pnpm run lint:starter',FAIL_CODE:'29'},{FAIL_ARGS:'pnpm run test:e2e',FAIL_CODE:'143'}]){
  const log=join(root,'commands.log');await fs.writeFile(log,'')
  const result=spawnSync('/bin/bash',['scripts/verify.sh'],{cwd:root,env:{...process.env,PATH:join(root,'bin')+':'+process.env.PATH,COMMAND_LOG:log,...options},encoding:'utf8'})
  const rows=result.stderr.trim().split('\n').map(s=>JSON.parse(s)),ends=rows.filter(r=>r.event==='end')
  assert.equal(result.status,Number(options.BACKEND_CODE||options.FAIL_CODE||0),result.stderr)
  assert.equal(rows.filter(r=>r.event==='start').length,ends.length)
  assert.equal(ends.at(-1).exitCode,result.status)
  const commands=(await fs.readFile(log,'utf8')).trim().split('\n')
  const wiring=commands.indexOf('--test scripts/ci-lanes.test.mjs scripts/ci-suite-evidence.test.mjs')
  assert.ok(wiring>=0,'both CI regressions must actually be invoked')
  if(options.FAIL_ARGS?.startsWith('scripts/ci-')){
   assert.equal(ends.at(-1).stage,'ci-wiring-tests')
   assert.equal(ends.at(-1).status,'failed')
   assert.ok(!rows.some(r=>['frontend-install','backend','build','e2e-dev-suites','generated'].includes(r.stage)))
   assert.equal(commands.at(-1),'--test scripts/ci-lanes.test.mjs scripts/ci-suite-evidence.test.mjs')
  }else{
   assert.ok(commands.indexOf('pnpm install --frozen-lockfile')>wiring)
  }
  if(result.status)assert.ok(!rows.some(r=>r.stage==='generated'))
  else assert.equal(ends.filter(r=>r.stage.startsWith('e2e-')).length,1)
 }
})


test('real runner cancellation still completes withCleanup and records the failed stage',async()=>{
 const core=new URL('./runtime-env/core.mjs',import.meta.url).href,timing=new URL('./runtime-env/timing.mjs',import.meta.url).href
 const script=`import {run,installCancellation,withCleanup} from ${JSON.stringify(core)};
 import {timed} from ${JSON.stringify(timing)};
 installCancellation();
 try {await timed('case-execution','test',()=>run(process.execPath,['-e','console.log("ready");setInterval(()=>{},1000)'],{log:1}))}
 catch(e){process.exitCode=e.exitCode||1}
 finally {await withCleanup(()=>run(process.execPath,['-e','console.log("cleaned")'],{log:1}))}`
 const child=spawn(process.execPath,['--input-type=module','-e',script],{stdio:['ignore','pipe','pipe']})
 let output='',errors='',signalled=false
 child.stderr.on('data',b=>{errors+=b})
 child.stdout.on('data',b=>{output+=b;if(!signalled&&output.includes('ready')){signalled=true;child.kill('SIGTERM')}})
 const [code,signal]=await once(child,'exit')
 assert.equal(code,1);assert.equal(signal,null);assert.ok(output.includes('cleaned'))
 const rows=errors.trim().split('\n').map(s=>JSON.parse(s))
 assert.equal(rows.length,2);assert.equal(rows[1].status,'failed')
})

test('explicit disk budget rejects low space, excess usage, memory filesystems and unknown mode; default keeps bounded tmpfs contract',async()=>{
 const {checkBuildBudget}=await import('./runtime-env/build.mjs')
 const disk={type:0xef53,bsize:4096,blocks:100*1024**3/4096,bavail:20*1024**3/4096}
 assert.doesNotThrow(()=>checkBuildBudget(disk,{mode:'disk',used:8*1024**3}))
 assert.throws(()=>checkBuildBudget(disk),/bounded tmpfs/)
 assert.throws(()=>checkBuildBudget(disk,{mode:'unknown'}),/unknown/)
 assert.throws(()=>checkBuildBudget(disk,{mode:'disk',used:8*1024**3+1}),/8GiB/)
 assert.throws(()=>checkBuildBudget({...disk,bavail:5*1024**3/4096-1},{mode:'disk'}),/low disk/)
 for(const type of [0x1021994,0x858458f6])assert.throws(()=>checkBuildBudget({...disk,type},{mode:'disk'}),/memory filesystems/)
 assert.doesNotThrow(()=>checkBuildBudget({...disk,type:0x1021994,blocks:8*1024**3/4096}))
 assert.throws(()=>checkBuildBudget({...disk,type:0x1021994}),/bounded tmpfs/)
})

test('disk budget refuses unsafe and overlapping paths without repairing them, before expensive commands',async t=>{
 const {budget}=await import('./runtime-env/build.mjs'),{run}=await import('./runtime-env/core.mjs')
 const root=await fs.mkdtemp(join(tmpdir(),'starter-disk-budget-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const saved={};for(const key of ['STARTER_PREVIEW_BUILD_MODE','STARTER_PREVIEW_HOME','STARTER_PREVIEW_BUILD_HOME'])saved[key]=process.env[key]
 t.after(()=>{for(const [k,v] of Object.entries(saved))if(v===undefined)delete process.env[k];else process.env[k]=v})
 process.env.STARTER_PREVIEW_BUILD_MODE='disk';process.env.STARTER_PREVIEW_HOME=join(root,'state')
 const scratch=join(root,'scratch');await fs.mkdir(scratch,{mode:0o700});await fs.mkdir(join(root,'state'),{mode:0o700})
 process.env.STARTER_PREVIEW_BUILD_HOME=scratch;await budget(scratch)
 await fs.chmod(scratch,0o755);await assert.rejects(budget(scratch),/owned0700/)
 await assert.rejects(run('bash',['-c','touch "$1"','test',join(root,'unexpected')]),/owned0700/)
 await assert.rejects(fs.stat(join(root,'unexpected')));assert.equal((await fs.stat(scratch)).mode&0o777,0o755)
 await fs.chmod(scratch,0o700);await fs.symlink(scratch,join(root,'link'));await assert.rejects(budget(join(root,'link')),/owned0700/)
 process.env.STARTER_PREVIEW_HOME=join(scratch,'state');await assert.rejects(budget(scratch),/separate/)
})

test('verify names all eleven suites once, in main order',async()=>{
 const text=await fs.readFile(new URL('./verify.sh',import.meta.url),'utf8')
 assert.deepEqual([...text.matchAll(/run test:e2e --suite ([a-z,-]+)/g)].map(m=>m[1].split(',')),[['app','frontend-integration','presentation','product-experience','roles','workorders','admin-boundary','members','attachments','provisioning','customers']])
})

test('real multi-suite runner preserves inventories, isolated allocations and earlier failures despite later passes',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'starter-multisuite-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 for(const fault of ['none','case','inventory','cleanup','preflight','cancel','parallel','parallel-case','one-slot']){
  const state=join(root,fault);await fs.mkdir(state,{mode:0o700})
  const script=`
import {mock} from 'node:test';import * as fs from 'node:fs/promises';import {writeFileSync} from 'node:fs';import {join} from 'node:path';
const core=await import(${JSON.stringify(new URL('./runtime-env/core.mjs',import.meta.url).href)});
const source=await import(${JSON.stringify(new URL('./runtime-env/source.mjs',import.meta.url).href)});
const evidence=await import(${JSON.stringify(new URL('./runtime-env/evidence.mjs',import.meta.url).href)});
const state=${JSON.stringify(state)},fault=${JSON.stringify(fault)},stats={fresh:0,reused:0,closed:[],allocations:[],released:0};const refs=new Map();
const report=suite=>({specs:[1,2].map(i=>({id:suite+i,title:'case '+i,file:suite+'.spec.js',line:i,tests:[{testId:suite+i,projectName:suite,results:[{retry:0,status:'passed',duration:1}]}]})),stats:{unexpected:0,skipped:0}});
const command=async(name,args,options)=>{
 if(name==='git'){core.throwIfCancelled();return Buffer.from('')}
 const suite=options.env.STARTER_E2E_SUITE;let raw=report(suite);
 if(fault==='cancel'&&suite==='app'&&!args.includes('--list')){process.kill(process.pid,'SIGTERM');await new Promise(setImmediate);core.throwIfCancelled()}
 if(!args.includes('--list')&&suite!=='frontend-integration'){const title=args[args.indexOf('--grep')+1];raw.specs=raw.specs.filter(x=>title==='case '+x.line+'$')}
 if(suite==='app'&&((fault==='inventory'&&args.includes('--list'))||(['case','parallel-case'].includes(fault)&&!args.includes('--list'))))throw Object.assign(new Error('deliberate failed command'),{exitCode:9,stdout:Buffer.from(JSON.stringify(raw))});
 return Buffer.from(JSON.stringify(raw));
};
mock.module(${JSON.stringify(new URL('./runtime-env/core.mjs',import.meta.url).href)},{namedExports:{...core,run:command}});
mock.module(${JSON.stringify(new URL('./runtime-env/source.mjs',import.meta.url).href)},{namedExports:{...source,checkoutSource:async(_,dir)=>fs.mkdir(dir,{mode:0o700})}});
mock.module(${JSON.stringify(new URL('./runtime-env/evidence.mjs',import.meta.url).href)},{namedExports:{...evidence,publishServiceLogs:async()=>[],secureEvidence:async()=>{}}});
class Environment{
 root=state;
 async registry(){return {slots:[1,2],instances:fault==='one-slot'?[{slot:1}]:[]}}
 async init(){} async status(){return stats.allocations} async select(id){return stats.allocations.find(x=>x.instanceId===id)}
 async prepareRun(commit,fixture,o){
  core.throwIfCancelled();
  let ref=refs.get(o.runId);
  if(o.devSourceRef){if(o.devSourceRef!==ref)throw Error('wrong source ref');stats.reused++}else{stats.fresh++;ref={source:{commit},id:core.uuid()};refs.set(o.runId,ref)}
  const id=core.uuid(),privateEnvironmentFile=join(state,id+'.json');await core.write(privateEnvironmentFile,{});
  const d={instanceId:id,allocationId:core.uuid(),worktree:o.worktree,mode:'test',state:'ready',devSourceRef:ref,source:{commit},privateEnvironmentFile,devDirectory:state,origins:{local:'http://127.0.0.1:1'},dataset:{datasetId:core.uuid(),fixtureVersion:fixture}};stats.allocations.push(d);return d;
 }
 async closeRun(id){const d=await this.select(id);d.state='destroyed';stats.closed.push(id);if(fault==='cleanup'&&id===stats.allocations[0].instanceId)throw Error('deliberate cleanup failure')}
 async releaseDevSource(r,runId){if(r!==refs.get(runId)||!runId||stats.allocations.some(x=>x.devSourceRef===r&&x.state!=='destroyed'))throw Error('live source release');stats.released++}
}
mock.module(${JSON.stringify(new URL('./preview-setup.mjs',import.meta.url).href)},{namedExports:{setup:async()=>{if(fault==='preflight')throw Error('deliberate setup failure');return {status:'passed'}}}});
mock.module(${JSON.stringify(new URL('./runtime-env/native-browser-temp.mjs',import.meta.url).href)},{namedExports:{nativeBrowserTemp:async root=>{if(root!==state)throw Error('foreign native browser root');return state}}});
mock.module(${JSON.stringify(new URL('./runtime-env/environment.mjs',import.meta.url).href)},{namedExports:{Environment,describe:d=>({instanceId:d.instanceId})}});
process.env.STARTER_PREVIEW_HOME=state;delete process.env.STARTER_E2E_SUITE;
process.argv=['node','--suite','app,frontend-integration,roles','--source','a'.repeat(40)];
if(fault.startsWith('parallel')||fault==='one-slot')process.argv.push('--parallel-dev')
process.on('beforeExit',()=>writeFileSync(join(state,'stats.json'),JSON.stringify(stats)));
await import(${JSON.stringify(new URL('./test-e2e.mjs',import.meta.url).href)});
`
  const result=spawnSync(process.execPath,['--experimental-test-module-mocks','--input-type=module','-e',script],{encoding:'utf8'})
  const success=['none','parallel','one-slot'].includes(fault),workers=fault.startsWith('parallel')?2:1
  assert.equal(result.status,success?0:1,result.stderr)
  const stats=JSON.parse(await fs.readFile(join(state,'stats.json'),'utf8'))
  if(fault==='preflight'){assert.equal(stats.fresh,0);assert.deepEqual(stats.allocations,[]);assert.deepEqual(await fs.readdir(state),['stats.json']);continue}
  assert.equal(stats.fresh,workers);assert.ok(fault==='cancel'||stats.reused>=3);assert.equal(stats.released,workers)
  assert.equal(new Set(stats.allocations.map(d=>d.dataset.datasetId)).size,stats.allocations.length)
  assert.ok(stats.allocations.every(d=>d.state==='destroyed'&&stats.closed.includes(d.instanceId)))
  const runs=await fs.readdir(join(state,'runs'));assert.equal(runs.length,workers)
  if(workers===2){
   const indexes=await Promise.all(runs.map(async id=>JSON.parse(await fs.readFile(join(state,'runs',id,'index.json')))))
   assert.equal(indexes.filter(i=>i.status==='passed').length,success?2:1)
   assert.deepEqual(indexes.flatMap(i=>i.results.map(r=>r.suite)).sort(),['app','app','frontend-integration','roles','roles'])
   assert.equal(new Set(stats.allocations.map(d=>d.worktree)).size,2)
   continue
  }
  const run=join(state,'runs',runs[0]),index=JSON.parse(await fs.readFile(join(run,'index.json'),'utf8'))
  assert.equal(index.status,success?'passed':'failed')
  if(fault==='cancel'){assert.equal(stats.allocations.length,1);assert.equal(stats.released,1);assert.equal(index.status,'failed');continue}
  assert.ok(index.results.some(r=>r.suite==='roles'&&r.status==='passed'))
  for(const suite of ['app','frontend-integration','roles']){
   const directory=join(run,'suite-'+Buffer.from(suite).toString('hex'))
   if(fault==='inventory'&&suite==='app'){await fs.stat(join(directory,'environment-failure.json'));continue}
   const selection=JSON.parse(await fs.readFile(join(directory,'selection.json'),'utf8'))
   assert.deepEqual(selection.discovered,[suite+'1',suite+'2']);assert.deepEqual(selection.selected,selection.discovered);assert.deepEqual(selection.uncovered,[])
   await fs.stat(join(directory,'case-inventory.json'))
  }
 }
})

test('dev source reuse refuses foreign manager/run, changed registration, source bytes and fixture binary before allocation',async t=>{
 const {startDev}=await import('./runtime-env/dev-fixture.mjs'),{snapshot}=await import('./runtime-env/source.mjs'),{run,write,uuid,hash}=await import('./runtime-env/core.mjs')
 const root=await fs.mkdtemp(join(tmpdir(),'starter-reuse-boundary-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const saved={};for(const key of ['STARTER_PREVIEW_BUILD_MODE','STARTER_PREVIEW_HOME','STARTER_PREVIEW_BUILD_HOME'])saved[key]=process.env[key]
 t.after(()=>{for(const [k,v] of Object.entries(saved))if(v===undefined)delete process.env[k];else process.env[k]=v})
 const scratch=join(root,'scratch'),repo=join(root,'repo'),state=join(root,'state');for(const dir of [scratch,repo,state])await fs.mkdir(dir,{mode:0o700})
 process.env.STARTER_PREVIEW_HOME=state;process.env.STARTER_PREVIEW_BUILD_HOME=scratch;process.env.STARTER_PREVIEW_BUILD_MODE='disk'
 for(const args of [['init','-q'],['config','user.email','test@example.invalid'],['config','user.name','Test']])await run('git',args,{cwd:repo})
 await fs.writeFile(join(repo,'source'),'original');await run('git',['add','.'],{cwd:repo});await run('git',['commit','-qm','source'],{cwd:repo})
 const id=uuid(),directory=join(scratch,id);await fs.mkdir(directory,{mode:0o700});const source=await snapshot(repo,join(directory,'source'),{clean:true})
 const ref={format:'starter-dev-source/v1',id,directory,managerId:uuid(),runId:uuid(),source,fixtureSHA256:hash('binary')}
 await write(join(directory,'dev-source.json'),ref);await fs.writeFile(join(directory,'fixture'),'binary')
 const manager={save:()=>assert.fail('invalid reuse reached allocation')},d={managerId:ref.managerId},request={runId:ref.runId,devSourceRef:ref}
 await assert.rejects(startDev(manager,{managerId:uuid()},request),/ownership/)
 await assert.rejects(startDev(manager,d,{...request,runId:uuid()}),/ownership/)
 await assert.rejects(startDev(manager,d,{...request,devSourceRef:{...ref,fixtureSHA256:'changed'}}),/registration/)
 await fs.writeFile(join(directory,'fixture'),'changed');await assert.rejects(startDev(manager,d,request),/binary mismatch/)
 await fs.writeFile(join(directory,'fixture'),'binary');await fs.writeFile(join(directory,'source/source'),'changed');await assert.rejects(startDev(manager,d,request),/source bytes changed/)
})

test('preflight requires only images for selected suites; missing images never pull implicitly and daemon errors never look absent',async()=>{
 const {requiredImages,checkImages}=await import('./preview-setup.mjs')
 assert.deepEqual(requiredImages('app,frontend-integration,presentation,roles,workorders,admin-boundary,members,attachments,provisioning,customers'),[])
 assert.deepEqual(requiredImages('oidc'),[kc26])
 assert.deepEqual(requiredImages('embedded,module:stocktasks'),[pg16])
 assert.deepEqual(requiredImages('embedded,oidc'),[pg16,kc26])
 const {fixtureImageReference}=await import('./runtime-env/tunnel-images.mjs')
 assert.deepEqual(requiredImages('tunnel'),['postgres','browser'].map(fixtureImageReference))
 assert.deepEqual(requiredImages('tunnel-oidc'),['postgres','keycloak','browser'].map(fixtureImageReference))
 assert.throws(()=>requiredImages('unknown'),/unknown/)
 const calls=[],missing=image=>Object.assign(new Error('docker failed'),{exitCode:1,stdout:Buffer.from('[]'),cause:'Error: No such image: '+image})
 const execute=async(name,args)=>{calls.push(args);throw missing(args.at(-1))}
 await assert.rejects(checkImages('tunnel',{execute:async()=>{throw missing(fixtureImageReference('postgres').replace('docker.io/library/',''))}}),/required image missing/)
 await assert.rejects(checkImages('oidc',{execute}),/required image missing/);assert.equal(calls.length,1)
 await assert.rejects(checkImages('oidc',{prepare:true,execute:async()=>{throw Object.assign(missing(kc26),{cause:'permission denied'})}}),/inspection failed/)
 const good=(await fixture('keycloak')).getLocal()
 let present=false,pulls=0
 const prepared=await checkImages('oidc',{prepare:true,execute:async(name,args,options)=>{
  assert.ok(options.signal instanceof AbortSignal)
  if(args[0]==='pull'){assert.deepEqual(args,['pull','--platform','linux/'+arch,kc26]);pulls++;present=true;return Buffer.from('')}
  if(!present)throw missing(args.at(-1))
  return Buffer.from(JSON.stringify([good]))
 }})
 assert.equal(pulls,1);assert.equal(prepared[0].imageId,good.Id)
 for(const drift of [{Id:'sha256:other'},{RepoDigests:[pg16]},{Config:{...good.Config,User:'changed'}},{RootFS:{Layers:[]}}]){
  let inspections=0
  await assert.rejects(checkImages('oidc',{prepare:true,execute:async()=>{inspections++;return JSON.stringify([{...good,...drift}])}}),/identity mismatch/)
  assert.equal(inspections,1,'never overwrite a mismatched cached image')
 }
 await assert.rejects(checkImages('oidc',{execute:async()=>Buffer.from(JSON.stringify([{Os:'linux',Architecture:foreign,Id:'sha256:other'}]))}),/image must match native/)
 const pinned=[pg16,kc26]
 const inspected=[]
 await checkImages('embedded,oidc',{execute:async(name,args)=>{const image=args.at(-1);inspected.push(image);if(!pinned.includes(image))throw missing(image);return Buffer.from(JSON.stringify([(await fixture(image===kc26?'keycloak':'postgres16')).getLocal()]))}})
 assert.deepEqual(inspected,pinned) // Only the runtime digests exist; old tags are absent.
 await assert.rejects(checkImages('oidc',{prepare:true,execute:async(name,args)=>{if(args[0]==='pull')throw Error('deliberate TLS timeout');throw missing(args.at(-1))}}),/bounded image preparation failed/)
})

test('image preparation feedback distinguishes actual pull and post-pull inspection without retry or error replacement',async t=>{
 const {checkImages,imagePreparationFailure}=await import('./preview-setup.mjs')
 const image=kc26
 const missing=()=>Object.assign(Error('private missing'),{exitCode:1,stdout:Buffer.from('[]'),cause:'Error: No such image: '+image})
 const realTimeout=AbortSignal.timeout,deadlines=[];t.mock.method(AbortSignal,'timeout',ms=>{deadlines.push(ms);return Reflect.apply(realTimeout,AbortSignal,[ms])})
 for(const operation of ['pull','post-pull-inspect'])for(const outcome of ['nonzero-exit','timeout','cancelled','unknown']){
  const controller=new AbortController(),cause=outcome==='timeout'?new DOMException('private timeout URL https://private.invalid/','TimeoutError'):Object.assign(Error('private text TimeoutError https://private.invalid/?credential=hidden'),outcome==='nonzero-exit'?{exitCode:23}:{})
  const calls=[];deadlines.length=0;let original
  await assert.rejects(checkImages('oidc',{prepare:true,signal:controller.signal,execute:async(_command,args,options)=>{
   calls.push(args.slice(0,2));assert.ok(options.signal instanceof AbortSignal)
   if(calls.length===1)throw missing()
   if(operation==='post-pull-inspect'&&args[0]==='pull')return Buffer.from('')
   if(outcome==='cancelled')controller.abort(Error('private cancellation reason'))
   throw cause
  }}),error=>{original=error;assert.equal(error.cause,cause);assert.equal(error.message,'bounded image preparation failed: '+image);assert.equal(Object.hasOwn(error,'exitCode'),false);return true})
  const projection=imagePreparationFailure(original)
  assert.deepEqual(projection,{imageKey:'keycloak',operation,outcome,exitCode:outcome==='nonzero-exit'?23:null})
  assert.equal(calls.length,operation==='pull'?2:3);assert.deepEqual(calls.map(x=>x[0]),operation==='pull'?['image','pull']:['image','pull','image'])
  assert.deepEqual(deadlines,operation==='pull'?[15000,120000]:[15000,120000,15000])
  assert.doesNotMatch(JSON.stringify(projection),/private|https:|credential|reason|stderr|command/)
  projection.operation='forged';assert.equal(imagePreparationFailure(original).operation,operation)
 }
})

test('image feedback rejects forged metadata getters unknown images and invalid exits; successful preparation contract stays unchanged',async t=>{
 const {checkImages,imagePreparationFailure}=await import('./preview-setup.mjs')
 let reads=0;const forged=Object.defineProperties({},Object.fromEntries(['name','message','exitCode','cause','imagePreparation'].map(key=>[key,{get(){reads++;return 'private secret'}}])))
 assert.equal(imagePreparationFailure(forged),null);assert.equal(reads,0)
 const image=kc26,missing=ref=>Object.assign(Error('missing'),{exitCode:1,stdout:Buffer.from('[]'),cause:'Error: No such image: '+ref})
 for(const exitCode of [-1,256,1.5,'19',null,0]){
  const cause=Object.assign(Error('TimeoutError private'),{exitCode,name:'TimeoutError'});let caught,calls=0
  await assert.rejects(checkImages('oidc',{prepare:true,execute:async()=>{if(++calls===1)throw missing(image);throw cause}}),e=>{caught=e;return e.cause===cause})
  assert.equal(calls,2);assert.deepEqual(imagePreparationFailure(caught),{imageKey:'keycloak',operation:'pull',outcome:'unknown',exitCode:null})
 }
 const getterCause=Object.defineProperties(Error('private'),{exitCode:{get(){reads++;throw Error('private accessor')}},name:{get(){reads++;throw Error('private accessor')}}});let caught,calls=0
 await assert.rejects(checkImages('oidc',{prepare:true,execute:async()=>{if(++calls===1)throw missing(image);throw getterCause}}),e=>{caught=e;return e.cause===getterCause})
 assert.equal(imagePreparationFailure(caught).outcome,'unknown');assert.equal(reads,0)
 // The tunnel browser image has no public image key; its failure projection stays anonymous.
 const {fixtureImageReference}=await import('./runtime-env/tunnel-images.mjs'),unkeyed=fixtureImageReference('browser')
 await assert.rejects(checkImages('tunnel',{prepare:true,execute:async(_name,args)=>{
  const ref=args.at(-1);if(ref===unkeyed){if(args[0]==='pull')throw Error('private image stderr');throw missing(ref)}return Buffer.from(JSON.stringify([(await fixture('postgres')).getLocal()]))
 }}),e=>{caught=e;return true})
 assert.deepEqual(imagePreparationFailure(caught),{imageKey:null,operation:'pull',outcome:'unknown',exitCode:null});assert.doesNotMatch(JSON.stringify(imagePreparationFailure(caught)),/private|playwright/)
 const good=(await fixture('keycloak')).getLocal()
 const success=await checkImages('oidc',{prepare:true,execute:async()=>Buffer.from(JSON.stringify([good]))})
 assert.deepEqual(success,[{reference:image,imageId:good.Id}]);assert.equal(imagePreparationFailure(Error('bounded image preparation failed: '+image)),null)
})

test('image preparation feedback uses the actual deadline signal and retains invalid post-pull identity rejection',async t=>{
 const {checkImages,imagePreparationFailure}=await import('./preview-setup.mjs'),image=kc26
 const missing=()=>Object.assign(Error('missing'),{exitCode:1,stdout:Buffer.from('[]'),cause:'Error: No such image: '+image}),realTimeout=AbortSignal.timeout
 let expire='pull',inspects=0
 t.mock.method(AbortSignal,'timeout',ms=>{
  if(ms===15000)inspects++
  return expire==='pull'&&ms===120000||expire==='post-pull-inspect'&&inspects===2?AbortSignal.abort(new DOMException('private deadline','TimeoutError')):Reflect.apply(realTimeout,AbortSignal,[ms])
 })
 for(const operation of ['pull','post-pull-inspect']){
  expire=operation;inspects=0;let calls=0,caught;const cause=Object.assign(Error('private non-timeout text'),{exitCode:143})
  await assert.rejects(checkImages('oidc',{prepare:true,execute:async(_command,args,options)=>{
   if(++calls===1)throw missing()
   if(operation==='post-pull-inspect'&&args[0]==='pull')return Buffer.from('')
   assert.equal(options.signal.aborted,true);throw cause
  }}),e=>{caught=e;return e.cause===cause})
  assert.deepEqual(imagePreparationFailure(caught),{imageKey:'keycloak',operation,outcome:'timeout',exitCode:143})
  assert.equal(calls,operation==='pull'?2:3)
 }
 expire='none';let calls=0,caught
 await assert.rejects(checkImages('oidc',{prepare:true,execute:async(_command,args)=>{calls++;if(calls===1)throw missing();return args[0]==='pull'?Buffer.from(''):Buffer.from('[{}]')}}),e=>{caught=e;return e.message==='image inspection returned no identity: '+image})
 assert.equal(calls,3);assert.equal(caught.cause,undefined);assert.deepEqual(imagePreparationFailure(caught),{imageKey:'keycloak',operation:'post-pull-inspect',outcome:'unknown',exitCode:null})
 calls=0
 await assert.rejects(checkImages('oidc',{prepare:true,execute:async(_command,args)=>{
  if(++calls===1)throw missing()
  return args[0]==='pull'?'':JSON.stringify([{Id:'sha256:foreign',Os:'linux',Architecture:foreign}])
 }}),e=>{caught=e;return e.message.includes('must match native')})
 assert.equal(calls,3)
 assert.deepEqual(imagePreparationFailure(caught),{imageKey:'keycloak',operation:'post-pull-inspect',outcome:'unknown',exitCode:null})
})

test('unsafe standalone preflight fails before registry allocation or expensive tests',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'starter-preflight-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const state=join(root,'state'),scratch=join(root,'scratch');await fs.mkdir(state,{mode:0o700});await fs.mkdir(scratch,{mode:0o755});await fs.chmod(scratch,0o755)
 const result=spawnSync(process.execPath,['scripts/preview-setup.mjs','--suite','app,roles'],{cwd:new URL('../',import.meta.url),env:{...process.env,STARTER_PREVIEW_BUILD_MODE:'disk',STARTER_PREVIEW_HOME:state,STARTER_PREVIEW_BUILD_HOME:scratch},encoding:'utf8'})
 assert.equal(result.status,1);assert.equal(JSON.parse(result.stderr).status,'environment-failed')
 assert.deepEqual(await fs.readdir(state),[]);assert.equal((await fs.stat(scratch)).mode&0o777,0o755)
})

test('actual --home/root overrides env in overlap checks and full setup child guards',async t=>{
 const {setup}=await import('./preview-setup.mjs')
 const root=await fs.mkdtemp(join(tmpdir(),'starter-state-root-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const state=join(root,'state'),scratch=join(root,'scratch'),bin=join(root,'bin');for(const p of [state,scratch,bin,join(scratch,'nested')])await fs.mkdir(p,{mode:0o700})
 const saved={};for(const key of ['STARTER_PREVIEW_BUILD_MODE','STARTER_PREVIEW_HOME','STARTER_PREVIEW_BUILD_HOME','PATH'])saved[key]=process.env[key]
 t.after(()=>{for(const [k,v] of Object.entries(saved))if(v===undefined)delete process.env[k];else process.env[k]=v})
 process.env.STARTER_PREVIEW_BUILD_MODE='disk';process.env.STARTER_PREVIEW_BUILD_HOME=scratch;process.env.STARTER_PREVIEW_HOME=state
 for(const actual of [scratch,join(scratch,'nested'),root]){
  await assert.rejects(setup({root:actual,budgetOnly:true}),/separate directories/)
  const cli=spawnSync(process.execPath,['scripts/preview-setup.mjs','--budget-only','--home',actual],{encoding:'utf8',env:process.env})
  assert.equal(cli.status,1);assert.match(JSON.parse(cli.stderr).error,/separate directories/)
 }
 for(const name of ['node','flock','python3','tar','openssl','curl'])await fs.writeFile(join(bin,name),'#!/bin/sh\necho v24.22.0\n',{mode:0o700})
 const docker=cpu=>fs.writeFile(join(bin,'docker'),`#!/bin/sh\ncase "$3" in *Arch*) echo linux/${cpu};; *) echo 29.1.3;; esac\n`,{mode:0o700})
 await fs.writeFile(join(bin,'go'),`#!/bin/sh\n[ "$GOTOOLCHAIN" = local ] || exit 91\nif [ "$GOAUTH" = off ]; then mkdir -p "$HOME/.config/go/telemetry"; fi\necho "go version go1.27.2 linux/${arch}"\n`,{mode:0o700})
 await fs.writeFile(join(bin,'pnpm'),'#!/bin/sh\necho 11.0.0\n',{mode:0o700})
 await fs.writeFile(join(bin,'corepack'),'#!/bin/sh\n[ "$COREPACK_ENABLE_NETWORK" = 0 ] || exit 92\necho 10.34.8\n',{mode:0o700})
 process.env.PATH=bin+':'+saved.PATH;process.env.STARTER_PREVIEW_HOME=scratch
 await docker(foreign)
 await assert.rejects(setup({root:state,warm:true}),/Docker must match native/)
 await docker(arch)
 const result=await setup({root:state})
 assert.equal(result.status,'passed');assert.equal(result.target,'linux/'+arch)
 assert.ok(result.capacity.cpus>=1&&result.capacity.scratchFreeMiB>0&&result.durationMs>=0)
 assert.equal(result.dependencies,undefined)
 const plugins=async compose=>fs.writeFile(join(bin,'docker'),'#!/bin/sh\ncase "$1-$3" in version-*Arch*) echo linux/'+arch+';; buildx-*) echo v0.28.0;; compose-*) echo '+compose+';; *) echo 29.1.3;; esac\n',{mode:0o700})
 await plugins('v1.0.0')
 await assert.rejects(setup({root:state,httpDemo:true,warm:true}),/Compose v2/)
 assert.deepEqual(await fs.readdir(scratch),['nested'],'probe configuration must stay in its temporary home')
 await plugins('v2.38.2')
 assert.ok((await setup({root:state,httpDemo:true})).checks.includes('compose v2.38.2'))
 const cli=spawnSync(process.execPath,['scripts/preview-setup.mjs','--home',state],{encoding:'utf8',env:process.env})
 assert.equal(cli.status,0,cli.stderr);assert.equal(JSON.parse(cli.stdout).root,state)
 assert.deepEqual(await fs.readdir(state),[])
})

test('tool probes never install: cold Go fails without writes, cached project Go works, command failures propagate',async t=>{
 const {probeToolchains}=await import('./preview-setup.mjs')
 const cache=await fs.mkdtemp(join(tmpdir(),'starter-offline-go-'));t.after(()=>fs.rm(cache,{recursive:true,force:true}))
 const calls=[],execute=async(name,args,options)=>{
  calls.push({name,args,options})
  assert.equal(options.env.GOTOOLCHAIN,'local');assert.equal(options.env.GOPROXY,'off');assert.equal(options.env.COREPACK_ENABLE_NETWORK,'0')
  if(name==='corepack')return Buffer.from('10.34.8')
  if(args[0]==='env')return Buffer.from(cache+'\nlinux\namd64\n')
  return Buffer.from(options.env.PATH.startsWith(cache)?'go version go1.27.2 linux/amd64':'go version go1.25.7 linux/amd64')
 }
 await assert.rejects(probeToolchains({execute}),/not installed locally/);assert.deepEqual(await fs.readdir(cache),[]);assert.equal(calls.length,2)
 const executable=join(cache,'golang.org/toolchain@v0.0.1-go1.27.2.linux-amd64/bin/go');await fs.mkdir(join(executable,'..'),{recursive:true,mode:0o700});await fs.writeFile(executable,'#!/bin/sh\nexit 0\n',{mode:0o700})
 assert.equal((await probeToolchains({execute})).go,'go version go1.27.2 linux/amd64')
 for(const exitCode of [7,124]){const error=Object.assign(new Error('deliberate command failure/timeout'),{exitCode});await assert.rejects(probeToolchains({execute:async()=>{throw error}}),e=>e===error)}
})

test('real cold Corepack cache fails offline without installing package manager',async t=>{
 const {probeToolchains}=await import('./preview-setup.mjs'),{run}=await import('./runtime-env/core.mjs')
 const cache=await fs.mkdtemp(join(tmpdir(),'starter-offline-corepack-'));t.after(()=>fs.rm(cache,{recursive:true,force:true}))
 await assert.rejects(probeToolchains({execute:async(name,args,options)=>{
  if(name==='go')return Buffer.from('go version go1.27.2 linux/amd64')
  if(name==='pnpm')throw Object.assign(new Error('missing executable'),{code:'ENOENT',syscall:'spawn pnpm'})
  return run(name,args,{...options,env:{...options.env,COREPACK_HOME:cache}})
 }}),error=>error.exitCode===1&&/Network access disabled/.test(String(error.cause)))
 const entries=await fs.readdir(cache,{recursive:true,withFileTypes:true});assert.ok(entries.every(entry=>entry.isDirectory())) // Corepack may leave empty cache/temp directories; zero package files are installed.
 const signal=AbortSignal.timeout(30)
 await assert.rejects(probeToolchains({signal,execute:async(name,args,options)=>run(process.execPath,['-e','setInterval(()=>{},1000)'],options)}),e=>e.exitCode===null||signal.aborted)
})

test('PATH pnpm offline probe accepts installed version before cold Corepack; fallback is limited to missing command or wrong version',async()=>{
 const {probeToolchains}=await import('./preview-setup.mjs')
 const missing=()=>Object.assign(new Error('pnpm missing'),{code:'ENOENT',syscall:'spawn pnpm'})
 for(const pathVersion of ['10.34.8','11.0.0',null]){
  const calls=[],execute=async(name,args,options)=>{
   calls.push(name);assert.equal(options.env.COREPACK_ENABLE_NETWORK,'0');assert.equal(options.env.COREPACK_ENABLE_AUTO_PIN,'0')
   if(name==='go')return Buffer.from('go version go1.27.2 linux/amd64')
   assert.equal(options.cwd.href,new URL('../web/',import.meta.url).href)
   if(name==='pnpm'){assert.deepEqual(args,['--version']);if(pathVersion===null)throw missing();return Buffer.from(pathVersion)}
   if(pathVersion==='10.34.8')assert.fail('cold Corepack must not be invoked when PATH pnpm is correct')
   assert.equal(name,'corepack');assert.deepEqual(args,['pnpm','--version']);return Buffer.from('10.34.8')
  }
  assert.equal((await probeToolchains({execute})).pnpm,'10.34.8');assert.equal(calls.filter(x=>x==='corepack').length,pathVersion==='10.34.8'?0:1)
 }
 const unavailable=Object.assign(new Error('offline Corepack has no cached package'),{exitCode:1})
 await assert.rejects(probeToolchains({execute:async name=>{if(name==='go')return Buffer.from('go version go1.27.2 linux/amd64');if(name==='pnpm')throw missing();throw unavailable}}),e=>e===unavailable)
})

test('pnpm cancellation, timeout, permission and guard errors propagate without fallback',async()=>{
 const {probeToolchains}=await import('./preview-setup.mjs')
 const errors=[Object.assign(new Error('permission denied'),{code:'EACCES'}),Object.assign(new Error('guard path missing'),{code:'ENOENT',syscall:'lstat'}),Object.assign(new Error('command exit'),{exitCode:7}),new DOMException('deadline','TimeoutError')]
 for(const error of errors){let fallback=0;await assert.rejects(probeToolchains({execute:async name=>{if(name==='go')return Buffer.from('go version go1.27.2 linux/amd64');if(name==='pnpm')throw error;fallback++;assert.fail('unexpected fallback')}}),e=>e===error);assert.equal(fallback,0)}
 const controller=new AbortController(),reason=new Error('cancelled before probe');controller.abort(reason)
 await assert.rejects(probeToolchains({signal:controller.signal,execute:async()=>assert.fail('started after abort')}),e=>e===reason)
 const during=new AbortController(),cancelled=new Error('cancelled during pnpm')
 await assert.rejects(probeToolchains({signal:during.signal,execute:async name=>{if(name==='go')return Buffer.from('go version go1.27.2 linux/amd64');if(name==='pnpm'){during.abort(cancelled);throw Object.assign(new Error('missing executable during cancellation'),{code:'ENOENT',syscall:'spawn pnpm'})}assert.fail('fallback after cancellation')}}),e=>e===cancelled)
})

test('verify explicitly reports unavailable PostgreSQL checks without changing execution', async () => {
 const source = await fs.readFile(new URL('./verify.sh', import.meta.url), 'utf8')
 const notice = source.slice(source.indexOf('if [[ -z "${STARTER_TEST_POSTGRES_DSN'), source.indexOf('# EXIT'))
 assert.ok(notice.includes('NOT RUN'))
 for (const value of ['', 'disposable-dsn-only-no-connection']) {
  const result = spawnSync('/bin/bash', ['-c', notice], { env: { ...process.env, STARTER_TEST_POSTGRES_DSN: value }, encoding: 'utf8' })
  assert.equal(result.status, 0)
  if (value) assert.equal(result.stderr, '')
  else {
   const report = JSON.parse(result.stderr)
   assert.equal(report.status, 'NOT RUN')
   assert.deepEqual(report.checks, ['compound authorization snapshot/barrier', 'concurrent last-owner protection', 'runtime-role grants/readiness'])
  }
 }
})


test('read-only operation local signal preserves global cancellation, child close and cleanup semantics',async()=>{
 const core=new URL('./runtime-env/core.mjs',import.meta.url).href
 const script=`import assert from 'node:assert/strict';import {run,installCancellation,withCleanup} from ${JSON.stringify(core)};
 await assert.rejects(run(process.execPath,['-e','process.stderr.write("synthetic-private-stderr");process.exit(23)']),error=>error.exitCode===23&&error.cause==='synthetic-private-stderr'&&!error.message.includes('synthetic-private-stderr'));
 const global=installCancellation(),local=new AbortController();let primary;
 try{await run(process.execPath,['-e',\`const natural=setTimeout(()=>{console.log('natural');process.exit(0)},1000);process.once('SIGTERM',()=>{clearTimeout(natural);setTimeout(()=>{console.log('child-closed');process.exit(0)},60)});console.log('ready')\`],{signal:local.signal,log:1})}catch(error){primary=error}
 assert.equal(primary,global.reason);assert.equal(local.signal.aborted,false);console.log('returned-after-close');
 await withCleanup(()=>run(process.execPath,['-e','console.log("cleanup-ran")'],{log:1}));
 await assert.rejects(withCleanup(()=>run(process.execPath,['-e','console.log("must-not-start")'],{signal:AbortSignal.abort(new Error('local cleanup cancel'))})),/task cancelled/);`
 const child=spawn(process.execPath,['--input-type=module','-e',script],{stdio:['ignore','pipe','pipe']})
 let output='',errors='',signalled=false
 child.stderr.on('data',b=>{errors+=b})
 child.stdout.on('data',b=>{output+=b;if(!signalled&&output.includes('ready')){signalled=true;child.kill('SIGTERM')}})
 const [code,signal]=await once(child,'close')
 assert.equal(code,0,errors);assert.equal(signal,null);assert.ok(signalled)
 assert.ok(output.indexOf('child-closed')>=0&&output.indexOf('child-closed')<output.indexOf('returned-after-close'))
 assert.ok(output.includes('cleanup-ran'));assert.ok(!output.includes('natural'));assert.ok(!output.includes('must-not-start'))
})

test('verify --part slices together run exactly the full stage set, sharing only setup',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'starter-verify-parts-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 await fs.mkdir(join(root,'scripts'));await fs.mkdir(join(root,'web'));await fs.mkdir(join(root,'bin'))
 await fs.copyFile(new URL('./verify.sh',import.meta.url),join(root,'scripts/verify.sh'))
 for(const name of ['node','python3','corepack'])await fs.writeFile(join(root,'bin',name),'#!/bin/bash\n',{mode:0o700})
 for(const name of ['backend','generated'])await fs.writeFile(join(root,'scripts','verify-'+name+'.sh'),'#!/bin/bash\n')
 const stages=(...args)=>{
  const r=spawnSync('/bin/bash',['scripts/verify.sh',...args],{cwd:root,env:{...process.env,PATH:join(root,'bin')+':'+process.env.PATH},encoding:'utf8'})
  assert.equal(r.status,0,r.stderr)
  return r.stderr.trim().split('\n').map(s=>JSON.parse(s)).filter(x=>x.event==='end').map(x=>x.stage)
 }
 const all=stages(),core=stages('--part','core'),e2e=stages('--part','e2e'),generated=stages('--part','generated')
 assert.deepEqual(generated,['environment','generated'])
 assert.deepEqual(core.filter(s=>e2e.includes(s)),['environment','frontend-install'])
 assert.deepEqual([...new Set([...core,...e2e,...generated])].sort(),[...all].sort())
 for(const part of [core,e2e,generated])assert.deepEqual(part,all.filter(s=>part.includes(s)),'parts keep main order')
 for(const bad of [['--part'],['--part','other'],['core']])assert.equal(spawnSync('/bin/bash',['scripts/verify.sh',...bad],{cwd:root,encoding:'utf8'}).status,2)
})

test('the preview probe enforces the project minimum installed Go version',async()=>{
 const {probeToolchains}=await import('./preview-setup.mjs')
 const probe=version=>probeToolchains({execute:async(name,args)=>{
  if(name==='pnpm')return '10.34.8'
  if(args[0]==='env')return ''
  return 'go version go'+version+' linux/'+arch
 }})
 for(const version of ['1.26.12','1.27.0','1.27.1'])await assert.rejects(probe(version),/project Go toolchain/)
 for(const version of ['1.27.2','1.27.10','1.28.0'])assert.ok((await probe(version)).go.endsWith('linux/'+arch))
})

test('native suite preflight checks the socket path in bytes before tools and without creating tmp',async t=>{
 const {setup}=await import('./preview-setup.mjs')
 const {checkNativeBrowserTemp}=await import('./runtime-env/native-browser-temp.mjs')
 const base=await fs.mkdtemp('/tmp/spt-')
 t.after(()=>fs.rm(base,{force:true,recursive:true}))
 const root=join(base,'a'.repeat(55-Buffer.byteLength(base)))
 const deep=join(base,'预'.repeat(20))
 for(const p of [root,deep])await fs.mkdir(p,{mode:0o700})
 await assert.rejects(setup({root:deep,suite:'embedded,app'}),/socket path budget.*60/)
 assert.deepEqual(await fs.readdir(deep),[])
 assert.equal(Buffer.byteLength(await checkNativeBrowserTemp(root)),60)
 assert.deepEqual(await fs.readdir(root),[])
 const temp=join(root,'tmp')
 await fs.symlink(base,temp)
 await assert.rejects(setup({root,suite:'roles'}),/ownership|symlink/)
 await fs.unlink(temp)
 await fs.mkdir(temp,{mode:0o700});await fs.chmod(temp,0o755)
 await assert.rejects(setup({root,suite:'app'}),/ownership/)
 for(const dir of [temp,root]){
  await fs.chmod(dir,0o500)
  try{await assert.rejects(setup({root,suite:'app'}),/0700/)}
  finally{await fs.chmod(dir,0o700)}
 }
})

test('a failed backend probe retires both individually recorded booting servers',async t=>{
 const {startDev}=await import('./runtime-env/dev-fixture.mjs')
 const {uuid,write,hash,alive,stopProcess}=await import('./runtime-env/core.mjs')
 const root=await fs.mkdtemp(join(tmpdir(),'starter-overlap-'))
 const scratch=join(root,'scratch'),state=join(root,'state')
 const id=uuid(),directory=join(scratch,id)
 const d={managerId:uuid(),root:state,slot:14232,instanceId:uuid()}
 const keys=['STARTER_PREVIEW_BUILD_MODE','STARTER_PREVIEW_HOME','STARTER_PREVIEW_BUILD_HOME','PATH']
 const saved=Object.fromEntries(keys.map(k=>[k,process.env[k]]))
 t.after(async()=>{
  for(const [k,v] of Object.entries(saved))if(v===undefined)delete process.env[k];else process.env[k]=v
  for(const p of d.processes||[])if(await alive(p))await stopProcess(p)
  await fs.rm(root,{recursive:true,force:true})
 })
 for(const dir of [state,scratch,directory,join(directory,'source/web')])await fs.mkdir(dir,{recursive:true,mode:0o700})
 Object.assign(process.env,{STARTER_PREVIEW_HOME:state,STARTER_PREVIEW_BUILD_HOME:scratch,STARTER_PREVIEW_BUILD_MODE:'disk',PATH:directory+':'+process.env.PATH})
 const fixture='#!/bin/sh\nexit 1\n'
 await fs.writeFile(join(directory,'fixture'),fixture,{mode:0o700})
 await fs.writeFile(join(directory,'corepack'),'#!/bin/sh\nexec sleep 10\n',{mode:0o700})
 const source={format:'starter-source/v1',files:[],sourceHash:hash('[]')}
 const ref={format:'starter-dev-source/v1',id,directory,managerId:d.managerId,runId:uuid(),source,fixtureSHA256:hash(fixture)}
 await write(join(directory,'dev-source.json'),ref)
 const registered=[]
 t.mock.method(globalThis,'fetch',async()=>{throw Error('probe denied')})
 await assert.rejects(startDev({save:async d=>registered.push(d.processes?.length||0)},d,
  {devSourceRef:ref,runId:ref.runId,suite:'app'}),/owned process exited before readiness/)
 assert.deepEqual(registered.slice(-2),[1,2])
 for(const p of d.processes)assert.equal(await alive(p),false)
})
