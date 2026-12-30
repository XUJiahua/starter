import {encryptionKeyBytes} from './identity-contract.mjs'
import { timed } from './timing.mjs'
import { randomBytes } from 'node:crypto'
import { createDevIdP,configureOwnedProvider } from './idp.mjs'
import * as fs from 'node:fs/promises'
import { join } from 'node:path'
import { budget } from './build.mjs'
import { snapshot,verifyFrozen } from './source.mjs'
import { lock, run, write, uuid, fail, alive, stopProcess,buildHome,privateRoot,json,hash } from './core.mjs'
import { startProcess, waitReady } from './process.mjs'
export async function probeDev(d){
 for(const p of d.processes)if(!await alive(p))fail('dev-fixture process identity lost')
 const get=async url=>{const r=await fetch(url,{redirect:'manual',signal:AbortSignal.timeout(3000)});if(r.status!==200)fail('dev-fixture probe failed');return r}
 const meta=await(await get(`http://127.0.0.1:${d.backendPort}/__starter/test-instance`)).json()
 if(meta.instanceId!==d.instanceId||meta.sourceHash!==d.source.sourceHash)fail('wrong dev-fixture identity')
 const html=await(await get(d.origins.local)).text()
 if(!html.includes('/@vite/client'))fail('real Vite HTML required')
 const anonymous=await fetch(d.origins.local+'/api/starter/me',{redirect:'manual',signal:AbortSignal.timeout(3000)});if(anonymous.status!==401||!anonymous.headers.get('content-type')?.includes('json'))fail('Vite API routing must reach real unauthenticated backend, never HTML200')
 if(!(await get(d.origins.local+'/@vite/client')).headers.get('content-type')?.includes('javascript'))fail('Vite module missing')
 return 'ready'
}
export async function startDev(manager,d,request){
 const scratchRoot=buildHome();await budget(scratchRoot);await privateRoot(scratchRoot)
 let ref=request.devSourceRef,source,dir
 if(ref){
  if(ref.format!=='starter-dev-source/v1'||ref.managerId!==d.managerId||ref.runId!==request.runId||ref.directory!==join(scratchRoot,ref.id))fail('dev source ownership mismatch')
  const saved=await json(join(ref.directory,'dev-source.json'));if(JSON.stringify(saved)!==JSON.stringify(ref))fail('dev source registration mismatch')
  dir=ref.directory;source=ref.source;await verifyFrozen(join(dir,'source'),source)
  if(hash(await fs.readFile(join(dir,'fixture')))!==ref.fixtureSHA256)fail('dev fixture binary mismatch')
 }else{
  const id=uuid();dir=join(scratchRoot,id);d.targetKind='dev-fixture';d.devSourceId=id;d.devDirectory=dir;d.devScratchRoot=scratchRoot;d.devSourceReusable=false;await manager.save(d);await fs.mkdir(dir,{mode:0o700})
  source=await snapshot(d.worktree,join(dir,'source'),{clean:request.clean})
  await fs.cp(join(dir,'source'),join(d.root,'source'),{recursive:true,errorOnExist:true,force:false});await write(join(d.root,'source.json'),source)
  await lock(join(scratchRoot,'build.lock'),async()=>{
   await timed('fixture-install','preparation',()=>run('corepack',['pnpm','install','--frozen-lockfile'],{cwd:join(dir,'source/web')}))
   await timed('fixture-compile','preparation',()=>run('go',['build','-tags=starter_e2e','-o',join(dir,'fixture'),'./internal/starter/e2e'],{cwd:join(dir,'source/server')}))
  },{waitSeconds:120})
  ref={format:'starter-dev-source/v1',id,managerId:d.managerId,runId:request.runId||d.instanceId,directory:dir,source,fixtureSHA256:hash(await fs.readFile(join(dir,'fixture')))}
  await write(join(dir,'dev-source.json'),ref)
 }
 d.devSourceRef=ref;d.devSourceId=ref.id;d.devSourceReusable=Boolean(request.runId);d.devDirectory=dir;d.devScratchRoot=scratchRoot;await fs.mkdir(join(d.root,'runtime'),{recursive:true,mode:0o700})
 d.source={commit:source.commit,sourceHash:source.sourceHash,dirty:source.dirty};d.build=null;d.targetKind='dev-fixture';d.backendPort=d.slot+100
 d.dataset={datasetId:uuid(),fixtureVersion:'dev:'+request.suite+'/v1',fixtureCodeSHA256:ref.fixtureSHA256,path:join(d.root,'private')}
 await fs.mkdir(d.dataset.path,{recursive:true,mode:0o700})
 d.privateEnvironmentFile=join(d.dataset.path,'runtime-env.json')
 const env={PATH:process.env.PATH,HOME:process.env.HOME,TMPDIR:d.dataset.path,STARTER_E2E_INSTANCE:d.instanceId,STARTER_E2E_SOURCE_HASH:source.sourceHash,STARTER_E2E_BACKEND_PORT:String(d.backendPort),STARTER_E2E_WEB_PORT:String(d.slot),STARTER_E2E_PASSWORD:randomBytes(24).toString('hex'),VITE_SERVER_PORT:String(d.backendPort),VITE_BASE_API:'/api',VITE_FILE_API:'/api',VITE_BASE_PATH:'http://127.0.0.1',VITE_POSITION:'closed',VITE_CLI_PORT:String(d.slot),STARTER_E2E_ACCESS_STATE:join(d.dataset.path,'access.json')}
 if(request.suite==='provisioning')env.STARTER_E2E_PROVISIONING_STATE=join(d.dataset.path,'provisioning.json')
 if(request.issuer)fail('runner allocates its own realm/client; external unowned issuer reuse refused')
 await write(d.privateEnvironmentFile,env);await manager.save(d)
 d.processes=[]
 try{
  if(request.suite==='oidc'){
   const idp=await createDevIdP(d,join(dir,'source/server/internal/starter/e2e/keycloak'))
   Object.assign(env,{STARTER_E2E_KEYCLOAK_ISSUER:idp.issuer,STARTER_E2E_OIDC_SECRET:idp.clientSecret,STARTER_PROVIDER_SECRET_KEY:randomBytes(encryptionKeyBytes).toString('base64'),STARTER_SESSION_KEY:randomBytes(encryptionKeyBytes).toString('base64')})
   d.testEnvironmentFile=join(d.dataset.path,'test-env.json')
   await write(d.testEnvironmentFile,{STARTER_E2E_KEYCLOAK_ADMIN_USERNAME:idp.adminUsername,STARTER_E2E_KEYCLOAK_ADMIN_PASSWORD:idp.adminPassword,STARTER_E2E_OIDC_PASSWORD:idp.password})
   await write(d.privateEnvironmentFile,env);await manager.save(d)
  }
  d.processes.push(await startProcess(join(dir,'fixture'),[],{env,log:join(d.root,'runtime','backend-'+uuid()+'.log')}));await manager.save(d)
  // Both servers can boot together. Persist each process identity before
  // starting another, and probe the proxy only after backend readiness.
  d.processes.push(await startProcess('corepack',['pnpm','exec','vite','--host','127.0.0.1','--port',String(d.slot),'--strictPort','--mode','test'],{env,cwd:join(dir,'source/web'),log:join(d.root,'runtime','vite-'+uuid()+'.log')}));await manager.save(d)
  await waitReady(d.processes[0],async()=>{const r=await fetch(`http://127.0.0.1:${d.backendPort}/health`);if(r.status!==200)fail('fixture health')})
  await waitReady(d.processes[1],()=>probeDev(d));if(d.idp)await configureOwnedProvider(d,{username:'operator',password:env.STARTER_E2E_PASSWORD});d.state='ready';d.readiness.local='ready';await manager.save(d);return d
 }catch(e){for(const p of d.processes.toReversed())if(await alive(p))await stopProcess(p);throw e}
}
