import {absentInspect} from './containers.mjs'
import {fixtureHash} from './fixture-action.mjs'
import {releasePath,recheckArtifact} from './artifact.mjs'
import {saveState,saveDataset,datasetPrivate} from './state.mjs'
import * as fs from 'node:fs/promises'
import { join,basename,dirname,isAbsolute } from 'node:path'
import { randomBytes } from 'node:crypto'
import { uuid, run, json, write, fail, hash, exists } from './core.mjs'
import {verifyFixtureImage,fixtureImageSource,fixtureImageReference} from './tunnel-images.mjs'

const secret = () => randomBytes(32).toString('hex')
export function datasetFixtureProfile(mode,fixture){
 const restore=mode==='test'&&fixture==='tunnel-restore'
 if(!restore&&!['none','roles-basic','embedded-delivery','oidc-strict'].includes(fixture)&&!(mode==='test'&&/^module:[a-z][a-z0-9]{1,30}$/.test(fixture||'')))fail('unknown explicit fixture')
 return {imageKey:restore?'postgres':'postgres16',purpose:restore?'tunnel-restore-dataset':'baseline-dataset',seed:!restore&&fixture!=='none'}
}
export async function inspectDataset(d,{allowAbsent=false}={}) {
 let raw;try{raw=await run('docker',['inspect',d.containerId||d.containerName])}catch(e){if(allowAbsent&&d.containerId&&absentInspect(e,d.containerId))return null;throw e}
 const c=JSON.parse(raw)[0]
 if(!d.containerId){if(c.Name!=='/'+d.containerName)fail('Dataset allocation intent mismatch');d.containerId=c.Id;await saveDataset(d)}
 const restore=d.fixtureVersion==='tunnel-restore/v1'
 if(restore&&(d.mode!=='test'||!d.imageProof||d.imageProof.reference!==fixtureImageReference('postgres')))fail('recovery Dataset requires its fixed PG17 identity')
 if(d.imageProof&&(c.Image!==d.imageProof.imageId||c.Config.Image!==d.imageProof.reference||c.Config.Labels.purpose!==(restore?'tunnel-restore-dataset':'baseline-dataset')))fail('Dataset verified immutable image identity mismatch')
 if (c.Id!==d.containerId || c.Config.Labels['starter.dataset']!==d.datasetId || c.Config.Labels['starter.allocation']!==d.allocationId || c.Config.Labels['starter.manager']!==d.managerId) fail('container ownership mismatch')
 return c
}
export async function sql(d, input) {
 await inspectDataset(d)
 return run('docker',['exec','-i',d.containerId,'psql','-X','-U','operator','-d','postgres','-At','-v','ON_ERROR_STOP=1'],{input})
}
export async function createDataset(instance, build, fixture, {empty=false}={}) {
 const profile=datasetFixtureProfile(instance.mode,fixture)
 const datasetId=uuid(), path=join(instance.root,'datasets',datasetId)
 await fs.mkdir(path,{recursive:true,mode:0o700})
 const d={format:'starter-dataset/v1',mode:instance.mode,datasetId,allocationId:instance.allocationId,managerId:instance.managerId,task:instance.task||'starter-preview',fixtureVersion:fixture+'/v1',path,owner:'owner',app:'app',database:'business',passwords:{operator:secret(),owner:secret(),app:secret()}}
 if(build.manifest.fixtureStorage==='private-dataset/v1'){d.privatePath=join(path,'private');await fs.mkdir(d.privatePath,{mode:0o700})}
 // Record allocation intent before contacting Docker; random exact name and labels enable crash diagnosis.
 d.containerName='starter-dataset-'+datasetId
 d.creationPhase='intent';d.dataDirectory=join(path,'pgdata')
 await saveDataset(d); instance.dataset=d; await saveState(instance)
 await fs.mkdir(d.dataDirectory,{mode:0o700})
 const env={...process.env,POSTGRES_PASSWORD:d.passwords.operator}
 d.imageProof=await verifyFixtureImage(fixtureImageSource,profile.imageKey);d.creationPhase='create-requested';await saveDataset(d)
 d.containerId=(await run('docker',['run','-d','--name',d.containerName,'--label','task='+d.task,'--label','purpose='+profile.purpose,'--label','starter.manager='+d.managerId,'--label','starter.dataset='+datasetId,'--label','starter.allocation='+d.allocationId,'--memory=512m','--cpus=1','--pids-limit=128','--user',`${process.getuid()}:${process.getgid()}`,'-v',d.dataDirectory+':/var/lib/postgresql/data','-p','127.0.0.1::5432','-e','POSTGRES_PASSWORD','-e','POSTGRES_USER=operator',d.imageProof.reference,'postgres','-c','max_wal_size=128MB','-c','min_wal_size=32MB','-c','checkpoint_timeout=30s'],{env})).toString().trim()
 d.creationPhase='created';await saveDataset(d); instance.dataset=d; await saveState(instance)
 for(let n=0;n<90;n++) { try {await run('docker',['exec',d.containerId,'pg_isready','-h','127.0.0.1','-U','operator','-d','postgres']);await sql(d,'SELECT 1;'); break} catch(e) {if(n===89)throw e; await new Promise(r=>setTimeout(r,500))} }
 const c=await inspectDataset(d), port=c.NetworkSettings.Ports['5432/tcp'][0].HostPort
 const dsn=(role,password)=>`postgres://${role}:${password}@127.0.0.1:${port}/business?sslmode=disable`
 d.ownerDSN=dsn('owner',d.passwords.owner);d.appDSN=dsn('app',d.passwords.app)
 await sql(d,`CREATE ROLE owner LOGIN PASSWORD '${d.passwords.owner}' NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS; CREATE ROLE app LOGIN PASSWORD '${d.passwords.app}' NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS;`)
 await sql(d,'CREATE DATABASE business OWNER owner;')
 d.clusterSystemIdentifier=(await sql(d,'SELECT system_identifier FROM pg_control_system();')).toString().trim()
 d.objectIdentity=(await sql(d,"SELECT 'db:'||oid FROM pg_database WHERE datname='business' UNION ALL SELECT rolname||':'||oid FROM pg_roles WHERE rolname IN ('owner','app') ORDER BY 1;")).toString()
 await saveDataset(d); instance.dataset=d; await saveState(instance)
 if(empty){d.migrations=build.manifest.migrations;d.grantsHash=build.manifest.files['runtime-grants.sql'];await saveDataset(d);return d}
 await recheckArtifact(build,{allowDirty:d.mode!=='test'})
 await run(releasePath(build,'starterctl'),['install'],{env:{...process.env,STARTER_DATABASE_DSN:d.ownerDSN}})
 if(profile.seed) await run('python3',[releasePath(build,'e2e-fixture.py'),'--dataset',datasetPrivate(d),'--ctl',releasePath(build,'starterctl')])
 await run('docker',['exec','-i','-e','PGPASSWORD='+d.passwords.owner,d.containerId,'psql','-X','-h','127.0.0.1','-U','owner','-d','business','-v','ON_ERROR_STOP=1','-v','app_role=app'],{input:await fs.readFile(releasePath(build,'runtime-grants.sql'))})
 d.planHashes=[];for(const name of (await fs.readdir(d.privatePath||path)).filter(name=>name.endsWith('.json')&&!['dataset.json','control.json','personas.json'].includes(name)).sort()){try{d.planHashes.push({name,sha256:hash(await fs.readFile(datasetPrivate(d,name)))})}catch(e){if(e.code!=='ENOENT')throw e}}
 d.fixtureCodeSHA256=await fixtureHash(build,d.fixtureVersion)
 d.schemaReady=true;d.migrations=build.manifest.migrations; d.grantsHash=build.manifest.files['runtime-grants.sql']
 await saveDataset(d); instance.dataset=d; await saveState(instance)
 return d
}
export async function assertDatasetIdentity(d,{allowPartial=false}={}){
 const container=await inspectDataset(d)
 const port=container.NetworkSettings.Ports['5432/tcp']?.[0]?.HostPort
 for(const [name,user] of [['ownerDSN','owner'],['appDSN','app']])if(d[name]){const address=new URL(d[name]);if(address.hostname!=='127.0.0.1'||address.pathname!=='/business'||address.username!==user||address.port!==port)fail('owned Dataset connection mapping changed; explicit recovery required; no connection attempted')}
 if(d.clusterSystemIdentifier&&(await sql(d,'SELECT system_identifier FROM pg_control_system();')).toString().trim()!==d.clusterSystemIdentifier)fail('cluster system identity mismatch; no cleanup/rebootstrap')
 const actual=(await sql(d,"SELECT 'db:'||oid FROM pg_database WHERE datname='business' UNION ALL SELECT rolname||':'||oid FROM pg_roles WHERE rolname IN ('owner','app') ORDER BY 1;")).toString()
 if((d.objectIdentity===undefined&&(!allowPartial||actual!==''))||(d.objectIdentity!==undefined&&actual!==d.objectIdentity))fail('dataset OID mismatch; cleanup/use refused')
 if(!allowPartial&&!d.clusterSystemIdentifier)fail('Dataset cluster identity missing')
 return container
}
export async function checkDataset(d,build) {
 await assertDatasetIdentity(d)
 const expectedFixtureHash=await fixtureHash(build,d.fixtureVersion)
 if(d.fixtureVersion!=='none/v1'&&d.fixtureCodeSHA256&&d.fixtureCodeSHA256!==expectedFixtureHash&&!(d.compatibleFixtureHashes||[]).includes(expectedFixtureHash))fail('needs-fixture-action: explicit offline fixture compatibility review required')
 if(JSON.stringify(d.migrations)!==JSON.stringify(build.manifest.migrations)||d.grantsHash!==build.manifest.files['runtime-grants.sql'])fail('needs-migration: explicit reviewed offline action required; old build preserved')
 await recheckArtifact(build,{allowDirty:d.mode!=='test'})
 await run(releasePath(build,'starterctl'),['check'],{env:{...process.env,STARTER_DATABASE_DSN:d.ownerDSN}})
}
// A recorded pre-create failure has no container ID or initialized cluster to
// prove. Its private intent and exact daemon absence are separate evidence.
async function inspectUncreatedDataset(d){
 const uuidPattern=/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/
 if(d.format!=='starter-dataset/v1'||!['test','preview'].includes(d.mode)||![d.datasetId,d.managerId,d.allocationId].every(x=>uuidPattern.test(x))||!uuidPattern.test(basename(dirname(dirname(d.path))))||!isAbsolute(d.path)||basename(d.path)!==d.datasetId||basename(dirname(d.path))!=='datasets'||d.containerName!=='starter-dataset-'+d.datasetId||!/^[-a-zA-Z0-9_]{1,100}$/.test(d.task)||d.containerId||!['intent','create-requested'].includes(d.creationPhase)||d.clusterSystemIdentifier||d.objectIdentity||d.schemaReady||d.ownerDSN||d.appDSN||d.migrations||d.grantsHash||d.dataDirectory!==join(d.path,'pgdata')||d.privatePath&&d.privatePath!==join(d.path,'private'))fail('uncreated Dataset intent identity mismatch')
 for(const directory of [dirname(dirname(d.path)),dirname(d.path),d.path,...(d.privatePath?[d.privatePath]:[])]){const stat=await fs.lstat(directory);if(!stat.isDirectory()||stat.isSymbolicLink()||stat.uid!==process.getuid()||stat.mode&0o077||await fs.realpath(directory)!==directory)fail('uncreated Dataset directory is not private')}
 const file=datasetPrivate(d),stat=await fs.lstat(file)
 if(!stat.isFile()||stat.isSymbolicLink()||stat.uid!==process.getuid()||stat.mode&0o077)fail('uncreated Dataset intent file is not private')
 const saved=await json(file)
 for(const key of ['format','mode','datasetId','managerId','allocationId','task','path','privatePath','containerName','creationPhase','dataDirectory','containerId','clusterSystemIdentifier','objectIdentity','schemaReady','ownerDSN','appDSN','migrations','grantsHash'])if(JSON.stringify(saved[key])!==JSON.stringify(d[key]))fail('uncreated Dataset differs from saved intent')
 try{
  await run('docker',['inspect',d.containerName])
 }catch(error){
  if(!absentInspect(error,d.containerName))throw error
  if(await exists(d.dataDirectory)){
   const stat=await fs.lstat(d.dataDirectory)
   if(!stat.isDirectory()||stat.isSymbolicLink()||stat.uid!==process.getuid()||stat.mode&0o077||await fs.realpath(d.dataDirectory)!==d.dataDirectory||(await fs.readdir(d.dataDirectory)).length)fail('uncreated Dataset data is not an owned empty directory')
  }
  d.cleanupProof={kind:'exact-uncreated-intent',datasetId:d.datasetId,containerName:d.containerName,managerId:d.managerId,allocationId:d.allocationId,task:d.task,creationPhase:d.creationPhase,checkedAt:new Date().toISOString()};await saveDataset(d);return null
 }
 if(!d.imageProof)fail('unverified container exists for Dataset intent')
 return inspectDataset(d)
}

export async function prepareDatasetDestruction(d) {
 if(!d.cleanupProof){const latest=await json(await exists(datasetPrivate(d))?datasetPrivate(d):join(d.path,'dataset.json'));if(latest.cleanupProof&&latest.datasetId===d.datasetId&&latest.containerId===d.containerId&&latest.objectIdentity===d.objectIdentity&&latest.managerId===d.managerId&&latest.allocationId===d.allocationId)d.cleanupProof=latest.cleanupProof}
 const uncreated=!d.containerId&&['intent','create-requested'].includes(d.creationPhase)
 const present=uncreated?await inspectUncreatedDataset(d):await inspectDataset(d,{allowAbsent:Boolean(d.cleanupProof)})
 if(!present){
  if(!uncreated&&(d.cleanupProof?.containerId!==d.containerId||d.cleanupProof?.objectIdentity!==d.objectIdentity))fail('absent Dataset lacks exact completed ownership proof')
  return null
 }
 await validateDataMount(d,present)
 try{
 if(!present.State.Running){
  if(d.clusterSystemIdentifier)await reconcileDataset(d)
  else fail('partial stopped Dataset requires diagnosis; no automatic cluster initialization')
 }
 const container=await assertDatasetIdentity(d,{allowPartial:true});return container
 }catch(error){await retainDatasetLog(d);throw error}
}
export async function destroyDataset(d) {
 const container=await prepareDatasetDestruction(d)
 if(!container){await removeDataDirectory(d);return}
 await retainDatasetLog(d)
 d.cleanupProof={containerId:d.containerId,objectIdentity:d.objectIdentity,clusterSystemIdentifier:d.clusterSystemIdentifier,checkedAt:new Date().toISOString()};await saveDataset(d)
 await run('docker',['rm','-f',d.containerId])
 await removeDataDirectory(d)
}

export async function reconcileDataset(d){
 let container=await inspectDataset(d)
 if(!d.dataDirectory||!await fs.stat(join(d.dataDirectory,'PG_VERSION')).then(s=>s.isFile(),()=>false))fail('recovery-required: existing PG data missing; container will not initialize a new cluster')
 if(!container.State.Running){await run('docker',['start',d.containerId]);for(let n=0;n<100;n++){try{await run('docker',['exec',d.containerId,'pg_isready','-h','127.0.0.1','-U','operator','-d','postgres']);break}catch(e){if(n===99)throw e;await new Promise(r=>setTimeout(r,250))}}}
 if(d.clusterSystemIdentifier&&(await sql(d,'SELECT system_identifier FROM pg_control_system();')).toString().trim()!==d.clusterSystemIdentifier)fail('cluster system identity mismatch; no cleanup/rebootstrap')
 const actual=(await sql(d,"SELECT 'db:'||oid FROM pg_database WHERE datname='business' UNION ALL SELECT rolname||':'||oid FROM pg_roles WHERE rolname IN ('owner','app') ORDER BY 1;")).toString()
 if(!d.objectIdentity||actual!==d.objectIdentity)fail('recovery-required: Dataset OID mismatch; no bootstrap or data reset performed')
 container=await inspectDataset(d)
 const port=container.NetworkSettings.Ports['5432/tcp'][0].HostPort
 for(const key of ['ownerDSN','appDSN']){const url=new URL(d[key]);if(url.hostname!=='127.0.0.1'||url.pathname!=='/business')fail('invalid owned Dataset connection mapping');url.port=port;d[key]=url.href}
 await saveDataset(d)
 return d
}

async function validateDataMount(d,container){
 if(d.dataDirectory){
  if(d.dataDirectory!==join(d.path,'pgdata')||await fs.realpath(d.path)!==d.path)fail('Dataset directory ownership mismatch')
  const stat=await fs.lstat(d.dataDirectory)
  if(!stat.isDirectory()||stat.isSymbolicLink()||stat.uid!==process.getuid()||!container.Mounts.some(m=>m.Destination==='/var/lib/postgresql/data'&&m.Source===d.dataDirectory))fail('Dataset data mount mismatch')
 }
}
async function removeDataDirectory(d){
 if(!d.dataDirectory||!await exists(d.dataDirectory))return
 if(d.dataDirectory!==join(d.path,'pgdata')||await fs.realpath(d.path)!==d.path)fail('Dataset data path mismatch')
 const stat=await fs.lstat(d.dataDirectory);if(!stat.isDirectory()||stat.isSymbolicLink()||stat.uid!==process.getuid())fail('Dataset data ownership mismatch')
 await fs.rm(d.dataDirectory,{recursive:true})
}
export async function retainDatasetLog(d){
 await inspectDataset(d)
 const raw=await run('docker',['logs',d.containerId],{combined:true}),path=join(d.path,'runtime','postgres-'+uuid()+'.log')
 await fs.mkdir(join(d.path,'runtime'),{recursive:true,mode:0o700});await fs.writeFile(path,raw,{mode:0o600,flag:'wx'});const record={path,sha256:hash(raw),bytes:raw.length,containerId:d.containerId,datasetId:d.datasetId,managerId:d.managerId,allocationId:d.allocationId};(d.logEvidence||=[]).push(record);await write(path+'.json',record)
}
