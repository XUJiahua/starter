#!/usr/bin/env node
import * as fs from 'node:fs/promises'
import {dirname,join} from 'node:path'
import {parseArgs} from 'node:util'
import {fingerprint} from './runtime-env/source.mjs'
import {requireNativeLinux} from './runtime-env/platform.mjs'
import {loadArtifact} from './runtime-env/artifact.mjs'
const {values,positionals}=parseArgs({allowPositionals:true,options:{production:{type:'boolean'},'restore-modes':{type:'boolean'},source:{type:'string'},repo:{type:'string'}}})
if(positionals.length!==1)throw new Error('one manifest path required')
requireNativeLinux()
const options={sourceCommit:values.source,production:values.production}
if(values.production&&(!/^[0-9a-f]{40}$/.test(values.source)||values['restore-modes']||values.repo))throw Error('production requires --source SHA and preserved archive permissions')
const artifact=await loadArtifact(positionals[0],{...options,ignoreModes:values['restore-modes']})
if(values['restore-modes']){
 if(!artifact.manifest.modes)throw new Error('manifest has no file modes')
 for(const [name,mode] of Object.entries(artifact.manifest.modes))await fs.chmod(join(dirname(positionals[0]),name),mode)
}
if(values.repo){
 const actual=await fingerprint(values.repo),source=artifact.source
 const bytes=files=>files.map(({mode,...file})=>file)
 if(!Array.isArray(source.files)||JSON.stringify(bytes(actual.files))!==JSON.stringify(bytes(source.files)))throw Error('prepared checkout differs from artifact Source')
 for(const file of source.files){
  if(![0o600,0o644,0o700,0o755].includes(file.mode))throw Error('unexpected Source mode')
  await fs.chmod(join(values.repo,file.path),file.mode)
 }
 if((await fingerprint(values.repo)).sourceHash!==source.sourceHash)throw Error('prepared Source mode/hash mismatch')
}
if(values.repo||values['restore-modes'])await loadArtifact(positionals[0],options)
console.log(JSON.stringify({status:'passed',target:artifact.manifest.target,buildId:artifact.buildId,sourceCommit:artifact.source.commit,sourceHash:artifact.source.sourceHash,artifactSHA256:artifact.artifactSHA256}))
