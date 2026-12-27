import * as fs from 'node:fs/promises'
import { join,dirname,resolve } from 'node:path'
import { spawn } from 'node:child_process'
import { lock, hash, uuid, run, json, fail, write, buildHome, privateRoot, home, exists } from './core.mjs'
import {isDeepStrictEqual} from 'node:util'
import {loadArtifact,recheckArtifact,assertArtifactIdentity} from './artifact.mjs'
import { snapshot,verifyFrozen,fingerprint } from './source.mjs'
import {readReleasePhases,releaseBuildEvidence} from './release-evidence.mjs'
import {readViteDiagnostics} from './vite-diagnostics.mjs'

// execute is the existing command seam; tests inject fixed failures, never a release substitute.
export async function finish(directory, buildId, scratch, execute=run) {
 let source,log,result,error,phase='dependency-install',cleanup='unknown'
 let phaseFile=join(directory,'release-phases-'+uuid()+'.jsonl')
 const compilerFile=join(directory,'vite-diagnostic-'+uuid()+'.json')
 try {
  source=await json(join(directory,'source.json'))
  log=await fs.open(join(directory,'build-'+uuid()+'.log'),'wx',0o600)
  // Fresh private per-attempt observation file; no stale/replayed phase can be adopted.
  try{await fs.writeFile(phaseFile,'',{mode:0o600,flag:'wx'})}catch{phaseFile=null}
  const inherited={...process.env};for(const key of Object.keys(inherited))if(key.startsWith('VITE_')||key.startsWith('STARTER_'))delete inherited[key]
  const env={...inherited,STARTER_SOURCE_METADATA:join(directory,'source.json'),STARTER_RELEASE_DIR:join(directory,'release'),STARTER_BUILD_ID:buildId,STARTER_RELEASE_VITE_DIAGNOSTIC:compilerFile,...(phaseFile?{STARTER_RELEASE_PHASE_FILE:phaseFile}:{})}
  for(const [stage,command,args,cwd] of [['dependency-install','corepack',['pnpm','install','--frozen-lockfile'],join(scratch,'source/web')],['lint','corepack',['pnpm','run','lint:starter'],join(scratch,'source/web')],['release-script','bash',['scripts/build-starter-release.sh'],join(scratch,'source')]]){
   phase=stage
   await execute(command,args,{cwd,env,log:log.fd})
   const size=Number((await execute('du',['-sb',scratch])).toString().split(/\s/)[0]);if(size>8*1024**3)fail('build exceeds 8GiB budget')
  }
  phase='artifact-check'
  const artifact=await loadArtifact(join(directory,'release/manifest.json'),{sourceCommit:source.commit,allowDirty:source.dirty})
  if(artifact.buildId!==buildId||!isDeepStrictEqual(artifact.source,source))fail('artifact differs from requested source or build')
  result={...artifact,directory,scratchDirectory:scratch}
  await write(join(directory,'state.json'),{...result,state:'built'})
 }catch(e){
  error=e
  try{await write(join(directory,'failure-'+uuid()+'.json'),{state:'failed',message:e.message})}catch{/* Private observation must not replace the original error. */}
 }finally{
  try{
   await log?.close()
   if(dirname(scratch)!==buildHome()||!/^[-a-f0-9]{36}$/.test(scratch.split('/').at(-1)))fail('scratch cleanup identity mismatch')
   await privateRoot(scratch);await fs.rm(scratch,{recursive:true});cleanup='removed'
  }catch(e){cleanup='failed';if(!error){error=e;phase='scratch-cleanup'}}
 }
 const evidence=releaseBuildEvidence({source,buildId,phase,exitCode:error?error.exitCode:0,script:await readReleasePhases(phaseFile),compiler:await readViteDiagnostics(compilerFile,{source,buildId}),cleanup,status:error?'failed':'passed'})
 if(error){error.releaseEvidence=evidence;error.releaseSource=source;throw error}
 return {...result,releaseEvidence:evidence}
}
export async function stateBudget(root){const s=await fs.statfs(root);if(s.type===0x1021994)fail('persistent state must be outside tmpfs; configure STARTER_PREVIEW_HOME separately from build scratch');if(s.bavail*s.bsize<5*1024**3)fail('low persistent state disk: allocation/build refused; old service preserved')}
export function checkBuildBudget(stats,{mode='tmpfs',used=0}={}){
 if(!['tmpfs','disk'].includes(mode))fail('unknown STARTER_PREVIEW_BUILD_MODE; expected tmpfs or disk')
 if(mode==='tmpfs'&&(stats.type!==0x1021994||stats.blocks*stats.bsize>8*1024**3))fail('private build directory requires a bounded tmpfs of at most 8GiB; provision externally, never use shared unbounded scratch')
 if(mode==='disk'&&(stats.type===0x1021994||stats.type===0x858458f6))fail('explicit disk build mode refuses memory filesystems')
 if(mode==='disk'&&(!Number.isFinite(used)||used>8*1024**3))fail('disk scratch exceeds 8GiB software budget')
 if(stats.bavail*stats.bsize<5*1024**3)fail('low disk: build refused; active service preserved')
}
export async function budget(directory,{stateRoot=home()}={}){
 const mode=process.env.STARTER_PREVIEW_BUILD_MODE||'tmpfs'
 if(mode==='disk'){
  const stat=await fs.lstat(directory)
  if(!stat.isDirectory()||stat.isSymbolicLink()||stat.uid!==process.getuid()||(stat.mode&0o777)!==0o700||resolve(directory)!==await fs.realpath(directory))fail('disk scratch requires private owned0700 real directory')
  const state=resolve(stateRoot),scratch=resolve(directory)
  if(state===scratch||state.startsWith(scratch+'/')||scratch.startsWith(state+'/'))fail('state and scratch must be separate directories')
 }
 const stats=await fs.statfs(directory)
 const used=mode==='disk'?Number((await run('du',['-sb','--',directory])).toString().split(/\s/)[0]):0
 checkBuildBudget(stats,{mode,used})
}

export async function build(root,worktree,directory,{clean=false}={}){
 return lock(join(buildHome(),'build.lock'),async()=>{
  await stateBudget(root)
  const scratchRoot=buildHome();await budget(scratchRoot);await privateRoot(scratchRoot)
  const buildId=uuid(),dir=join(directory,buildId),scratch=join(scratchRoot,buildId);await fs.mkdir(dir,{mode:0o700});await fs.mkdir(scratch,{mode:0o700})
  let phase='snapshot',source,primaryError
  await write(join(dir,'state.json'),{buildId,state:'building',phase,scratchDirectory:scratch,createdAt:new Date().toISOString()})
  try{
   const attempt={commit:(await run('git',['rev-parse','HEAD'],{cwd:worktree})).toString().trim(),sourceHash:null,scope:'inventory pending'};await write(join(dir,'source-attempt.json'),attempt)
   await write(join(dir,'source-attempt.json'),{...attempt,...await fingerprint(worktree),scope:'inventory read; snapshot not yet accepted'})
   source=await snapshot(worktree,join(scratch,'source'),{clean})
   // Preserve exact source bytes and final artifacts outside volatile build scratch.
   await fs.cp(join(scratch,'source'),join(dir,'source'),{recursive:true,errorOnExist:true,force:false})
   await write(join(dir,'source.json'),source)
   phase='commands';await write(join(dir,'state.json'),{buildId,state:'building',phase,source,scratchDirectory:scratch})
   return await finish(dir,buildId,scratch)
  }catch(error){
   primaryError=error
   error.releaseSource??=source
   error.releaseEvidence??=releaseBuildEvidence({source,buildId,phase,exitCode:error.exitCode})
   try{
    const failure=uuid(),raw=String(error.cause||error.stack);await fs.writeFile(join(dir,'failure-'+failure+'.log'),raw,{mode:0o600,flag:'wx'});await write(join(dir,'failure-'+failure+'.json'),{state:'failed',phase,error:error.message,rawSHA256:hash(raw)})
    if(phase==='snapshot'&&await fs.lstat(join(scratch,'source')).then(()=>true,()=>false))await fs.cp(join(scratch,'source'),join(dir,'partial-source'),{recursive:true,errorOnExist:true,force:false})
   }catch{/* Private diagnostics must not mask the build failure. */}
   throw error
  }finally{
   let cleanup='removed'
   try{if(await fs.lstat(scratch).then(()=>true,()=>false)){await privateRoot(scratch);await fs.rm(scratch,{recursive:true})}}
   catch(error){cleanup='failed';if(!primaryError)throw error}
   if(primaryError)primaryError.releaseEvidence=releaseBuildEvidence({...primaryError.releaseEvidence,source:primaryError.releaseSource??source,cleanup})
  }
 })
}
async function checkedRegistration(directory,buildId,state,options){
 if(state.state!=='built'||state.buildId!==buildId||state.directory!==directory||
    state.releaseDirectory!==join(directory,'release'))fail('retained build identity mismatch')
 return recheckArtifact(state,options)
}

export async function registeredBuild(directory,buildId,options){
 return checkedRegistration(directory,buildId,await json(join(directory,'state.json')),options)
}

export async function resumeBuild(root,directory,buildId){
 if(!/^[a-f0-9-]{36}$/.test(buildId))fail('invalid build ID')
 return lock(join(buildHome(),'build.lock'),async()=>{
  const state=await json(join(directory,'state.json')),scratch=state.scratchDirectory
  if(state.state==='built')return checkedRegistration(directory,buildId,state,{allowDirty:true})
  if(state.state!=='building'||state.phase!=='commands'||state.buildId!==buildId||
     scratch!==join(buildHome(),buildId)||!isDeepStrictEqual(state.source,await json(join(directory,'source.json')))){
   fail('resume build identity mismatch')
  }
  await budget(buildHome())
  await verifyFrozen(join(directory,'source'),state.source)
  if(!await exists(scratch)){
   await fs.mkdir(scratch,{mode:0o700})
   await fs.cp(join(directory,'source'),join(scratch,'source'),{recursive:true,errorOnExist:true,force:false})
  }
  await privateRoot(scratch)
  await verifyFrozen(join(scratch,'source'),state.source)
  if(await exists(join(directory,'release')))await fs.rename(join(directory,'release'),join(directory,'release-failed-'+uuid()))
  return finish(directory,buildId,scratch)
 })
}

export async function replayBuild(root,supplied,directory){
 return lock(join(buildHome(),'build.lock'),async()=>{
  const checked=await recheckArtifact(supplied)
  const original=await registeredBuild(join(root,'artifacts',checked.buildId),checked.buildId)
  assertArtifactIdentity(original,checked)
  await stateBudget(root);await budget(buildHome())
  await verifyFrozen(join(original.directory,'source'),checked.source)
  const scratch=join(buildHome(),uuid());await fs.mkdir(scratch,{mode:0o700});await fs.mkdir(directory,{mode:0o700})
  await fs.cp(join(original.directory,'source'),join(scratch,'source'),{recursive:true,errorOnExist:true,force:false})
  await fs.cp(join(original.directory,'source'),join(directory,'source'),{recursive:true,errorOnExist:true,force:false});await write(join(directory,'source.json'),checked.source)
  const replay=await finish(directory,checked.buildId,scratch)
  if(!isDeepStrictEqual(checked.manifest,replay.manifest)||
     !(await fs.readFile(join(original.directory,'release/SHA256SUMS'))).equals(await fs.readFile(join(directory,'release/SHA256SUMS')))){const error=new Error('replayed frozen source/build metadata produced different release hashes');error.releaseEvidence=releaseBuildEvidence({...replay.releaseEvidence,source:replay.source,phase:'replay-compare',status:'failed'});error.releaseSource=replay.source;throw error}
  return replay
 })
}
