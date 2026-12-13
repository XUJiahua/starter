import test from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {tmpdir} from 'node:os'
import {join,resolve} from 'node:path'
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
  for(const mode of ['missing','invalid']){
   const directory=join(root,mode),scratch=join(buildRoot,buildId);await fs.mkdir(directory,{mode:0o700});await fs.mkdir(scratch,{mode:0o700});await fs.writeFile(join(directory,'source.json'),JSON.stringify(source),{mode:0o600})
   const execute=async(command,args,options)=>{
    if(command==='du')return Buffer.from('123 scratch')
    if(command==='bash'){
     await fs.mkdir(options.env.STARTER_RELEASE_DIR,{mode:0o700});await fs.writeFile(join(options.env.STARTER_RELEASE_DIR,'manifest.json'),'{"files":{}}',{mode:0o600})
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
