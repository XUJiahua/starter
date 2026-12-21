// Finite public images for the acceptance fixtures; no environment override,
// mutable tag execution, local-ID-as-registry-digest or private image fallback.
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {isDeepStrictEqual} from 'node:util'
import {run,hash,fail} from './core.mjs'
import {absentInspect} from './containers.mjs'
import {fileURLToPath} from 'node:url'

// Baseline artifacts can predate009. Their acceptance driver owns image
// provenance; it must not require009 metadata inside the old product artifact.
export const fixtureImageSource=fileURLToPath(new URL('../../',import.meta.url))

const definitions=Object.freeze({
 postgres16:{repository:'docker.io/library/postgres',directory:'postgres16',index:'ce81150802644ddfac1db4da9e63be6f2a3818aa6ee98a7a28838aeea65dc37a',child:'e8a7960781a4aeb21928aa4565124f0e469bd27e0bcc4321d8b9102145312f84',config:'a026aff735540e5492c2ac4a782edd7dffa9b3b816dbda710d63b7a84f2c9b82'},
 postgres:{repository:'docker.io/library/postgres',directory:'postgres17',index:'58b1ad1807d86ca43d0e37fded9f0a899a7ab8763fa9576a63059a52de223e1b',child:'9d4105e2fcb1308961d4ee01f0ebc14fdd0497b11243982a4a0935fdb1a8f8dc',config:'41d7a92bda0ef66b5d0bb6b8d0f5b253976a9e538173596bcdb813c209faa3b5'},
 keycloak:{repository:'quay.io/keycloak/keycloak',directory:'keycloak26',index:'d4b6ba7b426d96b94d4b47d631d6eaa435c86a4857785491522aec92c51bc222',child:'95de2c5998d1992acdaea863aa4c71054cce7ee2e07db80936c8785564308c4e',config:'d5fd4bf6ceebbceb33021b94df45d7f0e494bb8bde22a063138e8aa0127412d6'},
 browser:{repository:'mcr.microsoft.com/playwright',directory:'playwright161',index:'5b8f294aff9041b7191c34a4bab3ac270157a28774d4b0660e9743297b697e48',child:'cf0daee9b994042e011bc29f20cdff1a9f682a039b43fcd738f7d8a9d3bcd9d6',config:'89924b46ec81c1c0eb0055a7d72790b8067a16a5d0d0512e8117a01aa4a5d7ee',executeChild:true}
})
// Docker reports the official library image using its familiar name even when
// inspect received the fully qualified reference. Accept only this fixed pin's
// exact equivalent selector; daemon failures and other selectors remain errors.
export function fixtureImageMissing(error,reference){
 const postgres=[definitions.postgres,definitions.postgres16].map(d=>d.repository+'@sha256:'+d.index)
 return absentInspect(error,reference,'image')||postgres.includes(reference)&&absentInspect(error,reference.slice('docker.io/library/'.length),'image')
}
export function fixtureImageReference(name){
 const d=definitions[name];if(!d)fail('unknown tunnel fixture image')
 return d.repository+'@sha256:'+(d.executeChild?d.child:d.index)
}
// A verifier belongs to this runner process, never to a persistent host cache.
// Each use still reads the frozen source and inspects the actual local image.
export function createFixtureImageVerifier(execute=run){
 const prepared=new Map(),localIdentities=new Map()
 return async function verifyFixtureImage(source,name){
 const d=definitions[name];if(!d)fail('unknown tunnel fixture image')
 const directory=join(source,'contracts/advanced',d.directory),raw={}
 for(const [file,digest] of [['index',d.index],['amd64-manifest',d.child],['config',d.config]]){
  raw[file]=await fs.readFile(join(directory,file+'.json'))
  if(hash(raw[file])!==digest)fail('frozen public image metadata hash mismatch')
 }
 const index=JSON.parse(raw.index),manifest=JSON.parse(raw['amd64-manifest']),config=JSON.parse(raw.config)
 const children=index.manifests.filter(item=>item.platform?.os==='linux'&&item.platform?.architecture==='amd64'&&!item.platform?.variant)
 if(children.length!==1||children[0].digest!=='sha256:'+d.child||children[0].size!==raw['amd64-manifest'].length||manifest.config.digest!=='sha256:'+d.config||manifest.config.size!==raw.config.length||config.os!=='linux'||config.architecture!=='amd64')fail('public image platform/config chain mismatch')
 // Merge concurrent preparation of the same fixed pin. A failed preparation
 // supplies no proof; a later explicit invocation must verify it again.
 let proof=prepared.get(name)
 if(!proof){
  proof=(async()=>{
   for(const [digest,file] of [[d.index,'index'],[d.child,'amd64-manifest']]){
    const remote=await execute('docker',['buildx','imagetools','inspect',d.repository+'@sha256:'+digest,'--raw'])
    if(remote.length>1024**2||hash(remote)!==digest||!remote.equals(raw[file]))fail('remote immutable image manifest mismatch')
   }
   return new Date().toISOString()
  })()
  prepared.set(name,proof)
  void proof.catch(()=>{if(prepared.get(name)===proof)prepared.delete(name)})
 }
 const remoteVerifiedAt=await proof
 const reference=d.repository+'@sha256:'+(d.executeChild?d.child:d.index)
 let local
 try{local=JSON.parse(await execute('docker',['image','inspect',reference]))[0]}catch(e){
  if(!fixtureImageMissing(e,reference))throw e
  await execute('docker',['pull','--platform','linux/amd64',reference])
  local=JSON.parse(await execute('docker',['image','inspect',reference]))[0]
 }
 const rootfsMatched=isDeepStrictEqual(local.RootFS?.Layers,config.rootfs.diff_ids)
 const fields=['Env','Entrypoint','Cmd','WorkingDir','User','ExposedPorts','Labels','StopSignal']
 const configMatched=fields.every(key=>isDeepStrictEqual(local.Config[key]??null,config.config[key]??null))
 // Docker's familiar-name form for this single official library repository.
 const aliases=['postgres','postgres16'].includes(name)?[reference,reference.replace('docker.io/library/','')]:[reference]
 // Docker image stores can report an index or config identity. Keep the exact
 // identity first verified in this runner, in addition to the manifest chain.
 if(!/^sha256:[a-f0-9]{64}$/.test(local.Id||'')||localIdentities.has(name)&&localIdentities.get(name)!==local.Id||!local.RepoDigests?.some(value=>aliases.includes(value))||!rootfsMatched||!configMatched||local.Os!=='linux'||local.Architecture!=='amd64')fail('exact public image local identity mismatch')
 localIdentities.set(name,local.Id)
 return {reference,imageId:local.Id,indexSHA256:d.index,childSHA256:d.child,configSHA256:d.config,rootfsMatched,configFieldsMatched:fields,remoteVerifiedAt,verifiedAt:new Date().toISOString(),source:'process-prepared remote immutable manifests plus fresh local image identity and raw content-addressed config'}
 }
}
export const verifyFixtureImage=createFixtureImageVerifier()
export const verifyTunnelImage=verifyFixtureImage
