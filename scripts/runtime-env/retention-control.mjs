// Real owned runtime probe-failure control. All release bytes and image identities stay immutable.
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {join,relative,isAbsolute,basename} from 'node:path'
import {json,exists,run,hash} from './core.mjs'
import {loadArtifact,releasePath} from './artifact.mjs'
import {verifyFrozen} from './source.mjs'
import {ensureImage} from './artifact-process.mjs'
import {collectBuilds,referencedBuilds} from './retention.mjs'

const canonical=value=>typeof value==='string'&&/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(value)&&!/^0{8}-0{4}-0{4}-0{4}-0{12}$/.test(value)
const sameSource=(a,b)=>a?.commit===b?.commit&&/^[a-f0-9]{40}$/.test(a?.commit||'')&&a?.sourceHash===b?.sourceHash&&/^[a-f0-9]{64}$/.test(a?.sourceHash||'')&&a?.dirty===false&&b?.dirty===false
const localOrigin=d=>Number.isInteger(d?.slot)&&d.slot>1024&&d.slot<=65535&&d.origins?.local===`http://127.0.0.1:${d.slot}`

// A per-operation test-side route only: original probe performs every request
// and every identity/hash check. No HTTP response or failure is synthesized.
export async function withOwnedPeerProbe(manager,target,candidate,peer,operation){
 const own=Object.getOwnPropertyDescriptor(manager,'probe')
 assert.ok(!own,'probe override already present')
 const original=manager.probe
 assert.equal(typeof original,'function')
 for(const d of [target,peer]){
  assert.ok(canonical(d.instanceId)&&canonical(d.allocationId)&&canonical(d.managerId))
  assert.equal(d.mode,'test');assert.equal(d.targetKind,'artifact');assert.equal(d.state,'ready');assert.equal(d.readiness?.local,'ready')
  assert.equal(d.activeBuildId,d.build?.buildId);assert.ok(localOrigin(d));assert.ok(!d.tls)
 }
 assert.equal(target.managerId,peer.managerId);assert.notEqual(target.instanceId,peer.instanceId);assert.notEqual(target.allocationId,peer.allocationId);assert.notEqual(target.slot,peer.slot)
 assert.ok(canonical(candidate.buildId)&&canonical(target.build.buildId));assert.notEqual(candidate.buildId,target.build.buildId)
 assert.equal(peer.build.buildId,target.build.buildId);assert.ok(sameSource(candidate.source,target.build.source)&&sameSource(peer.build.source,target.build.source))
 await original.call(manager,peer,peer.build) // real positive peer readiness before injection
 const peerOrigin=peer.origins.local;let candidateProbes=0,rollbackProbes=0
 Object.defineProperty(manager,'probe',{configurable:true,writable:true,value:async function(instance,build=instance.build){
  const selected=instance.instanceId===target.instanceId&&instance.allocationId===target.allocationId&&instance.managerId===target.managerId
  if(selected&&build.buildId===candidate.buildId){
   assert.equal(build.artifactSHA256,candidate.artifactSHA256);assert.ok(sameSource(build.source,candidate.source));assert.ok(++candidateProbes<=120,'finite candidate probe budget')
   return original.call(this,{...instance,origins:{...instance.origins,local:peerOrigin}},build)
  }
  if(selected&&build.buildId===target.build.buildId)rollbackProbes++
  return original.call(this,instance,build)
 }})
 try{await operation()}
 finally{delete manager.probe;assert.equal(manager.probe,original)}
 assert.ok(candidateProbes>0,'candidate runtime probe was not reached');assert.ok(rollbackProbes>0,'good rollback did not use original probe')
 return {candidateProbes,rollbackProbes,methodRestored:true}
}

// Only pre-existing producer outputs may become this control's private victim.
// No directory creation, copying, chmod, metadata fabrication or image mutation.
async function ownedObject(path,modes,directory){
 const st=await fs.lstat(path)
 assert.ok(!st.isSymbolicLink()&&st.uid===process.getuid()&&st.nlink>0&&!(st.mode&0o7000))
 assert.ok(directory?st.isDirectory():st.isFile()&&st.nlink===1)
 assert.ok(modes.includes(st.mode&0o777));assert.equal(await fs.realpath(path),path)
 return st
}
async function closedSource(directory,source){
 const expected=new Set(source.files.map(f=>f.path)),dirs=new Set([''])
 assert.equal(expected.size,source.files.length)
 for(const path of expected){
  assert.ok(!isAbsolute(path)&&path.split('/').every(part=>part&&part!=='.'&&part!=='..'&&!part.includes('\\')))
  const parts=path.split('/');for(let i=1;i<parts.length;i++)dirs.add(parts.slice(0,i).join('/'))
 }
 const found=[]
 async function visit(path){
  const name=relative(directory,path);assert.ok(dirs.has(name))
  await ownedObject(path,[0o700],true)
  for(const item of await fs.readdir(path,{withFileTypes:true})){
   const next=join(path,item.name),rel=relative(directory,next)
   if(item.isDirectory())await visit(next)
   else {assert.ok(expected.has(rel),'unknown source entry');const file=source.files.find(f=>f.path===rel);await ownedObject(next,[file.mode],false);found.push(rel)}
  }
 }
 await visit(directory);assert.deepEqual(found.sort(),[...expected].sort())
 await verifyFrozen(directory,source)
}
export async function registeredRetentionCandidate(manager,d,privateBuild,shared,reference='previousBuild'){
 assert.ok(['build','previousBuild'].includes(reference))
 const registry=await manager.registry(),entry=registry.instances.find(e=>e.instanceId===d.instanceId&&!e.destroyed)
 assert.ok(entry&&canonical(d.instanceId)&&canonical(d.allocationId)&&canonical(d.managerId))
 assert.equal(d.managerId,registry.managerId);assert.equal(d.task,registry.task);assert.equal(d.allocationId,entry.allocationId);assert.equal(d.worktree,entry.worktree)
 assert.equal(d.mode,'test');assert.equal(d.targetKind,'artifact');assert.equal(d.state,'ready')
 assert.equal(d.root,join(manager.root,'instances',d.instanceId))
 const id=privateBuild.buildId,recorded=d[reference]
 assert.ok(canonical(id));assert.notEqual(id,shared.buildId);assert.ok(recorded&&recorded.buildId===id)
 assert.equal(d.activeBuildId,d.build.buildId)
 if(reference==='previousBuild')assert.equal(d.build.buildId,shared.buildId)
 const directory=join(d.root,'builds',id),release=join(directory,'release')
 for(const path of [manager.root,join(manager.root,'instances'),d.root,join(d.root,'builds'),directory])await ownedObject(path,[0o700],true)
 for(const ref of [privateBuild,recorded]){assert.equal(ref.directory,directory);assert.equal(ref.releaseDirectory,release);assert.ok(sameSource(ref.source,shared.source))}
 for(const file of ['state.json','source.json'])await ownedObject(join(directory,file),[0o600],false)
 const state=await json(join(directory,'state.json')),source=await json(join(directory,'source.json'))
 assert.deepEqual(Object.keys(state).sort(),['buildId','source','manifest','releaseDirectory','artifactSHA256','directory','scratchDirectory','state'].sort())
 assert.equal(state.state,'built')
 for(const key of ['buildId','directory','releaseDirectory','artifactSHA256','scratchDirectory']){
  assert.equal(state[key],privateBuild[key]);assert.equal(state[key],recorded[key])
 }
 assert.ok(isAbsolute(state.scratchDirectory)&&basename(state.scratchDirectory)===id)
 assert.deepEqual(state.source,source);assert.deepEqual(source,privateBuild.source);assert.deepEqual(source,recorded.source)
 await ownedObject(release,[0o700,0o755,0o775],true) // always enclosed by the verified private0700 instance/build
 const checked=await loadArtifact(join(release,'manifest.json'))
 assert.equal(checked.buildId,id);assert.equal(checked.artifactSHA256,state.artifactSHA256)
 assert.deepEqual(checked.manifest,state.manifest);assert.deepEqual(checked.manifest,privateBuild.manifest);assert.deepEqual(checked.manifest,recorded.manifest);assert.deepEqual(checked.source,source)
 const names=[...Object.keys(checked.manifest.files),'manifest.json','SHA256SUMS'].sort()
 assert.deepEqual((await fs.readdir(release)).sort(),names)
 for(const name of Object.keys(checked.manifest.files))await ownedObject(join(release,name),[checked.manifest.modes?.[name]],false)
 await ownedObject(join(release,'manifest.json'),[0o600,0o644,0o664],false)
 const manifestSHA=hash(await fs.readFile(join(release,'manifest.json')))
 const sums=names.filter(n=>n!=='SHA256SUMS').map(n=>`${n==='manifest.json'?manifestSHA:checked.manifest.files[n]}  ${n}\n`).join('')
 const sumStat=await ownedObject(join(release,'SHA256SUMS'),[0o600,0o644,0o664],false)
 assert.equal(sumStat.size,Buffer.byteLength(sums));assert.equal(await fs.readFile(join(release,'SHA256SUMS'),'utf8'),sums)
 await closedSource(join(directory,'source'),source)
 return checked
}
export async function preparePrivateRetention(manager,d,shared,peer){
 d=await manager.select(d.instanceId);peer=await manager.select(peer.instanceId)
 const privateBuild=d.build
 assert.notEqual(d.instanceId,peer.instanceId);assert.notEqual(d.allocationId,peer.allocationId);assert.equal(d.managerId,peer.managerId);assert.equal(d.task,peer.task)
 const registry=await manager.registry(),peerEntry=registry.instances.find(e=>!e.destroyed&&e.instanceId===peer.instanceId)
 assert.ok(peerEntry&&canonical(peer.instanceId)&&canonical(peer.allocationId));assert.equal(peer.allocationId,peerEntry.allocationId);assert.equal(peer.worktree,peerEntry.worktree)
 assert.equal(peer.root,join(manager.root,'instances',peer.instanceId));await ownedObject(peer.root,[0o700],true)
 for(const item of [d,peer]){assert.equal(item.mode,'test');assert.equal(item.targetKind,'artifact');assert.equal(item.state,'ready');assert.equal(item.readiness?.local,'ready');assert.ok(localOrigin(item));assert.ok(!item.tls);assert.equal(item.activeBuildId,item.build.buildId)}
 assert.equal(peer.build.buildId,privateBuild.buildId);assert.equal(peer.build.artifactSHA256,privateBuild.artifactSHA256);assert.ok(sameSource(peer.build.source,privateBuild.source))
 const candidate=await registeredRetentionCandidate(manager,d,privateBuild,shared,'build')
 // Unknown additional consumers are not ours to move. The exact restore peer
 // is intentionally switched by the following explicit existing lifecycle.
 for(const entry of (await manager.registry()).instances.filter(e=>!e.destroyed&&![d.instanceId,peer.instanceId].includes(e.instanceId)))assert.ok(!referencedBuilds([await manager.select(entry.instanceId)]).has(candidate.buildId),'private Build has another live consumer')
 d=await manager.refresh(d.instanceId,{build:shared})
 peer=await manager.refresh(peer.instanceId,{build:shared})
 peer=await manager.refresh(peer.instanceId,{build:shared}) // release peer.previous B, no build() call
 const checked=await registeredRetentionCandidate(manager,d,privateBuild,shared)
 for(const entry of (await manager.registry()).instances.filter(e=>!e.destroyed&&e.instanceId!==d.instanceId))assert.ok(!referencedBuilds([await manager.select(entry.instanceId)]).has(candidate.buildId),'private Build still referenced by another live instance')
 assert.deepEqual(checked,candidate)
 return {target:d,peer,candidate:checked}
}
async function sharedGuard(manager,shared){
 const file=join(manager.root,'images',shared.buildId+'.json'),stat=await ownedObject(file,[0o600],false),bytes=await fs.readFile(file),ref=JSON.parse(bytes)
 assert.equal(ref.managerId,(await manager.registry()).managerId);assert.equal(ref.buildId,shared.buildId);assert.equal(ref.artifactSHA256,shared.artifactSHA256);assert.match(ref.id,/^sha256:[a-f0-9]{64}$/)
 const checked=await loadArtifact(releasePath(shared,'manifest.json'))
 assert.deepEqual(checked.manifest,shared.manifest);assert.deepEqual(checked.source,shared.source);assert.equal(checked.artifactSHA256,shared.artifactSHA256)
 return {cacheSHA256:hash(bytes),cacheDevice:stat.dev,cacheInode:stat.ino,cacheMode:stat.mode&0o777,imageId:ref.id,manifestSHA256:hash(await fs.readFile(releasePath(shared,'manifest.json')))}
}

const digest=value=>typeof value==='string'&&/^[a-f0-9]{64}$/.test(value)
const evidenceOwner=d=>({root:d.root,managerId:d.managerId,instanceId:d.instanceId,allocationId:d.allocationId})
async function readRetentionEvidence(d){
 const files=new Map(),events=[],logs=[],failures=d.runtimeFailures||[],logRefs=d.runtimeLogEvidence||[]
 assert.ok(Array.isArray(failures)&&Array.isArray(logRefs))
 async function read(file,sha256,pattern){
  assert.ok(typeof file==='string'&&pattern.test(basename(file)));assert.equal(file,join(d.root,'runtime',basename(file)))
  assert.ok(!files.has(file),'duplicate evidence file');assert.ok(digest(sha256))
  await ownedObject(file,[0o600],false)
  const bytes=await fs.readFile(file);assert.equal(hash(bytes),sha256);files.set(file,sha256);return bytes
 }
 for(const ref of failures){
  const bytes=await read(ref.file,ref.sha256,/^runtime-failure-[a-f0-9-]{36}\.json$/),event=JSON.parse(bytes)
  assert.equal(event.format,'starter-runtime-failure/v1')
  for(const key of ['managerId','instanceId','allocationId'])assert.equal(event[key],d[key])
  assert.ok(canonical(event.buildId)&&digest(event.sourceHash)&&digest(event.artifactSHA256)&&/^[a-f0-9]{40}$/.test(event.sourceCommit||''))
  assert.equal(ref.buildId,event.buildId);assert.equal(ref.failedAt,event.failedAt);assert.ok(Number.isFinite(Date.parse(event.failedAt)))
  assert.equal(event.rawLog,ref.file.replace(/\.json$/,'.log'))
  await read(event.rawLog,event.rawSHA256,/^runtime-failure-[a-f0-9-]{36}\.log$/)
  events.push({eventRef:ref,event})
 }
 for(const log of logRefs){
  assert.ok(canonical(log.buildId)&&digest(log.containerId)&&Number.isFinite(Date.parse(log.observedAt)))
  assert.ok(log.exitCode===null||Number.isInteger(log.exitCode)&&log.exitCode>=0&&log.exitCode<=255)
  assert.equal(log.outcome,log.exitCode===null?'stopped':log.exitCode===0?'exited':'failed')
  await read(log.file,log.sha256,new RegExp('^artifact-'+log.buildId+'-[a-f0-9-]{36}\\.log$'))
  logs.push(log)
 }
 return {events,logs,files}
}
export async function captureRetentionEvidence(d){
 const {files}=await readRetentionEvidence(d)
 return {owner:evidenceOwner(d),failures:structuredClone(d.runtimeFailures||[]),logs:structuredClone(d.runtimeLogEvidence||[]),files:[...files]}
}
export async function assertRetentionEvidenceRetained(d,baseline){
 assert.deepEqual(evidenceOwner(d),baseline.owner)
 const current=await readRetentionEvidence(d)
 for(const [old,now] of [[baseline.failures,d.runtimeFailures||[]],[baseline.logs,d.runtimeLogEvidence||[]]]){
  for(const ref of old)assert.deepEqual(now.find(item=>item.file===ref.file),ref,'old evidence reference changed or missing')
 }
 for(const [file,sha256] of baseline.files)assert.equal(current.files.get(file),sha256,'old evidence bytes/hash changed or missing')
 return current
}
export async function selectRetentionProbeEvidence(d,candidate,baseline){
 const current=await assertRetentionEvidenceRetained(d,baseline)
 const oldEvents=new Set(baseline.failures.map(ref=>ref.file)),oldLogs=new Set(baseline.logs.map(log=>log.file))
 const added=current.events.filter(({eventRef})=>!oldEvents.has(eventRef.file)&&eventRef.buildId===candidate.buildId)
 assert.equal(added.length,1,'exactly one new candidate failure required')
 const {eventRef,event}=added[0]
 assert.equal(event.phase,'probe');assert.ok(digest(event.containerId))
 assert.ok(!current.events.some(item=>oldEvents.has(item.eventRef.file)&&item.event.containerId===event.containerId)&&!baseline.logs.some(log=>log.containerId===event.containerId),'candidate container already belongs to prior evidence')
 assert.equal(event.sourceHash,candidate.source.sourceHash);assert.equal(event.sourceCommit,candidate.source.commit);assert.equal(event.artifactSHA256,candidate.artifactSHA256)
 const matches=current.logs.filter(log=>!oldLogs.has(log.file)&&log.buildId===candidate.buildId)
 assert.equal(matches.length,1,'exactly one new candidate container log required')
 const log=matches[0];assert.equal(log.containerId,event.containerId)
 assert.equal(log.exitCode,null,'candidate was still running before exact stop')
 return {eventRef,event,log}
}

export async function failureRetentionControl(manager,d,shared,peer){
 const beforeShared=await sharedGuard(manager,shared)
 const prepared=await preparePrivateRetention(manager,d,shared,peer)
 d=prepared.target;peer=prepared.peer
 const good=d.build,candidate=prepared.candidate,id=candidate.buildId,directory=candidate.directory
 const old=(Date.now()-30*86400000)/1000;await fs.utimes(join(directory,'state.json'),old,old)
 const baseline=await captureRetentionEvidence(d)
 const fault=await withOwnedPeerProbe(manager,d,candidate,peer,async()=>assert.rejects(manager.refresh(d.instanceId,{build:candidate})))
 d=await manager.select(d.instanceId)
 assert.equal(d.build.buildId,good.buildId);assert.equal(d.state,'ready')
 const {event,log}=await selectRetentionProbeEvidence(d,candidate,baseline)
 assert.equal(event.phase,'probe');assert.ok(event.containerId);assert.ok(Date.now()-Date.parse(event.failedAt)<60000)
 assert.equal(hash(await fs.readFile(event.rawLog)),event.rawSHA256)
 assert.equal(log.exitCode,null,'candidate was still running before exact stop')
 await manager.refresh(d.instanceId,{build:good})
 d=await manager.select(d.instanceId);assert.equal(d.pendingBuild,null)
 const under=await collectBuilds(manager,d,[d],{dryRun:false})
 assert.ok(!under.some(entry=>entry.buildId===id))
 for(const name of ['source','release'])assert.equal(await exists(join(directory,name)),true)
 // A forward clock seam tests policy expiry without editing the immutable event or sleeping seven days.
 const after=await collectBuilds(manager,d,[d],{dryRun:false,now:Date.parse(event.failedAt)+8*86400000})
 assert.ok(after.some(entry=>entry.buildId===id&&entry.status==='collected'))
 assert.ok(!after.some(entry=>entry.buildId===shared.buildId),'future shared Build must never be collected')
 assert.deepEqual(await sharedGuard(manager,shared),beforeShared)
 assert.equal((await ensureImage(manager,d,good)).id,beforeShared.imageId) // original future-consumer cache guard, never repair/delete the binding
 assert.deepEqual(await sharedGuard(manager,shared),beforeShared)
 for(const name of ['source','release'])assert.equal(await exists(join(directory,name)),false)
 assert.equal(hash(await fs.readFile(event.rawLog)),event.rawSHA256)
 assert.equal(hash(await fs.readFile(log.file)),log.sha256)
 await assertRetentionEvidenceRetained(d,baseline)
 // An old Build's real unexpected exit must be dated by Docker FinishedAt, not its build mtime.
 const container=d.artifactContainer.id;await run('docker',['kill','--signal=KILL',container])
 const exited=JSON.parse(await run('docker',['inspect',container]))[0]
 await manager.recover(d.instanceId)
 d=await manager.select(d.instanceId)
 const late=d.runtimeFailures.filter(event=>event.buildId===good.buildId).at(-1),lateEvent=await json(late.file)
 assert.equal(lateEvent.phase,'runtime-exit');assert.equal(lateEvent.failedAt,exited.State.FinishedAt)
 assert.equal(d.build.buildId,shared.buildId);assert.deepEqual(await sharedGuard(manager,shared),beforeShared)
 await assertRetentionEvidenceRetained(d,baseline)
 return {id:'P2-S1',status:'passed',fault:'real-owned-ready-peer-wrong-identity',faultRoute:fault,sharedFuture:{buildId:shared.buildId,imageId:beforeShared.imageId,cacheUnchanged:true},negativeCandidate:{buildId:id,sourceHash:candidate.source.sourceHash,artifactSHA256:candidate.artifactSHA256},probeFailure:event,lateRuntimeFailure:lateEvent,rollback:good.buildId,referencesReleased:true,underSevenDays:'retained',expiredUnreferenced:'collected',rawLogs:'retained'}
}
