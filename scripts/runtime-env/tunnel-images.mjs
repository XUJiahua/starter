// Finite public images for the acceptance fixtures; no environment override,
// mutable tag execution, local-ID-as-registry-digest or private image fallback.
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {isDeepStrictEqual} from 'node:util'
import {run,hash,fail} from './core.mjs'
import {absentInspect} from './containers.mjs'
import {fileURLToPath} from 'node:url'
import {native,linuxTarget,requireNativeDocker} from './platform.mjs'

// Baseline artifacts can predate009. Their acceptance driver owns image
// provenance; it must not require009 metadata inside the old product artifact.
export const fixtureImageSource=fileURLToPath(new URL('../../',import.meta.url))

const definitions=Object.freeze({
 postgres16:{repository:'docker.io/library/postgres',directory:'postgres16',index:'ce81150802644ddfac1db4da9e63be6f2a3818aa6ee98a7a28838aeea65dc37a',
  amd64:{child:'e8a7960781a4aeb21928aa4565124f0e469bd27e0bcc4321d8b9102145312f84',config:'a026aff735540e5492c2ac4a782edd7dffa9b3b816dbda710d63b7a84f2c9b82'},
  arm64:{child:'d0205a117858d3e6cb6b6a47fa4803c92cf14c393efd26dffb5d4f989ddd968c',config:'15316c337be9290eff799ec243b007491d7602901ffc16c0428ad018f8059935'}
 },
 postgres:{repository:'docker.io/library/postgres',directory:'postgres17',index:'58b1ad1807d86ca43d0e37fded9f0a899a7ab8763fa9576a63059a52de223e1b',
  amd64:{child:'9d4105e2fcb1308961d4ee01f0ebc14fdd0497b11243982a4a0935fdb1a8f8dc',config:'41d7a92bda0ef66b5d0bb6b8d0f5b253976a9e538173596bcdb813c209faa3b5'},
  arm64:{child:'a4230815d0ed0963b4273796bd1b271c1c73db36f846c5f29d97fef63eba811e',config:'a90b2b787a20047f3f8168b5e8629320da7983336c3e94f7111892feb543c893'}
 },
 keycloak:{repository:'quay.io/keycloak/keycloak',directory:'keycloak26',index:'d4b6ba7b426d96b94d4b47d631d6eaa435c86a4857785491522aec92c51bc222',
  amd64:{child:'95de2c5998d1992acdaea863aa4c71054cce7ee2e07db80936c8785564308c4e',config:'d5fd4bf6ceebbceb33021b94df45d7f0e494bb8bde22a063138e8aa0127412d6'},
  arm64:{child:'9d684225c9a4be28edc14739cf6f087c447de8a731e7cf7b651829b7200a346b',config:'5ced314683887413597c38cffbed7f821879bfeaaf87867a7e4c5bd678acd503'}
 },
 browser:{repository:'mcr.microsoft.com/playwright',directory:'playwright161',index:'5b8f294aff9041b7191c34a4bab3ac270157a28774d4b0660e9743297b697e48',
  amd64:{child:'cf0daee9b994042e011bc29f20cdff1a9f682a039b43fcd738f7d8a9d3bcd9d6',config:'89924b46ec81c1c0eb0055a7d72790b8067a16a5d0d0512e8117a01aa4a5d7ee'},
  arm64:{child:'824f1a789072e648c62541c2cfa4479c4061a290d5c27766d67dc1dcbc19b321',config:'7e11780237209f8747e8023d2ba777723d9aba451a548bbcc0563511e28a2c9a'}
 }
})
// Docker reports the official library image using its familiar name even when
// inspect received the fully qualified reference. Accept only this fixed pin's
// exact equivalent selector; daemon failures and other selectors remain errors.
export function fixtureImageMissing(error,reference){
 const postgres=['postgres','postgres16'].map(fixtureImageReference)
 return absentInspect(error,reference,'image')||postgres.includes(reference)&&absentInspect(error,reference.slice('docker.io/library/'.length),'image')
}
export function fixtureImageReference(name){
 if(!Object.hasOwn(definitions,name))fail('unknown tunnel fixture image')
 const d=definitions[name]
 return d.repository+'@sha256:'+d[native.arch].child
}
async function readPin(source,name){
 const d=definitions[name]
 const {child,config:configDigest}=d[native.arch]
 const manifestName=native.arch+'-manifest',configName=native.arch==='amd64'?'config':'arm64-config'
 const directory=join(source,'contracts/advanced',d.directory),raw={}
 for(const [file,digest] of [['index',d.index],[manifestName,child],[configName,configDigest]]){
  raw[file]=await fs.readFile(join(directory,file+'.json'))
  if(hash(raw[file])!==digest)fail('frozen public image metadata hash mismatch')
 }
 const index=JSON.parse(raw.index),manifest=JSON.parse(raw[manifestName]),config=JSON.parse(raw[configName])
 const children=index.manifests.filter(item=>item.platform?.os==='linux'&&item.platform.architecture===native.arch&&(!item.platform.variant||native.arch==='arm64'&&item.platform.variant==='v8'))
 if(children.length!==1||children[0].digest!=='sha256:'+child||children[0].size!==raw[manifestName].length||manifest.config.digest!=='sha256:'+configDigest||manifest.config.size!==raw[configName].length||config.os!=='linux'||config.architecture!==native.arch)fail('public image platform/config chain mismatch')
 return {d,child,configDigest,config,manifestName,raw}
}

function matchLocal(name,local,{d,child,configDigest,config}){
 const reference=fixtureImageReference(name)
 const rootfsMatched=isDeepStrictEqual(local.RootFS?.Layers,config.rootfs.diff_ids)
 const fields=['Env','Entrypoint','Cmd','WorkingDir','User','ExposedPorts','Labels','StopSignal']
 // Docker API 1.48 supplies the zero value for these two omitted strings.
 // Never default an explicit image setting, an array, or another field.
 const configMatched=fields.every(key=>{
  if((key==='User'||key==='WorkingDir')&&!Object.hasOwn(config.config,key)&&local.Config[key]==='')return true
  return isDeepStrictEqual(local.Config[key]??null,config.config[key]??null)
 })
 if(!configMatched)throw Object.assign(new Error('exact public image local identity mismatch'),{code:'ERR_FIXTURE_IMAGE_CONFIG'})
 // Docker's familiar-name form for this single official library repository.
 const aliases=['postgres','postgres16'].includes(name)?[reference,reference.replace('docker.io/library/','')]:[reference]
 // Docker image stores can report an index or config identity. Keep the exact
 // identity first verified in this runner, in addition to the manifest chain.
 if(![d.index,child,configDigest].some(digest=>local.Id==='sha256:'+digest)||!local.RepoDigests?.some(value=>aliases.includes(value))||!rootfsMatched||local.Os!=='linux'||local.Architecture!==native.arch)fail('exact public image local identity mismatch')
 return {rootfsMatched,fields}
}

// Preflight is offline. Match the actual local bytes against the same frozen
// chain as the runtime. This never creates or reuses remote verification proof.
export async function checkLocalFixtureImage(reference,local){
 const name=Object.keys(definitions).find(key=>fixtureImageReference(key)===reference)
 if(!name)fail('unknown tunnel fixture image')
 matchLocal(name,local,await readPin(fixtureImageSource,name))
}

// A verifier belongs to this runner process, never to a persistent host cache.
// Each use still reads the frozen source and inspects the actual local image.
export function createFixtureImageVerifier(execute=run){
 const prepared=new Map(),localIdentities=new Map()
 return async function verifyFixtureImage(source,name){
 if(!Object.hasOwn(definitions,name))fail('unknown tunnel fixture image')
 await requireNativeDocker(execute)
 const pin=await readPin(source,name)
 const {d,child,configDigest,manifestName,raw}=pin
 // Merge concurrent preparation of the same fixed pin. A failed preparation
 // supplies no proof; a later explicit invocation must verify it again.
 let proof=prepared.get(name)
 if(!proof){
  proof=(async()=>{
   for(const [digest,file] of [[d.index,'index'],[child,manifestName]]){
    const remote=await execute('docker',['buildx','imagetools','inspect',d.repository+'@sha256:'+digest,'--raw'])
    if(remote.length>1024**2||hash(remote)!==digest||!remote.equals(raw[file]))fail('remote immutable image manifest mismatch')
   }
   return new Date().toISOString()
  })()
  prepared.set(name,proof)
  void proof.catch(()=>{if(prepared.get(name)===proof)prepared.delete(name)})
 }
 const remoteVerifiedAt=await proof
 const reference=fixtureImageReference(name)
 let local
 try{local=JSON.parse(await execute('docker',['image','inspect',reference]))[0]}catch(e){
  if(!fixtureImageMissing(e,reference))throw e
  await execute('docker',['pull','--platform',linuxTarget,reference])
  local=JSON.parse(await execute('docker',['image','inspect',reference]))[0]
 }
 const {rootfsMatched,fields}=matchLocal(name,local,pin)
 if(localIdentities.has(name)&&localIdentities.get(name)!==local.Id)fail('exact public image local identity mismatch')
 localIdentities.set(name,local.Id)
 return {reference,target:linuxTarget,imageId:local.Id,indexSHA256:d.index,childSHA256:child,configSHA256:configDigest,rootfsMatched,configFieldsMatched:fields,remoteVerifiedAt,verifiedAt:new Date().toISOString(),source:'process-prepared remote immutable manifests plus fresh local image identity and raw content-addressed config'}
 }
}
export const verifyFixtureImage=createFixtureImageVerifier()
export const verifyTunnelImage=verifyFixtureImage
