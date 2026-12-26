import {arch,foreign} from './tests/release-fixture.mjs'
import verifier from './runtime-env/browser-apt-verify.cjs'
const configFile=arch==='arm64'?'arm64-config':'config'
import {test} from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {tmpdir} from 'node:os'
import {createFixtureImageVerifier,fixtureImageSource,fixtureImageReference} from './runtime-env/tunnel-images.mjs'
import {hash} from './runtime-env/core.mjs'

async function fixture(name='postgres'){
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

test('runner preparation verifies remote once; every allocation rechecks its local image',async()=>{
 const f=await fixture(),verify=createFixtureImageVerifier(f.execute)
 const prepared=await verify(fixtureImageSource,'postgres')
 for(let n=0;n<3;n++){
  const actual=await verify(fixtureImageSource,'postgres')
  assert.equal(actual.imageId,prepared.imageId);assert.equal(actual.remoteVerifiedAt,prepared.remoteVerifiedAt)
 }
 assert.equal(f.calls.filter(args=>args[0]==='buildx').length,2)
 assert.equal(f.calls.filter(args=>args[0]==='image').length,4)
 assert.ok(prepared.remoteVerifiedAt)
 const good=f.getLocal()
 for(const drift of [{Id:'sha256:'+'0'.repeat(64)},{RepoDigests:[]},{RootFS:{Layers:[]}},{Config:{...good.Config,User:'foreign'}},{Architecture:foreign}]){
  f.setLocal({...good,...drift})
  await assert.rejects(verify(fixtureImageSource,'postgres'),/local identity mismatch/)
 }
 assert.equal(f.calls.filter(args=>args[0]==='buildx').length,2)
})

test('Docker API 1.48 materializes only absent User and WorkingDir as empty strings',async()=>{
 for(const name of ['browser','postgres','postgres16','keycloak']){
  const f=await fixture(name),verify=createFixtureImageVerifier(f.execute)
  const good=f.getLocal(),config={User:'',WorkingDir:'',...good.Config}
  f.setLocal({...good,Config:config})
  assert.equal((await verify(fixtureImageSource,name)).imageId,good.Id)
  for(const [key,value] of [['User',config.User?'':'root'],['WorkingDir',config.WorkingDir?'':'/tmp'],['Env',[]],['Entrypoint',['sh']],['StopSignal','']]){
   f.setLocal({...good,Config:{...config,[key]:value}})
   await assert.rejects(verify(fixtureImageSource,name),/local identity mismatch/)
  }
 }
})

test('prepared proof never skips frozen source metadata verification',async t=>{
 const f=await fixture(),verify=createFixtureImageVerifier(f.execute)
 await verify(fixtureImageSource,'postgres')
 const root=await fs.mkdtemp(join(tmpdir(),'fixture-image-source-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const dir=join(root,'contracts/advanced',f.directory);await fs.mkdir(dir,{recursive:true})
 for(const [file,raw]of Object.entries(f.blobs))await fs.writeFile(join(dir,file+'.json'),raw)
 await verify(root,'postgres')
 await fs.appendFile(join(dir,configFile+'.json'),' ')
 await assert.rejects(verify(root,'postgres'),/metadata hash mismatch/)
 assert.equal(f.calls.filter(args=>args[0]==='buildx').length,2)
})

test('concurrent preparation shares only completed remote proof, not local inspection',async()=>{
 const f=await fixture();let release,arrived
 const held=new Promise(resolve=>{release=resolve}),started=new Promise(resolve=>{arrived=resolve})
 const verify=createFixtureImageVerifier(async(command,args)=>{
  if(args[0]==='buildx'){arrived();await held}
  return f.execute(command,args)
 })
 const first=verify(fixtureImageSource,'postgres');await started
 const second=verify(fixtureImageSource,'postgres');release()
 await Promise.all([first,second])
 assert.equal(f.calls.filter(args=>args[0]==='buildx').length,2)
 assert.equal(f.calls.filter(args=>args[0]==='image').length,2)
})

test('failed or mismatched remote preparation is not accepted or retained as success',async()=>{
 for(const failure of ['network','bytes']){
  const f=await fixture();let fail=true
  const verify=createFixtureImageVerifier((command,args)=>{
   if(fail&&args[0]==='buildx'){fail=false;if(failure==='network')throw Error('registry unavailable');return Buffer.from('different manifest')}
   return f.execute(command,args)
  })
  await assert.rejects(verify(fixtureImageSource,'postgres'),failure==='network'?/registry unavailable/:/remote immutable/)
  assert.equal(f.calls.length,0)
  await verify(fixtureImageSource,'postgres')
  assert.equal(f.calls.filter(args=>args[0]==='buildx').length,2)
 }
})

test('new runner and different fixed image cannot borrow another preparation',async()=>{
 const pg=await fixture(),browser=await fixture('browser')
 const execute=(command,args)=>(args.includes(pg.reference)||args.some(arg=>arg.startsWith('docker.io/library/postgres@'))?pg:browser).execute(command,args)
 const verify=createFixtureImageVerifier(execute)
 await verify(fixtureImageSource,'postgres');await verify(fixtureImageSource,'browser')
 await createFixtureImageVerifier(execute)(fixtureImageSource,'postgres')
 assert.equal(pg.calls.filter(args=>args[0]==='buildx').length,4)
 assert.equal(browser.calls.filter(args=>args[0]==='buildx').length,2)
 await assert.rejects(verify(fixtureImageSource,'unknown'),/unknown tunnel fixture/)
})

test('Docker index identities remain valid but cached preparation cannot hide local inspection failure',async()=>{
 const f=await fixture();f.setLocal({...f.getLocal(),Id:'sha256:'+hash(f.blobs.index)})
 let offline=false;const sentinel=Error('Docker daemon unavailable')
 const verify=createFixtureImageVerifier((command,args)=>{
  if(offline&&args[0]==='image')throw sentinel
  return f.execute(command,args)
 })
 assert.equal((await verify(fixtureImageSource,'postgres')).imageId,'sha256:'+hash(f.blobs.index))
 offline=true
 await assert.rejects(verify(fixtureImageSource,'postgres'),error=>error===sentinel)
 assert.equal(f.calls.filter(args=>args[0]==='buildx').length,2)
})

test('native image selectors and NSS pins identify exact platform children, never an index',async()=>{
 assert.equal(fixtureImageReference('browser'),verifier.pins.image)
 for(const key of ['postgres16','postgres','keycloak','browser']){
  const f=await fixture(key),verify=createFixtureImageVerifier(f.execute)
  const proof=await verify(fixtureImageSource,key)
  assert.equal(proof.target,'linux/'+arch)
  assert.ok(proof.reference.endsWith('@sha256:'+hash(f.blobs[arch+'-manifest'])))
  const config=JSON.parse(f.blobs[configFile])
  assert.equal(config.architecture,arch)
  assert.equal(proof.configSHA256,hash(f.blobs[configFile]))
  const opposite=await fs.readFile(join(fixtureImageSource,'contracts/advanced',f.directory,foreign+'-manifest.json'))
  assert.notEqual(proof.childSHA256,hash(opposite))
  f.setLocal({...f.getLocal(),Id:'sha256:'+hash(opposite)})
  await assert.rejects(createFixtureImageVerifier(f.execute)(fixtureImageSource,key),/local identity mismatch/)
 }
})

test('a foreign Docker server is refused before registry reads or image execution',async()=>{
 const calls=[]
 const verify=createFixtureImageVerifier(async(command,args)=>{calls.push(args);return 'linux/'+foreign})
 await assert.rejects(verify(fixtureImageSource,'postgres16'),/Docker must match native/)
 assert.deepEqual(calls,[['version','--format','{{.Server.Os}}/{{.Server.Arch}}']])
})
