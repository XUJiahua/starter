#!/usr/bin/env node
import { installCancellation } from './runtime-env/core.mjs'
installCancellation()
import * as fs from 'node:fs/promises'
import { join,resolve,dirname,sep } from 'node:path'
import {loadArtifact} from './runtime-env/artifact.mjs'
import { build,replayBuild } from './runtime-env/build.mjs'
import {randomUUID} from 'node:crypto'
import { run } from './runtime-env/core.mjs'
import {releaseBuildEvidence,publishReleaseReport} from './runtime-env/release-evidence.mjs'
import { parseArgs } from 'node:util'
import { Environment, describe } from './runtime-env/environment.mjs'
let releaseCommand=['build','replay'].includes(process.argv[2]),reportPath,releaseEvidence,releaseSource
async function publishRelease(evidence){
 const written=reportPath?await publishReleaseReport(reportPath,{...evidence,...(releaseSource?{source:releaseSource}:{})}):null
 return written
}
try {
 const {values,positionals}=parseArgs({allowPositionals:true,options:{report:{type:'string'},tls:{type:'boolean'},fixture:{type:'string'},artifact:{type:'string'},source:{type:'string'},out:{type:'string'},instance:{type:'string'},'expected-allocation':{type:'string'},slot:{type:'string'},build:{type:'string'},'plan-sha':{type:'string'},dataset:{type:'string'},json:{type:'boolean'},'dry-run':{type:'boolean'},execute:{type:'boolean'}}})
 const [command]=positionals;if(positionals.length!==1)throw new Error('one command required')
 releaseCommand=['build','replay'].includes(command);reportPath=releaseCommand?values.report:undefined
 if(values.report&&!releaseCommand)throw new Error('report is only available for build or replay')
 const env=new Environment();await env.init()
 let result
 if(values.out){const destination=resolve(values.out),cwd=await fs.realpath(process.cwd());if(destination===cwd||destination.startsWith(cwd+sep)||await fs.lstat(destination).then(()=>true,()=>false)||await fs.realpath(dirname(destination))!==dirname(destination))throw new Error('export requires a new path outside source under an existing ordinary parent')}
 if(command==='build'){if(!values.source||!/^[a-f0-9]{40}$/.test(values.source)||(await run('git',['rev-parse','HEAD'])).toString().trim()!==values.source)throw new Error('build requires current exact source SHA');const dir=join(env.root,'artifacts');await fs.mkdir(dir,{recursive:true,mode:0o700});const b=await build(env.root,process.cwd(),dir,{clean:true});releaseEvidence=b.releaseEvidence;releaseSource=b.source;if(values.out)await fs.cp(join(b.directory,'release'),resolve(values.out),{recursive:true,errorOnExist:true,force:false});result={buildId:b.buildId,artifactSHA256:b.artifactSHA256,source:b.source,manifestPath:join(b.directory,'release/manifest.json')}}
 else if(command==='replay'){if(!values.artifact)throw new Error('replay requires exact artifact');const supplied=await loadArtifact(values.artifact),original=await loadArtifact(join(env.root,'artifacts',supplied.buildId,'release/manifest.json'));if(original.source.sourceHash!==supplied.source.sourceHash||original.artifactSHA256!==supplied.artifactSHA256)throw new Error('replay requires the exact registered source snapshot');const directory=join(env.root,'replays',randomUUID());await fs.mkdir(dirname(directory),{recursive:true,mode:0o700});const replay=await replayBuild(env.root,original,directory);releaseEvidence=replay.releaseEvidence;releaseSource=replay.source;result={status:'passed',buildId:replay.buildId,artifactSHA256:replay.artifactSHA256,manifestPath:join(directory,'release/manifest.json')}}
 else if(command==='status')result=(await env.status(values.instance)).map(describe)
 else if(command==='up')result=describe(await env.up({...values,...(values.artifact?{build:await loadArtifact(values.artifact,{allowDirty:true})}:{}),...(values.build?{build:undefined}:{})}))
 else if(command==='routes')result=(await env.status(values.instance)).map(d=>({instanceId:d.instanceId,upstream:d.origins.local,public:d.origins.public,status:d.readiness.public,action:'configure externally; no DNS changes performed'}))
 else if(command==='gc') {if(values.execute&&values['dry-run'])throw new Error('conflicting GC options');if(!values.execute&&!values['dry-run'])throw new Error('gc requires --dry-run or --execute');result=await env.gc({dryRun:!values.execute})}
 else {const d=await env.select(values.instance);if(command==='reset-recover')result=describe(await env.recoverReset(d.instanceId,values['plan-sha']));else if(command==='fixture-plan')result=await env.fixturePlan(d.instanceId);else if(command==='fixture-accept')result=describe(await env.acceptFixture(d.instanceId,values['plan-sha']));else if(command==='reset-plan')result=await env.resetPlan(d.instanceId,values.fixture,values.build);else if(command==='reset')result=describe(await env.reset(d.instanceId,values.fixture,values['plan-sha'],values.build));else if(command==='purge-dataset')result=await env.purgeDataset(d.instanceId,values.dataset,values['expected-allocation']);else if(command==='migrate-plan')result=await env.migrationPlan(d.instanceId,values.build);else if(command==='migrate')result=describe(await env.migrate(d.instanceId,values['plan-sha'],values.build));else if(command==='recover')result=describe(await env.recover(d.instanceId,values.build));else if(command==='refresh')result=describe(await env.refresh(d.instanceId,{buildId:values.build}));else if(command==='stop')result=describe(await env.stop(d.instanceId));else if(command==='destroy')result=await env.destroy(d.instanceId,values['expected-allocation']);else throw new Error('unknown preview command')}
 const reportWritten=releaseCommand?await publishRelease(releaseEvidence):null
 console.log(JSON.stringify({format:'starter-preview-result/v1',result,...(releaseCommand?{releaseEvidence,...(reportWritten===null?{}:{reportWritten})}:{})},null,2))
}catch(e){
 if(releaseCommand){
  releaseSource=e.releaseSource??releaseSource
  const evidence=releaseBuildEvidence({...(e.releaseEvidence??(releaseEvidence?{...releaseEvidence,phase:'export',status:'failed'}:{phase:'preflight',exitCode:e.exitCode,cleanup:'not-started'})),...(releaseSource?{source:releaseSource}:{})})
  const reportWritten=await publishRelease(evidence)
  console.log(JSON.stringify({format:'starter-preview-result/v1',status:'environment-failed',releaseEvidence:evidence,...(reportWritten===null?{}:{reportWritten})}))
 }else console.error(JSON.stringify({format:'starter-preview-result/v1',status:e.cleanupEvidencePath?'cleanup-failed':'environment-failed',error:e.message,...(e.cleanupEvidencePath?{cleanupEvidence:e.cleanupEvidencePath}:{})}))
 process.exitCode=1
}
