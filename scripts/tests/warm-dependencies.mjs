import test from 'node:test'
import {execFileSync} from 'node:child_process'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {linuxTarget} from '../runtime-env/platform.mjs'
import {warmDependencies} from '../runtime-env/warm-dependencies.mjs'
import {setup} from '../preview-setup.mjs'

async function preparation(t){
 const dir=await fs.mkdtemp(join(tmpdir(),'starter-prepare-'))
 t.after(()=>fs.rm(dir,{recursive:true,force:true}))
 const root=join(dir,'state'),scratch=join(dir,'build')
 for(const path of [root,scratch])await fs.mkdir(path,{mode:0o700})
 const tools={go:'go version go1.27.2 '+linuxTarget,pnpm:'10.34.8',path:process.env.PATH}
 const calls=[],checks=[]
 const execute=async(command,args,options)=>{
  const {cwd,env,log,privateFiles,signal}=options
  assert.equal(privateFiles,true);assert.ok(signal instanceof AbortSignal)
  assert.ok(cwd.startsWith(scratch+'/warm-'));assert.equal(env.COREPACK_ENABLE_NETWORK,'0')
  assert.equal(env.GOTOOLCHAIN,'local');assert.equal(env.GOWORK,'off');assert.equal(env.GOAUTH,'off')
  assert.ok(env.HOME.startsWith(scratch+'/warm-'));assert.equal(env.XDG_CONFIG_HOME,join(env.HOME,'.config'))
  assert.equal(env.NPM_CONFIG_USERCONFIG,'/dev/null')
  for(const path of [env.COREPACK_HOME,env.GOMODCACHE,env.NPM_CONFIG_STORE_DIR])assert.ok(path.startsWith('/'))
  for(const key of ['STARTER_TEST_POSTGRES_DSN','GITHUB_TOKEN','NODE_OPTIONS','STARTER_PREVIEW_HOME','GOFLAGS'])
   assert.equal(Object.hasOwn(env,key),false)
  calls.push([command,...args].join(' '))
  if(args.at(-1).endsWith('version'))return Buffer.from(command==='go'?tools.go:tools.pnpm)
  assert.ok(Number.isInteger(log))
  if(command==='go'){
   assert.deepEqual((await fs.readdir(cwd)).sort(),['go.mod','go.sum','third_party'])
  }else{
   assert.deepEqual((await fs.readdir(cwd)).sort(),['.npmrc','package.json','pnpm-lock.yaml','pnpm-workspace.yaml'])
   assert.ok(args.includes('--frozen-lockfile')&&args.includes('--ignore-scripts')&&args.includes('--ignore-pnpmfile'))
  }
 }
 return {root,scratch,tools,calls,checks,execute,check:async()=>checks.push(true)}
}

test('preparation is explicit and never compatible with a budget probe',async()=>{
 for(const options of [{warm:true},{httpDemo:true},{suite:'app'},{prepareImages:true,suite:'oidc'}])
  await assert.rejects(setup({...options,budgetOnly:true}),/budget-only|full setup/)
 await assert.rejects(setup({prepareImages:true}),/explicit suite/)
 await assert.rejects(setup({warm:true,suite:'unknown'}),/unknown/)
})

test('warming copies only pinned inputs, always verifies them, and cleans only its own workspace',async t=>{
 const fixture=await preparation(t),{root,scratch,calls,checks}=fixture
 await fs.mkdir(join(scratch,'warm-other'),{mode:0o700})
 const first=await warmDependencies(fixture),second=await warmDependencies(fixture)
 assert.equal(first.identity,second.identity)
 assert.deepEqual(Object.keys(first.durationsMs),['go-version','pnpm-version','go-download','go-verify','pnpm-install'])
 assert.ok(Object.values(first.durationsMs).every(ms=>ms>=0))
 assert.deepEqual(calls.slice(0,5),calls.slice(5))
 assert.deepEqual(calls.slice(0,4),['go version','corepack pnpm --version','go mod download','go mod verify'])
 assert.equal(checks.length,4)
 fixture.tools.go='go version go1.28.1 '+linuxTarget
 assert.notEqual((await warmDependencies(fixture)).identity,first.identity)
 assert.deepEqual((await fs.readdir(scratch)).sort(),['build.lock','warm-other'])
 for(const path of await fs.readdir(root))assert.equal((await fs.stat(join(root,path))).mode&0o777,0o600)
})

test('warm failure, cancellation, version drift or changed lock cannot yield a success or leak private output',async t=>{
 for(const phase of ['go-download','verify-inputs','go-version','pnpm-version']){
  const fixture=await preparation(t)
  const failure=Object.assign(Error('private output'),{exitCode:31})
  const execute=async(command,args,options)=>{
   if(phase==='go-download'&&args.includes('download'))throw failure
   if(phase===command+'-version'&&args.at(-1).endsWith('version'))return Buffer.from('foreign')
   if(phase==='pnpm-version'&&command==='corepack')return Buffer.from('wrong version')
   if(phase==='verify-inputs'&&args.includes('install'))await fs.appendFile(join(options.cwd,'pnpm-lock.yaml'),'drift\n')
   return fixture.execute(command,args,options)
  }
  await assert.rejects(warmDependencies({...fixture,execute}),error=>{
   assert.equal(error.preparation.phase,phase);assert.equal(error.cleanup,'passed')
   assert.doesNotMatch(error.message+JSON.stringify(error),/private output/)
   if(phase==='go-download'){
    assert.equal(error.cause,failure);assert.equal(error.preparation.exitCode,31)
    assert.equal(fixture.calls.length,2)
   }
   return true
  })
  assert.deepEqual(await fs.readdir(fixture.scratch),['build.lock'])
 }
 const fixture=await preparation(t),cancelled=Error('cancelled')
 await assert.rejects(warmDependencies({...fixture,signal:AbortSignal.abort(cancelled)}),error=>error===cancelled)
 assert.equal(fixture.calls.length,0)
})

test('cancellation during download still runs disk cleanup outside the task signal',async t=>{
 const {root,scratch,tools}=await preparation(t)
 const worker=[
  "import {warmDependencies} from "+JSON.stringify(new URL('../runtime-env/warm-dependencies.mjs',import.meta.url).href),
  "import {installCancellation,run} from "+JSON.stringify(new URL('../runtime-env/core.mjs',import.meta.url).href),
  "import {once} from 'node:events'",
  "const signal=installCancellation(),fixture="+JSON.stringify({root,scratch,tools}),
  "let checks=0",
  "const check=async()=>{await run('du',['-sb','--',fixture.scratch]);checks++}",
  "const execute=async(name,args)=>{",
  " if(args.at(-1).endsWith('version'))return name==='go'?fixture.tools.go:fixture.tools.pnpm",
  " const cancelled=once(signal,'abort');process.kill(process.pid,'SIGTERM');await cancelled;throw signal.reason",
  "}",
  "try{await warmDependencies({...fixture,execute,signal,check});process.exitCode=2}",
  "catch(error){console.log(JSON.stringify({checks,cleanup:error.cleanup,preparation:error.preparation}))}"
 ].join('\n')
 const result=JSON.parse(execFileSync(process.execPath,['--input-type=module','-e',worker],{
  timeout:15000,env:{...process.env,STARTER_PREVIEW_BUILD_MODE:'disk'}
 }))
 assert.equal(result.preparation.phase,'go-download');assert.equal(result.preparation.outcome,'cancelled')
 assert.equal(result.checks,2);assert.equal(result.cleanup,'passed')
 assert.deepEqual(await fs.readdir(scratch),['build.lock'])
})

test('a removed temporary directory is already clean and the failed phase still fails',async t=>{
 const fixture=await preparation(t)
 const execute=async(command,args,options)=>{
  if(args.includes('download')){
   await fs.rm(options.env.HOME,{recursive:true})
   throw Error('removed by test')
  }
  return fixture.execute(command,args,options)
 }
 await assert.rejects(warmDependencies({...fixture,execute}),error=>{
  assert.equal(error.preparation.phase,'go-download')
  assert.equal(error.cleanup,'passed')
  return true
 })
})

test('replacement of the scratch directory cannot erase a primary failure or remove a foreign directory',async t=>{
 const fixture=await preparation(t)
 const primary=Object.freeze(Object.assign(Error('private failure'),{exitCode:43}))
 let replaced
 const execute=async(command,args,options)=>{
  if(args.includes('download')){
   replaced=options.env.HOME
   await fs.rename(replaced,replaced+'.original')
   await fs.mkdir(replaced,{mode:0o700})
   await fs.writeFile(join(replaced,'sentinel'),'keep')
   throw primary
  }
  return fixture.execute(command,args,options)
 }
 await assert.rejects(warmDependencies({...fixture,execute}),error=>{
  assert.equal(error.cause,primary);assert.equal(error.preparation.exitCode,43)
  assert.equal(error.preparation.outcome,'nonzero-exit')
  assert.equal(error.cleanup,'failed')
  return true
 })
 assert.equal(fixture.checks.length,2)
 assert.equal(await fs.readFile(join(replaced,'sentinel'),'utf8'),'keep')
})
