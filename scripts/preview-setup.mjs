#!/usr/bin/env node
// Probes never download. Image and dependency preparation are separate, explicit opt-ins.
import { parseArgs } from 'node:util'
import {availableParallelism} from 'node:os'
import {dependencyEnvironment,warmDependencies,withDependencyHome} from './runtime-env/warm-dependencies.mjs'
import * as fs from 'node:fs/promises'
import {resolve,join,dirname,delimiter} from 'node:path'
import {pathToFileURL} from 'node:url'
import { home,buildHome,privateRoot,run,installCancellation,uuid } from './runtime-env/core.mjs'
import { budget,stateBudget } from './runtime-env/build.mjs'
import {checkNativeBrowserTemp} from './runtime-env/native-browser-temp.mjs'
import {selectSuites,suites} from './runtime-env/suites.mjs'
import {absentInspect} from './runtime-env/containers.mjs'
import {linuxTarget,native,requireNativeDocker} from './runtime-env/platform.mjs'
import {fixtureImageReference,fixtureImageMissing,checkLocalFixtureImage} from './runtime-env/tunnel-images.mjs'
import {isTunnelSuite,tunnelProfile} from './runtime-env/tunnel-profile.mjs'

// Only this producer can associate a finite observation with its original error.
// Neither an error's message nor caller-supplied metadata is a public classifier.
const imageFailures=new WeakMap(),imageKeys=new Map([
 [fixtureImageReference('postgres16'),'postgres16'],
 [fixtureImageReference('postgres'),'postgres17'],[fixtureImageReference('keycloak'),'keycloak']
])
const domNameGetter=Object.getOwnPropertyDescriptor(DOMException.prototype,'name').get
function domName(value){
 try{if(Object.getPrototypeOf(value)===DOMException.prototype)return Reflect.apply(domNameGetter,value,[])}catch{/* Unknown error objects are not coerced. */}
}
function imageFailure(error,image,operation,cause,signal,parentSignal){
 let exitCode=null
 try{const value=Object.getOwnPropertyDescriptor(cause,'exitCode')?.value;if(Number.isInteger(value)&&value>0&&value<=255)exitCode=value}catch{/* Accessors and unknown objects supply no exit proof. */}
 const reason=signal?.aborted?domName(signal.reason):null,causeName=domName(cause)
 const outcome=parentSignal?.aborted||reason==='AbortError'||causeName==='AbortError'?'cancelled':reason==='TimeoutError'||causeName==='TimeoutError'?'timeout':exitCode!==null?'nonzero-exit':'unknown'
 imageFailures.set(error,{imageKey:imageKeys.get(image)||null,operation,outcome,exitCode})
}
export function imagePreparationFailure(error){const value=imageFailures.get(error);return value?{...value}:null}

export function requiredImages(raw){
 const selected=selectSuites(raw),images=new Set()
 for(const name of selected){
  if(isTunnelSuite(name)){for(const key of tunnelProfile(name).images)images.add(fixtureImageReference(key));continue}
  if(name==='tunnel-restore'){images.add(fixtureImageReference('postgres'));continue}
  if(name!=='smoke'&&(suites[name]?.kind==='artifact'||name.startsWith('module:')))images.add(fixtureImageReference('postgres16'))
  if(name==='oidc')images.add(fixtureImageReference('keycloak'))
 }
 return [...images]
}
export async function checkImages(raw,{prepare=false,execute=run,signal,log,check=async()=>{}}={}){
 const result=[]
 for(const image of requiredImages(raw)){
  await check()
  let inspectSignal
  const inspect=async()=>{inspectSignal=AbortSignal.any([...(signal?[signal]:[]),AbortSignal.timeout(15000)]);return JSON.parse(await execute('docker',['image','inspect',image],{signal:inspectSignal}))[0]}
  let info,prepared=false
  try{info=await inspect()}catch(error){
   if(!absentInspect(error,image,'image')&&!fixtureImageMissing(error,image))throw new Error('image inspection failed: '+image,{cause:error})
   if(!prepare)throw new Error('required image missing: '+image+'; explicitly run preview-setup --suite SELECTION --prepare-images')
   let operation='pull',pullSignal
   try{pullSignal=AbortSignal.any([...(signal?[signal]:[]),AbortSignal.timeout(120000)]);await execute('docker',['pull','--platform',linuxTarget,image],{...(log!==undefined?{log}:{}),signal:pullSignal});operation='post-pull-inspect';info=await inspect();prepared=true}
   catch(cause){const error=new Error('bounded image preparation failed: '+image,{cause});imageFailure(error,image,operation,cause,operation==='pull'?pullSignal:inspectSignal,signal);throw error}
  }
  if(!info?.Id){const error=new Error('image inspection returned no identity: '+image);if(prepared)imageFailure(error,image,'post-pull-inspect',null,inspectSignal,signal);throw error}
  await check()
  if(info.Os!=='linux'||info.Architecture!==native.arch){
   const error=Error('image must match native '+linuxTarget)
   if(prepared)imageFailure(error,image,'post-pull-inspect',null,inspectSignal,signal)
   throw error
  }
  try{await checkLocalFixtureImage(image,info)}
  catch(cause){
   const error=Error('pinned local image identity mismatch: '+image,{cause})
   if(prepared)imageFailure(error,image,'post-pull-inspect',null,inspectSignal,signal)
   throw error
  }
  result.push({reference:image,imageId:info.Id})
 }
 return result
}
const validGo=go=>/^go version go1\.(?:27\.(?:[2-9]|[1-9]\d+)|(?:2[89]|[3-9]\d)\.\d+)\b/.test(go)
// Probe only installed executables. Keep build-time toolchain selection unchanged.
export async function probeToolchains({execute=run,signal,environment=process.env}={}){
 signal?.throwIfAborted()
 const env={...environment,GOTOOLCHAIN:'local',GOPROXY:'off',GOSUMDB:'off',COREPACK_ENABLE_NETWORK:'0',COREPACK_ENABLE_AUTO_PIN:'0',COREPACK_ENABLE_DOWNLOAD_PROMPT:'0'}
 const server=new URL('../server/',import.meta.url),options={env,signal,cwd:server}
 let path=env.PATH,go=(await execute('go',['version'],options)).toString().trim()
 if(!validGo(go)){
  const [cache,os,arch]=(await execute('go',['env','GOMODCACHE','GOHOSTOS','GOHOSTARCH'],options)).toString().trim().split('\n')
  const required=(await fs.readFile(new URL('../server/go.mod',import.meta.url),'utf8')).match(/^go\s+(\d+\.\d+\.\d+)$/m)?.[1]
  if(!required||!cache||!os||!arch)throw new Error('cannot locate installed project Go toolchain; probe will not install/download')
  const executable=join(cache,'golang.org/toolchain@v0.0.1-go'+required+'.'+os+'-'+arch,'bin/go')
  try{await fs.access(executable,fs.constants.X_OK)}catch{throw new Error('project Go toolchain not installed locally; prepare it explicitly before verification (probe will not install/download)')}
  path=dirname(executable)+delimiter+env.PATH
  go=(await execute('go',['version'],{...options,env:{...env,PATH:path}})).toString().trim()
 }
 const pnpmOptions={env,signal,cwd:new URL('../web/',import.meta.url)}
 let pnpm
 try{pnpm=(await execute('pnpm',['--version'],pnpmOptions)).toString().trim()}
 catch(error){signal?.throwIfAborted();if(error.code!=='ENOENT'||error.syscall!=='spawn pnpm')throw error}
 if(pnpm!=='10.34.8'){signal?.throwIfAborted();pnpm=(await execute('corepack',['pnpm','--version'],pnpmOptions)).toString().trim()}
 signal?.throwIfAborted()
 if(!/^v24\./.test(process.version)||pnpm!=='10.34.8'||!validGo(go))throw new Error('requires locally installed Node24, pnpm10.34.8 and Go1.27.2+; probe will not install/download')
 return {go,pnpm,path}
}
async function resources(scratch){
 const read=async name=>{
  try{return (await fs.readFile('/sys/fs/cgroup/'+name,'utf8')).trim()}catch{return null}
 }
 const stats=await fs.statfs(scratch)
 const [quota,period]=(await read('cpu.max')||'').split(' ').map(Number)
 const memory=Number(await read('memory.max'))
 const cpus=availableParallelism()
 return {cpus:quota>0&&period>0?Math.min(cpus,Math.max(1,Math.floor(quota/period))):cpus,
  memoryLimitMiB:memory>0?Math.floor(memory/2**20):null,scratchFreeMiB:Math.floor(stats.bavail*stats.bsize/2**20)}
}

export async function setup({root=home(),suite,budgetOnly=false,prepareImages=false,warm=false,httpDemo=false,signal}={}){
 const start=performance.now()
 if(prepareImages&&(!suite||budgetOnly))throw Error('image preparation requires an explicit suite and full setup')
 if(budgetOnly&&(warm||httpDemo||suite))throw Error('budget-only cannot select suites, additional tools or preparation')
 const selected=suite===undefined?[]:selectSuites(suite)
 root=resolve(root)
 const execute=(command,args,options={})=>run(command,args,{...options,stateRoot:root})
 const checks=[]
 await fs.lstat(root);await privateRoot(root);await stateBudget(root)
 if(selected.some(name=>suites[name]?.kind==='dev-fixture')){
  const temp=await checkNativeBrowserTemp(root)
  checks.push('native browser temp socket path '+Buffer.byteLength(temp)+'/60 bytes')
 }
 const scratch=buildHome();await fs.lstat(scratch);await privateRoot(scratch);await budget(scratch,{stateRoot:root})
 checks.push('private owned state; separate build '+(process.env.STARTER_PREVIEW_BUILD_MODE||'tmpfs')+' <=8GiB '+(process.env.STARTER_PREVIEW_BUILD_MODE==='disk'?'software budget (not quota); ':'')+'>=5GiB free')
 let images=[],dependencies,capacity
 const check=async()=>{await stateBudget(root);await budget(scratch,{stateRoot:root})}
 if(!budgetOnly){
  const bounded={signal:AbortSignal.any([...(signal?[signal]:[]),AbortSignal.timeout(15000)])}
  for(const [name,args] of [['node',['--version']],['flock',['--version']],['docker',['version','--format','{{.Server.Version}}']],['python3',['--version']],['tar',['--version']],['openssl',['version']],['curl',['--version']]]){const raw=(await execute(name,args,bounded)).toString().split('\n')[0];checks.push(name+': '+raw)}
  // The offline version check needs no login profile either. Only the
  // explicit warm path selects the public-cache environment.
  const probe=environment=>probeToolchains({execute,signal:bounded.signal,environment})
  const tools=warm?await withDependencyHome(scratch,dir=>probe(dependencyEnvironment(dir))):await probe()
  const {go,pnpm}=tools
  await requireNativeDocker(execute,bounded)
  if(!go.endsWith(' '+linuxTarget))throw Error('Go must match native '+linuxTarget)
  checks.push('native '+linuxTarget,go,'pnpm '+pnpm)
  capacity=await resources(scratch)
  const dockerTool=async(args,requirement)=>{
   try{return (await execute('docker',args,bounded)).toString().trim()}
   catch(cause){bounded.signal.throwIfAborted();throw Error(requirement,{cause})}
  }
  if((suite&&requiredImages(suite).length)||httpDemo){
   const buildx=(await dockerTool(['buildx','version'],'Docker buildx required for pinned images')).match(/\bv?\d+\.\d+\.\d+/)?.[0]
   if(!buildx)throw Error('Docker buildx required for pinned images')
   checks.push('buildx '+buildx)
  }
  if(httpDemo){
   const compose=await dockerTool(['compose','version','--short'],'Docker Compose v2+ required for HTTP demo')
   if(!/^v?(?:[2-9]|\d{2,})\.\d+\.\d+[\w.+-]*$/.test(compose))throw Error('Docker Compose v2+ required for HTTP demo')
   checks.push('compose '+compose)
  }
  if(suite){
   let log
   const path=prepareImages?join(root,'image-prepare-'+uuid()+'.log'):null
   try{if(path)log=await fs.open(path,'wx',0o600);images=await checkImages(suite,{prepare:prepareImages,execute,signal,log:log?.fd,check})}
   catch(error){if(path)error.evidence=path;throw error}
   finally{await log?.close()}
   if(path)checks.push('private image preparation log: '+path)
  }
  if(warm)dependencies=await warmDependencies({root,scratch,tools,execute,signal,check})
 }
 return {format:'starter-preview-setup/v1',status:'passed',root,checks,images,
  ...(!budgetOnly?{target:linuxTarget,capacity,dependencies,durationMs:Math.round(performance.now()-start)}:{})}
}
async function main(){
 const {values}=parseArgs({options:{home:{type:'string'},json:{type:'boolean'},'build-home':{type:'string'},'budget-only':{type:'boolean'},suite:{type:'string'},'prepare-images':{type:'boolean'},warm:{type:'boolean'},'http-demo':{type:'boolean'}}})
 if(values['build-home'])process.env.STARTER_PREVIEW_BUILD_HOME=values['build-home']
 const root=values.home||home()
 try{
  console.log(JSON.stringify(await setup({root,suite:values.suite,warm:values.warm,httpDemo:values['http-demo'],budgetOnly:values['budget-only'],prepareImages:values['prepare-images'],signal:installCancellation()}),null,2))
 }catch(e){const imagePreparation=imagePreparationFailure(e);console.error(JSON.stringify({format:'starter-preview-setup/v1',status:'environment-failed',root,evidence:e.evidence||null,error:e.code==='ENOENT'?'required private state/build path missing: '+(e.path||'see configured paths'):e.message,...(imagePreparation?{imagePreparation}:{}),preparation:e.preparation,cleanup:e.cleanup,budget:e.budget,requiredAction:process.env.STARTER_PREVIEW_BUILD_MODE==='disk'?'Configure separate owned0700 disk state/scratch, <=8GiB software budget and >=5GiB free. Check selected images explicitly. No mount required. See docs/starter/preview.md.':'Check private state, dedicated bounded build scratch, toolchain and selected images. See docs/starter/preview.md.'}));process.exitCode=1}
}
if(process.argv[1]&&import.meta.url===pathToFileURL(resolve(process.argv[1])).href)await main()
