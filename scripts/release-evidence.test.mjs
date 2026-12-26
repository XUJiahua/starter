import {platform,fixtureBytes} from './tests/release-fixture.mjs'
import test from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {tmpdir} from 'node:os'
import {join,resolve} from 'node:path'
import {hash} from './runtime-env/core.mjs'
import {spawnSync} from 'node:child_process'

async function temp(t){const root=await fs.mkdtemp(join(tmpdir(),'starter-release-observer-'));t.after(()=>fs.rm(root,{recursive:true,force:true}));return root}
test('actual release source preparation failure records a finite phase without changing exit',async t=>{
 const root=await temp(t),bin=join(root,'bin'),phases=join(root,'phases.jsonl')
 await fs.mkdir(bin,{mode:0o700});await fs.writeFile(phases,'',{mode:0o600})
 // Only the first source-validation command runs; no package install or build.
 await fs.writeFile(join(bin,'python3'),'#!/bin/sh\nprintf "private arbitrary stderr /tmp/secret?token=hidden\\n" >&2\nexit 37\n',{mode:0o700})
 const run=spawnSync('/bin/bash',['scripts/build-starter-release.sh'],{cwd:resolve('.'),env:{PATH:bin+':/usr/bin:/bin',STARTER_SOURCE_METADATA:join(root,'source.json'),STARTER_RELEASE_PHASE_FILE:phases},encoding:'utf8'})
 assert.equal(run.status,37)
 assert.deepEqual((await fs.readFile(phases,'utf8')).trim().split('\n').map(s=>JSON.parse(s)),[{phase:'source-output',exitCode:37}])
})

const source={commit:'a'.repeat(40),sourceHash:'b'.repeat(64)},buildId='11111111-2222-4333-8444-555555555555'
const {releasePhaseRecords,releaseBuildEvidence,readReleasePhases,publishReleaseReport,releasePhases}=await import('./runtime-env/release-evidence.mjs')
const {finish}=await import('./runtime-env/build.mjs')
test('fixed shell phase boundaries preserve different failing exits and ignore observer write failures',async t=>{
 const root=await temp(t)
 for(const [phase,code] of [['vite',23],['go-edge',47],['manifest-hash',89]]){
  const file=join(root,phase+'.jsonl');await fs.writeFile(file,'',{mode:0o600})
  const selected=releasePhases.slice(0,releasePhases.indexOf(phase)+1)
  const script=['source scripts/release-phases.sh',...selected.slice(1).map(p=>'release_phase '+p),'exit '+code].join('\n')
  const result=spawnSync('/bin/bash',['--noprofile','--norc','-c','set -euo pipefail\n'+script],{env:{PATH:'/usr/bin:/bin',STARTER_RELEASE_PHASE_FILE:file},encoding:'utf8'})
  assert.equal(result.status,code)
  assert.deepEqual(await readReleasePhases(file),{state:'recorded',records:selected.map(p=>({phase:p,exitCode:p===phase?code:0}))})
 }
 const result=spawnSync('/bin/bash',['--noprofile','--norc','-c','set -euo pipefail\nsource scripts/release-phases.sh; release_phase vite; exit 43'],{env:{PATH:'/usr/bin:/bin',STARTER_RELEASE_PHASE_FILE:join(root,'nonexistent','file')},encoding:'utf8'})
 assert.equal(result.status,43);assert.equal(result.stdout,'');assert.equal(result.stderr,'')
})
test('phase projection rejects arbitrary strings, fields, paths, duplicates, overflow and untrusted files',async t=>{
 const root=await temp(t),file=join(root,'phases')
 const texts=['{"phase":"https://private/?token=secret","exitCode":1}',
  '{"phase":"/tmp/source.go:2","exitCode":1}',
  '{"phase":"source-output","exitCode":1,"error":"secret"}',
  '{"phase":"source-output","exitCode":0}\n{"phase":"source-output","exitCode":1}',
  '{"phase":"source-output","exitCode":1}\n{"phase":"vite","exitCode":0}',
  '{"phase":"source-output","exitCode":256}',
  '{"phase":"source-output","exitCode":"1"}', 'x'.repeat(8193), '[]','null','{"__proto__":{"secret":1}}']
 for(const text of texts)assert.deepEqual(releasePhaseRecords(text),{state:'invalid',records:[]})
 assert.deepEqual(releasePhaseRecords(''),{state:'missing',records:[]})
 assert.equal((await readReleasePhases(file)).state,'missing')
 await fs.writeFile(file,'{"phase":"source-output","exitCode":1}\n',{mode:0o600})
 await fs.chmod(file,0o644);assert.equal((await readReleasePhases(file)).state,'invalid');await fs.chmod(file,0o600)
 await fs.symlink(file,join(root,'link'));assert.notEqual((await readReleasePhases(join(root,'link'))).state,'recorded')
 const row=releaseBuildEvidence({source:{commit:'secret',sourceHash:'/tmp/private'},buildId:'secret',phase:'https://private',exitCode:'secret',script:{state:'recorded',records:[{phase:'source-output',exitCode:1,body:'secret'}]},cleanup:'secret',error:'secret'})
 assert.deepEqual(row.source,{commit:null,sourceHash:null});assert.equal(row.buildId,null);assert.equal(row.phase,'preflight');assert.equal(row.exitCode,null);assert.equal(row.script.state,'invalid');assert.equal(row.cleanup,'unknown');assert.doesNotMatch(JSON.stringify(row),/secret|https|tmp/)
})
test('actual build command seam preserves install, lint and release failures with source and exact scratch cleanup',async t=>{
 const root=await temp(t),buildRoot=join(root,'scratch');await fs.mkdir(buildRoot,{mode:0o700})
 const previous=process.env.STARTER_PREVIEW_BUILD_HOME;process.env.STARTER_PREVIEW_BUILD_HOME=buildRoot
 try {
  for(const failure of ['dependency-install','lint','release-script']){
   const directory=join(root,failure),scratch=join(buildRoot,buildId);await fs.mkdir(directory,{mode:0o700});await fs.mkdir(scratch,{mode:0o700});await fs.writeFile(join(directory,'source.json'),JSON.stringify(source),{mode:0o600})
   const original=Object.assign(new Error('arbitrary secret stderr /tmp/private'),{exitCode:41}),calls=[]
   const execute=async(command,args,options)=>{
    if(command==='du')return Buffer.from('123 scratch')
    const phase=command==='bash'?'release-script':args.includes('install')?'dependency-install':'lint';calls.push(phase)
    if(phase===failure){
     if(phase==='release-script')await fs.writeFile(options.env.STARTER_RELEASE_PHASE_FILE,'{"phase":"source-output","exitCode":0}\n{"phase":"vite","exitCode":41}\n',{mode:0o600})
     throw original
    }
   }
   await assert.rejects(finish(directory,buildId,scratch,execute),error=>{
    assert.equal(error,original)
    assert.deepEqual(error.releaseEvidence.source,source);assert.equal(error.releaseEvidence.buildId,buildId);assert.equal(error.releaseEvidence.phase,failure);assert.equal(error.releaseEvidence.exitCode,41);assert.equal(error.releaseEvidence.cleanup,'removed')
    assert.equal(error.releaseEvidence.script.state,failure==='release-script'?'recorded':'missing');assert.doesNotMatch(JSON.stringify(error.releaseEvidence),/arbitrary|secret|stderr|tmp/)
    return true
   })
   assert.deepEqual(calls,['dependency-install','lint','release-script'].slice(0,['dependency-install','lint','release-script'].indexOf(failure)+1))
   assert.equal(await fs.lstat(scratch).then(()=>true,()=>false),false)
   const report=join(root,failure+'-result.json');assert.equal(await publishReleaseReport(report,original.releaseEvidence),true)
   assert.ok((await fs.stat(report)).size>0);assert.equal((await fs.stat(report)).mode&0o777,0o600)
   assert.deepEqual(JSON.parse(await fs.readFile(report,'utf8')),original.releaseEvidence)
  }
 }finally{if(previous===undefined)delete process.env.STARTER_PREVIEW_BUILD_HOME;else process.env.STARTER_PREVIEW_BUILD_HOME=previous}
})
test('report publication refuses existing/symlink/source paths and cannot change a primary failure',async t=>{
 const root=await temp(t),file=join(root,'report'),row=releaseBuildEvidence({source,buildId,phase:'release-script',exitCode:17})
 assert.equal(await publishReleaseReport(file,row),true)
 const before=await fs.readFile(file,'utf8')
 assert.equal(await publishReleaseReport(file,{...row,exitCode:0}),false);assert.equal(await fs.readFile(file,'utf8'),before)
 await fs.symlink(file,join(root,'link'));assert.equal(await publishReleaseReport(join(root,'link'),row),false)
 await fs.symlink(root,join(root,'directory-link'));assert.equal(await publishReleaseReport(join(root,'directory-link','new'),row),false)
 assert.equal(await publishReleaseReport(join(resolve('.'),'uncreated-release-result.json'),row),false)
 assert.equal(await fs.lstat('uncreated-release-result.json').then(()=>true,()=>false),false)
 assert.equal(await publishReleaseReport(join(root,'missing','report'),row),false)
})
test('preview build preflight emits one safe nonempty report, keeps CLI failure and never starts a build',async t=>{
 const root=await temp(t),report=join(root,'result.json'),home=join(root,'state')
 const result=spawnSync(process.execPath,['scripts/preview.mjs','build','--source',source.commit,'--report',report],{cwd:resolve('.'),env:{...process.env,STARTER_PREVIEW_HOME:home,STARTER_PREVIEW_BUILD_HOME:join(root,'scratch')},encoding:'utf8'})
 // Deliberately wrong exact commit is refused before build() or its budget/commands.
 assert.equal(result.status,1)
 const row=JSON.parse(result.stdout),artifact=JSON.parse(await fs.readFile(report,'utf8'))
 assert.equal(row.format,'starter-preview-result/v1');assert.equal(row.status,'environment-failed');assert.equal(row.reportWritten,true)
 assert.equal(artifact.phase,'preflight');assert.equal(artifact.source.commit,null);assert.equal(artifact.buildId,null);assert.equal(artifact.cleanup,'not-started');assert.equal(artifact.status,'failed')
 assert.equal((await fs.stat(report)).mode&0o777,0o600);assert.equal(result.stderr,'')
 assert.equal(await fs.lstat(join(home,'artifacts')).then(()=>true,()=>false),false)
 const failedPublish=spawnSync(process.execPath,['scripts/preview.mjs','build','--source',source.commit,'--report',report],{cwd:resolve('.'),env:{...process.env,STARTER_PREVIEW_HOME:home,STARTER_PREVIEW_BUILD_HOME:join(root,'scratch')},encoding:'utf8'})
 assert.equal(failedPublish.status,1);assert.equal(JSON.parse(failedPublish.stdout).reportWritten,false)
})
test('fixed release script phase inventory and CI report wiring do not change selection or gates',async()=>{
 const script=await fs.readFile('scripts/build-starter-release.sh','utf8'),workflow=await fs.readFile('.github/workflows/ci.yaml','utf8')
 assert.deepEqual(['source-output',...[...script.matchAll(/^release_phase ([a-z-]+)$/gm)].map(m=>m[1])],releasePhases)
 assert.match(workflow,/build --source .* --out "\$RUNNER_TEMP\/shared-release" --report "\$RUNNER_TEMP\/release-result.json"/)
 assert.match(workflow,/replay --artifact .* --report "\$RUNNER_TEMP\/replay-result.json"/)
 assert.doesNotMatch(workflow,/> "\$RUNNER_TEMP\/(?:release|replay)-result.json"/)
})
test('missing or invalid optional phase records do not turn a successful command seam red',async t=>{
 const root=await temp(t),buildRoot=join(root,'scratch');await fs.mkdir(buildRoot,{mode:0o700})
 const previous=process.env.STARTER_PREVIEW_BUILD_HOME;process.env.STARTER_PREVIEW_BUILD_HOME=buildRoot
 try {
  const fixture={format:'starter-source/v1',commit:source.commit,sourceHash:hash('[]'),sourceDateEpoch:1,files:[],dirty:false}
  for(const mode of ['missing','invalid']){
   const directory=join(root,mode),scratch=join(buildRoot,buildId);await fs.mkdir(directory,{mode:0o700});await fs.mkdir(scratch,{mode:0o700});await fs.writeFile(join(directory,'source.json'),JSON.stringify(fixture),{mode:0o600})
   const execute=async(command,args,options)=>{
    if(command==='du')return Buffer.from('123 scratch')
    if(command==='bash'){
     const release=options.env.STARTER_RELEASE_DIR,files={}
     await fs.mkdir(release,{mode:0o700})
     for(const name of ['source.json','starterd','starterctl','assets.json','runtime-grants.sql','e2e-fixture.py','starter_fixture.py']){
      const bytes=name==='source.json'?JSON.stringify(fixture):fixtureBytes(name,'unit fixture')
      await fs.writeFile(join(release,name),bytes);files[name]=hash(bytes)
     }
     await fs.writeFile(join(release,'manifest.json'),JSON.stringify({format:'starter-release/v1',...platform,buildId,revision:fixture.commit,sourceHash:fixture.sourceHash,sourceDateEpoch:1,files}))
     if(mode==='missing')await fs.unlink(options.env.STARTER_RELEASE_PHASE_FILE)
     else await fs.writeFile(options.env.STARTER_RELEASE_PHASE_FILE,'arbitrary private content')
    }
   }
   const result=await finish(directory,buildId,scratch,execute)
   assert.equal(result.releaseEvidence.status,'passed');assert.equal(result.releaseEvidence.exitCode,0);assert.equal(result.releaseEvidence.script.state,mode);assert.equal(result.releaseEvidence.cleanup,'removed')
  }
 }finally{if(previous===undefined)delete process.env.STARTER_PREVIEW_BUILD_HOME;else process.env.STARTER_PREVIEW_BUILD_HOME=previous}
})
test('failed exact cleanup remains reported without masking the primary command failure or deleting foreign scratch',async t=>{
 const root=await temp(t),buildRoot=join(root,'scratch'),directory=join(root,'build'),scratch=join(root,'not-managed')
 for(const path of [buildRoot,directory,scratch])await fs.mkdir(path,{mode:0o700})
 await fs.writeFile(join(directory,'source.json'),JSON.stringify(source),{mode:0o600})
 const previous=process.env.STARTER_PREVIEW_BUILD_HOME;process.env.STARTER_PREVIEW_BUILD_HOME=buildRoot
 try {
  const original=Object.assign(new Error('private primary'),{exitCode:39})
  await assert.rejects(finish(directory,buildId,scratch,async()=>{throw original}),error=>{
   assert.equal(error,original);assert.equal(error.releaseEvidence.exitCode,39);assert.equal(error.releaseEvidence.cleanup,'failed');return true
  })
  assert.equal((await fs.lstat(scratch)).isDirectory(),true)
 }finally{if(previous===undefined)delete process.env.STARTER_PREVIEW_BUILD_HOME;else process.env.STARTER_PREVIEW_BUILD_HOME=previous}
})
test('concurrent different-attempt publication has exactly one complete winner and never replaces or cleans foreign paths',async t=>{
 const root=await temp(t)
 for(const count of [2,4]){
  const directory=join(root,'race-'+count);await fs.mkdir(directory,{mode:0o700})
  const file=join(directory,'report.json'),sentinel=join(directory,'.starter-release-report-foreign.tmp')
  await fs.writeFile(sentinel,'unrelated temporary bytes\n',{mode:0o640});await fs.chmod(sentinel,0o640)
  const sentinelBefore=await fs.lstat(sentinel)
  const rows=Array.from({length:count},(_,index)=>releaseBuildEvidence({
   source:{commit:(index+10).toString(16).repeat(40),sourceHash:(index+10).toString(16).repeat(64)},
   buildId:'0000000'+index+'-2222-4333-8444-555555555555',phase:'release-script',exitCode:31+index,cleanup:'removed'
  }))
  const results=await Promise.all(rows.map(row=>publishReleaseReport(file,row)))
  assert.equal(results.filter(Boolean).length,1,'one attempt alone must own the new report')
  assert.ok(results.every(value=>typeof value==='boolean'))
  const winner=results.indexOf(true),expected=JSON.stringify(rows[winner],null,2)+'\n'
  assert.equal(await fs.readFile(file,'utf8'),expected)
  assert.deepEqual(JSON.parse(expected),rows[winner])
  const stat=await fs.lstat(file);assert.equal(stat.mode&0o777,0o600);assert.equal(stat.nlink,1)
  assert.deepEqual((await fs.readdir(directory)).sort(),['.starter-release-report-foreign.tmp','report.json'])
  // Later collisions must leave the original winner's bytes, inode and mode intact.
  assert.deepEqual(await Promise.all(rows.map(row=>publishReleaseReport(file,row))),Array(count).fill(false))
  assert.equal(await fs.readFile(file,'utf8'),expected)
  const unchanged=await fs.lstat(file);assert.equal(unchanged.ino,stat.ino);assert.equal(unchanged.mode,stat.mode)
  assert.deepEqual((await fs.readdir(directory)).sort(),['.starter-release-report-foreign.tmp','report.json'])
  const foreign=join(directory,'foreign'),link=join(directory,'report-link')
  await fs.writeFile(foreign,'unrelated original bytes\n',{mode:0o640});await fs.chmod(foreign,0o640)
  await fs.symlink(foreign,link)
  const before=await fs.lstat(foreign),linkBefore=await fs.lstat(link)
  for(const target of [foreign,link])assert.deepEqual(await Promise.all(rows.map(row=>publishReleaseReport(target,row))),Array(count).fill(false))
  assert.equal(await fs.readFile(foreign,'utf8'),'unrelated original bytes\n');assert.equal(await fs.readlink(link),foreign)
  const after=await fs.lstat(foreign),linkAfter=await fs.lstat(link)
  assert.equal(after.ino,before.ino);assert.equal(after.mode,before.mode);assert.equal(linkAfter.ino,linkBefore.ino);assert.equal(linkAfter.mode,linkBefore.mode)
  assert.deepEqual((await fs.readdir(directory)).sort(),['.starter-release-report-foreign.tmp','foreign','report-link','report.json'])
  assert.equal(await fs.readFile(sentinel,'utf8'),'unrelated temporary bytes\n')
  const sentinelAfter=await fs.lstat(sentinel);assert.equal(sentinelAfter.ino,sentinelBefore.ino);assert.equal(sentinelAfter.mode,sentinelBefore.mode)
 }
})

const {createHash}=await import('node:crypto')
const {releaseCompilerObservation,projectCompilerError,safeCompilerObservation,readViteDiagnostics}=await import('./runtime-env/vite-diagnostics.mjs')
const digest=value=>createHash('sha256').update(value).digest('hex')
function compilerSource(){const files=[{path:'web/src/sample.vue',mode:0o644,size:30,sha256:digest('fixture')}];return {...source,format:'starter-source/v1',files,sourceHash:digest(JSON.stringify(files))}}
test('compiler projection reads structured fields only, binds inventory and rejects unsafe paths or coordinates',()=>{
 const metadata=compilerSource(),root='/owned/frozen',error={code:'PARSE_ERROR',id:root+'/web/src/sample.vue?vue&type=script&token=not-collected',loc:{line:2,column:3}}
 for(const key of ['message','stack','frame'])Object.defineProperty(error,key,{get(){throw Error('must not inspect raw error text')}})
 const row=projectCompilerError(error,'build-end',{source:metadata,root})
 assert.deepEqual(row,{state:'recorded',records:[{hook:'build-end',category:'parse',file:'web/src/sample.vue',line:2,column:3}],truncated:false})
 assert.doesNotMatch(JSON.stringify(row),/owned|frozen|token|not-collected/)
 for(const id of ['/etc/private','https://private/web/src/sample.vue','web/../web/src/sample.vue','web/src/absent.js','web/src/sample.vue\n','web/src/%73ample.vue','web\\src\\sample.vue','x'.repeat(1025)]){
  const projected=projectCompilerError({code:'arbitrary-private-value',id,loc:{line:'secret',column:1000001}},'render-error',{source:metadata,root})
  assert.deepEqual(projected.records,[{hook:'render-error',category:'unclassified',file:null,line:null,column:null}])
 }
 assert.equal(safeCompilerObservation(row,{...metadata,sourceHash:'0'.repeat(64)}).state,'invalid')
 const hostile=structuredClone(metadata);hostile.files[0].unexpected='private';hostile.sourceHash=digest(JSON.stringify(hostile.files))
 assert.equal(projectCompilerError(error,'build-end',{source:hostile,root}).state,'invalid')
 for(const mutate of [v=>v.records[0].file='web/src/absent.js',v=>v.records[0].message='secret',v=>v.records[0].column='3',v=>v.records[0].line=0,v=>v.records[0].hook='arbitrary',v=>v.records[0].category='arbitrary',v=>v.records.push(...Array(4).fill(v.records[0]))]){
  const value=structuredClone(row);mutate(value);assert.equal(safeCompilerObservation(value,metadata).state,'invalid')
 }
 const many=projectCompilerError({errors:Array(9).fill({code:'MISSING_EXPORT',id:'src/sample.vue',loc:{line:1,column:0}})},'build-end',{source:metadata,root})
 assert.equal(many.records.length,4);assert.equal(many.truncated,true)
})
test('opt-in compiler hook writes bounded private identity-bound error while missing or failed observation preserves the original',async t=>{
 const root=await temp(t),metadata=compilerSource(),file=join(root,'source.json'),output=join(root,'vite-diagnostic-'+buildId+'.json')
 await fs.writeFile(file,JSON.stringify(metadata),{mode:0o600})
 const environment={STARTER_RELEASE_VITE_DIAGNOSTIC:output,STARTER_SOURCE_METADATA:file,STARTER_BUILD_ID:buildId}
 assert.equal(releaseCompilerObservation({root,environment:{}}),false)
 const observer=releaseCompilerObservation({root,environment});await observer.configResolved()
 assert.equal(observer.apply,'build');assert.equal(observer.transform,undefined);assert.equal(observer.resolveId,undefined)
 const original=Object.freeze({code:'PARSE_ERROR',id:join(root,'web/src/sample.vue'),loc:Object.freeze({line:1,column:2})})
 assert.equal(await observer.buildEnd(original),undefined)
 const observed=await readViteDiagnostics(output,{source:metadata,buildId})
 assert.equal(observed.state,'recorded');assert.equal(observed.records[0].file,'web/src/sample.vue');assert.equal((await fs.stat(output)).mode&0o777,0o600)
 const before=await fs.readFile(output,'utf8');await observer.renderError(original);assert.equal(await fs.readFile(output,'utf8'),before)
 assert.equal((await readViteDiagnostics(output,{source:metadata,buildId:'00000000-2222-4333-8444-555555555555'})).state,'invalid')
 await fs.chmod(output,0o644);assert.equal((await readViteDiagnostics(output,{source:metadata,buildId})).state,'invalid');await fs.chmod(output,0o600)
 await fs.unlink(output);await fs.mkdir(output,{mode:0o700})
 assert.equal(await observer.buildEnd(original),undefined);assert.equal(original.code,'PARSE_ERROR')
 assert.equal((await fs.lstat(output)).isDirectory(),true)
 await fs.rmdir(output);await fs.chmod(file,0o644)
 const disabled=releaseCompilerObservation({root,environment});await disabled.configResolved();assert.equal(await disabled.buildEnd(original),undefined)
 assert.equal(await fs.lstat(output).then(()=>true,()=>false),false)
 assert.equal((await readViteDiagnostics(output,{source:metadata,buildId})).state,'missing')
})
test('compiler observation remains inventory-bound through ordinary release report publication and cleanup projection',async t=>{
 const root=await temp(t),metadata=compilerSource(),compiler=projectCompilerError({code:'UNRESOLVED_IMPORT',id:'src/sample.vue',loc:{line:3,column:0}},'build-end',{source:metadata,root})
 const evidence=releaseBuildEvidence({source:metadata,buildId,phase:'release-script',exitCode:1,compiler,cleanup:'removed'})
 const report=join(root,'report.json')
 assert.equal(await publishReleaseReport(report,{...evidence,source:metadata}),true)
 const value=JSON.parse(await fs.readFile(report,'utf8'))
 assert.deepEqual(value,evidence);assert.equal(value.compiler.records[0].file,'web/src/sample.vue');assert.equal(value.source.files,undefined)
 const withoutInventory=releaseBuildEvidence(evidence);assert.equal(withoutInventory.compiler.state,'invalid')
 assert.equal(value.exitCode,1);assert.equal(value.cleanup,'removed')
})
test('actual finish error keeps compiler inventory through scratch cleanup and the ordinary report boundary',async t=>{
 const root=await temp(t),directory=join(root,'artifact'),buildRoot=join(root,'scratch'),scratch=join(buildRoot,buildId),metadata=compilerSource()
 for(const path of [directory,buildRoot,scratch])await fs.mkdir(path,{mode:0o700})
 await fs.writeFile(join(directory,'source.json'),JSON.stringify(metadata),{mode:0o600})
 const previous=process.env.STARTER_PREVIEW_BUILD_HOME;process.env.STARTER_PREVIEW_BUILD_HOME=buildRoot
 const original=Object.assign(new Error('private compiler error'),{exitCode:41})
 try {
  const execute=async(command,args,{env}={})=>{
   if(command==='du')return Buffer.from('123 scratch')
   if(command==='bash'){
    const observer=releaseCompilerObservation({root:join(scratch,'source'),environment:env});await observer.configResolved()
    await observer.buildEnd({code:'PARSE_ERROR',id:'src/sample.vue',loc:{line:2,column:0}})
    throw original
   }
  }
  await assert.rejects(finish(directory,buildId,scratch,execute),error=>error===original)
  assert.deepEqual(original.releaseSource,metadata);assert.equal(original.releaseEvidence.compiler.records[0].file,'web/src/sample.vue');assert.equal(original.releaseEvidence.cleanup,'removed')
  assert.equal(await fs.lstat(scratch).then(()=>true,()=>false),false)
  const report=join(root,'ordinary.json')
  assert.equal(await publishReleaseReport(report,{...original.releaseEvidence,source:original.releaseSource}),true)
  const ordinary=JSON.parse(await fs.readFile(report,'utf8'))
  assert.equal(ordinary.compiler.records[0].line,2);assert.equal(ordinary.exitCode,41);assert.equal(ordinary.source.files,undefined)
  assert.doesNotMatch(JSON.stringify(ordinary),/private compiler error|artifact|scratch/)
 }finally{if(previous===undefined)delete process.env.STARTER_PREVIEW_BUILD_HOME;else process.env.STARTER_PREVIEW_BUILD_HOME=previous}
})
test('compiler private reader rejects oversized, symlink, foreign inventory and unexpected fields',async t=>{
 const root=await temp(t),metadata=compilerSource(),file=join(root,'observation.json'),compiler=projectCompilerError({code:'PARSE_ERROR',id:'src/sample.vue'},'render-error',{source:metadata,root})
 const value={format:'starter-vite-diagnostic/v1',source:{commit:metadata.commit,sourceHash:metadata.sourceHash},buildId,compiler}
 for(const mutate of [v=>v.source.commit='c'.repeat(40),v=>v.source.sourceHash='d'.repeat(64),v=>v.body='private',v=>v.compiler.records[0].file='web/src/absent.js']){
  const changed=structuredClone(value);mutate(changed);await fs.writeFile(file,JSON.stringify(changed),{mode:0o600});assert.equal((await readViteDiagnostics(file,{source:metadata,buildId})).state,'invalid')
 }
 await fs.writeFile(file,'x'.repeat(8193));assert.equal((await readViteDiagnostics(file,{source:metadata,buildId})).state,'invalid')
 await fs.writeFile(file,JSON.stringify(value));await fs.symlink(file,join(root,'link'));assert.equal((await readViteDiagnostics(join(root,'link'),{source:metadata,buildId})).state,'invalid')
})
