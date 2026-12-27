// Only package-manager caches survive. The workspace, DB, sessions, test
// receipts, built executables and node_modules are never cache inputs.
import * as fs from 'node:fs/promises'
import {delimiter,dirname,isAbsolute,join} from 'node:path'
import {homedir} from 'node:os'
import {fileURLToPath} from 'node:url'
import {hash,lock,privateRoot,uuid,withCleanup} from './core.mjs'
import {linuxTarget,requireNativeLinux} from './platform.mjs'
import {timed} from './timing.mjs'

const source=fileURLToPath(new URL('../../',import.meta.url))
const inputs=['server/go.mod','server/go.sum','server/third_party/remotedialer/go.mod',
 'server/third_party/remotedialer/go.sum','web/package.json','web/pnpm-lock.yaml',
 'web/pnpm-workspace.yaml','web/.npmrc']

async function manifests(directory){
 const files=new Map()
 for(const name of inputs){
  const path=join(directory,name)
  if(await fs.realpath(path)!==path)throw Error('ordinary dependency files required')
  const file=await fs.open(path,fs.constants.O_RDONLY|fs.constants.O_NOFOLLOW)
  try{
   const stat=await file.stat()
   if(!stat.isFile()||stat.size>16*1024**2)throw Error('invalid dependency file')
   files.set(name,await file.readFile())
  }finally{await file.close()}
 }
 return files
}
function fingerprint(files,{go,pnpm}){
 return hash(JSON.stringify([linuxTarget,process.version,go,pnpm,...Array.from(files,([name,data])=>[name,hash(data)])]))
}

// Reuse only the public stores. Neither a real user home nor package
// manager credentials are a dependency of the public Starter graph.
export function dependencyEnvironment(home,path=process.env.PATH){
 const env=process.env,base=homedir()
 const moduleCache=env.GOMODCACHE||join((env.GOPATH||join(base,'go')).split(delimiter)[0],'pkg/mod')
 const corepack=env.COREPACK_HOME||join(env.XDG_CACHE_HOME||join(base,'.cache'),'node/corepack')
 const store=join(env.PNPM_HOME||join(env.XDG_DATA_HOME||join(base,'.local/share'),'pnpm'),'store')
 if(![home,moduleCache,corepack,store].every(isAbsolute))throw Error('absolute dependency cache paths required')
 return {
  PATH:path,HOME:home,XDG_CONFIG_HOME:join(home,'.config'),CI:'1',
  GOWORK:'off',GOENV:'off',GOAUTH:'off',GOTOOLCHAIN:'local',GOMODCACHE:moduleCache,
  GOPROXY:'https://proxy.golang.org',GIT_TERMINAL_PROMPT:'0',GIT_CONFIG_NOSYSTEM:'1',
  COREPACK_HOME:corepack,COREPACK_ENABLE_NETWORK:'0',COREPACK_ENABLE_AUTO_PIN:'0',
  NPM_CONFIG_STORE_DIR:store,NPM_CONFIG_USERCONFIG:'/dev/null'
 }
}

// Even version probes can write tool configuration and telemetry. Keep
// those writes in an owned disposable home, separate from the package stores.
export async function withDependencyHome(scratch,work){
 const dir=await fs.mkdtemp(join(scratch,'warm-'))
 const owner=await fs.lstat(dir)
 let primary
 try{
  await privateRoot(dir)
  return await work(dir)
 }catch(cause){primary=cause;throw cause}
 finally{
  try{
   const stat=await fs.lstat(dir).catch(error=>{if(error.code!=='ENOENT')throw error})
   if(stat){
    if(stat.dev!==owner.dev||stat.ino!==owner.ino||!stat.isDirectory()||await fs.realpath(dir)!==dir)
     throw Error('preparation directory identity changed')
    await fs.rm(dir,{recursive:true})
   }
  }catch(cause){
   if(!primary)throw Object.assign(Error('dependency directory cleanup failed',{cause}),{cleanup:'failed'})
   throw Object.assign(new AggregateError([primary,cause],'dependency work and directory cleanup failed',{cause:primary}),{cleanup:'failed'})
  }
 }
}

export async function warmDependencies({root,scratch,tools,execute,signal,check}){
 requireNativeLinux()
 signal?.throwIfAborted()
 // Share the build lock and budget, never a readiness marker or a service slot.
 return lock(join(scratch,'build.lock'),async()=>{
  await check()
  const files=await manifests(source),identity=fingerprint(files,tools)
  if(JSON.parse(files.get('web/package.json')).packageManager!=='pnpm@'+tools.pnpm||
     files.get('web/.npmrc').toString().trim()!=='registry=https://registry.npmjs.org/')
   throw Error('review public dependency sources and pinned tools before warming')
  const evidence=join(root,'dependency-prepare-'+uuid()+'.log')
  const log=await fs.open(evidence,'wx',0o600)
  let problem,phase='prepare'
  const durationsMs={}
  try{
   await withDependencyHome(scratch,async dir=>{
    for(const [name,data] of files){
     const target=join(dir,name)
     await fs.mkdir(dirname(target),{recursive:true,mode:0o700})
     await fs.writeFile(target,data,{flag:'wx',mode:0o600})
    }
    const env=dependencyEnvironment(dir,tools.path)
    const step=async(stage,command,args,version)=>{
     phase=stage
     const deadline=AbortSignal.timeout(version?15000:600000)
     const bounded=signal?AbortSignal.any([signal,deadline]):deadline
     const cwd=join(dir,command==='go'?'server':'web')
     const output=await timed(stage,'preparation',()=>execute(command,args,{
      cwd,env,signal:bounded,privateFiles:true,...(version?{}:{log:log.fd})
     }),row=>{if(row.event==='end')durationsMs[stage]=row.durationMs})
     if(version&&output.toString().trim()!==version)throw Error('pinned tool changed')
    }
    await step('go-version','go',['version'],tools.go)
    await step('pnpm-version','corepack',['pnpm','--version'],tools.pnpm)
    await step('go-download','go',['mod','download'])
    await step('go-verify','go',['mod','verify'])
    await step('pnpm-install','corepack',['pnpm','install','--frozen-lockfile','--prefer-offline','--ignore-scripts','--ignore-pnpmfile'])
    phase='verify-inputs'
    for(const location of [dir,source])
     if(fingerprint(await manifests(location),tools)!==identity)throw Error('dependency inputs changed')
    signal?.throwIfAborted()
   })
  }catch(error){
   const cause=error instanceof AggregateError&&error.cleanup==='failed'?error.cause:error
   const code=cause?.exitCode
   const exitCode=Number.isInteger(code)&&code>0&&code<=255?code:null
   const outcome=signal?.aborted?'cancelled':cause?.name==='TimeoutError'?'timeout':exitCode?'nonzero-exit':'unknown'
   problem=Object.assign(Error('dependency preparation failed during '+phase,{cause}),{
    evidence,cleanup:error?.cleanup==='failed'?'failed':undefined,preparation:{phase,durationsMs,exitCode,outcome}})
  }finally{
   await withCleanup(async()=>{
    try{await log.close()}catch(cause){
     problem??=Object.assign(Error('dependency log cleanup failed',{cause}),{evidence})
     problem.cleanup='failed'
    }
    try{await check()}catch(cause){
     problem??=Object.assign(Error('dependency preparation budget check failed',{cause}),{evidence})
     problem.budget='failed'
    }
    if(problem)problem.cleanup??='passed'
   })
  }
  if(problem)throw problem
  return {identity,durationsMs,cleanup:'passed'}
 })
}
