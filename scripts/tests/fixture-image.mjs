import {arch} from './release-fixture.mjs'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {fixtureImageSource,fixtureImageReference} from '../runtime-env/tunnel-images.mjs'
import {hash} from '../runtime-env/core.mjs'
const configFile=arch==='arm64'?'arm64-config':'config'
export async function fixture(name='postgres'){
 const directory={postgres:'postgres17',postgres16:'postgres16',keycloak:'keycloak26',browser:'playwright161'}[name],blobs={}
 for(const file of ['index',arch+'-manifest',configFile])blobs[file]=await fs.readFile(join(fixtureImageSource,'contracts/advanced',directory,file+'.json'))
 const config=JSON.parse(blobs[configFile]),reference=fixtureImageReference(name)
 let local={Id:'sha256:'+hash(blobs[configFile]),RepoDigests:[reference],Os:'linux',Architecture:arch,RootFS:{Layers:config.rootfs.diff_ids},Config:config.config}
 const calls=[],execute=async(command,args)=>{
  assert.equal(command,'docker')
  if(args[0]==='version')return Buffer.from('linux/'+arch+'\n')
  calls.push(args)
  if(args[0]==='buildx'){
   const digest=args[3].split('@sha256:')[1]
   return Object.values(blobs).find(raw=>hash(raw)===digest)||Buffer.from('mismatched remote')
  }
  assert.deepEqual(args,['image','inspect',reference])
  return Buffer.from(JSON.stringify([local]))
 }
 return {blobs,directory,reference,calls,execute,setLocal:value=>{local=value},getLocal:()=>structuredClone(local)}
}
