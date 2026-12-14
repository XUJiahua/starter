// Real owned runtime probe-failure control. All release bytes and image identities stay immutable.
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {write,json,exists,run,hash,privateRoot} from './core.mjs'
import {loadArtifact,releasePath} from './artifact.mjs'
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

export async function copyRetentionCandidate(d,standby){
 const envelope=await loadArtifact(releasePath(standby,'manifest.json'))
 assert.equal(envelope.buildId,standby.buildId);assert.equal(envelope.artifactSHA256,standby.artifactSHA256)
 assert.ok(canonical(envelope.buildId));assert.notEqual(envelope.buildId,d.build.buildId);assert.ok(sameSource(envelope.source,d.build.source))
 await privateRoot(d.root);await privateRoot(join(d.root,'builds'))
 const directory=join(d.root,'builds',envelope.buildId);await fs.mkdir(directory,{mode:0o700}) // never overwrite a prior Build/control
 await fs.cp(releasePath(envelope),join(directory,'release'),{recursive:true,errorOnExist:true,force:false})
 for(const name of Object.keys(envelope.manifest.files))await fs.chmod(join(directory,'release',name),(await fs.stat(releasePath(envelope,name))).mode&0o777)
 const candidate=await loadArtifact(join(directory,'release/manifest.json'))
 assert.deepEqual(candidate.manifest,envelope.manifest);assert.equal(candidate.artifactSHA256,envelope.artifactSHA256)
 await write(join(directory,'state.json'),{...candidate,state:'built',control:'byte-identical real Build; wrong-owned-peer probe only'})
 await fs.mkdir(join(directory,'source'),{mode:0o700});await write(join(directory,'source/control.json'),{source:envelope.source,testControlReference:true})
 return candidate
}

export async function failureRetentionControl(manager,d,standby,peer){
 const good=d.build
 // The original shared Build is no longer used by B. The target's own previous
 // reference is intentional until the later successful good refresh releases it.
 for(const entry of (await manager.registry()).instances.filter(e=>!e.destroyed&&e.instanceId!==d.instanceId)){
  assert.ok(!referencedBuilds([await manager.select(entry.instanceId)]).has(standby.buildId),'standby Build still referenced by another live instance')
 }
 peer=await manager.select(peer.instanceId)
 const candidate=await copyRetentionCandidate(d,standby),id=candidate.buildId,directory=candidate.directory
 const old=(Date.now()-30*86400000)/1000;await fs.utimes(join(directory,'state.json'),old,old)
 const fault=await withOwnedPeerProbe(manager,d,candidate,peer,async()=>assert.rejects(manager.refresh(d.instanceId,{build:candidate})))
 d=await manager.select(d.instanceId)
 assert.equal(d.build.buildId,good.buildId);assert.equal(d.state,'ready')
 const eventRef=d.runtimeFailures.find(event=>event.buildId===id);assert.ok(eventRef,'production adapter must journal probe rejection')
 const event=await json(eventRef.file)
 assert.equal(event.phase,'probe');assert.ok(event.containerId);assert.ok(Date.now()-Date.parse(event.failedAt)<60000)
 assert.equal(hash(await fs.readFile(event.rawLog)),event.rawSHA256)
 const log=d.runtimeLogEvidence.find(log=>log.buildId===id)
 assert.equal(log.exitCode,null,'candidate was still running before exact stop')
 await manager.refresh(d.instanceId,{build:good})
 d=await manager.select(d.instanceId);assert.equal(d.pendingBuild,null)
 const under=await collectBuilds(manager,d,[d],{dryRun:false})
 assert.ok(!under.some(entry=>entry.buildId===id))
 for(const name of ['source','release'])assert.equal(await exists(join(directory,name)),true)
 // A forward clock seam tests policy expiry without editing the immutable event or sleeping seven days.
 const after=await collectBuilds(manager,d,[d],{dryRun:false,now:Date.parse(event.failedAt)+8*86400000})
 assert.ok(after.some(entry=>entry.buildId===id&&entry.status==='collected'))
 for(const name of ['source','release'])assert.equal(await exists(join(directory,name)),false)
 assert.equal(hash(await fs.readFile(event.rawLog)),event.rawSHA256)
 assert.equal(hash(await fs.readFile(log.file)),log.sha256)
 // An old Build's real unexpected exit must be dated by Docker FinishedAt, not its build mtime.
 const container=d.artifactContainer.id;await run('docker',['kill','--signal=KILL',container])
 const exited=JSON.parse(await run('docker',['inspect',container]))[0]
 await manager.recover(d.instanceId)
 d=await manager.select(d.instanceId)
 const late=d.runtimeFailures.filter(event=>event.buildId===good.buildId).at(-1),lateEvent=await json(late.file)
 assert.equal(lateEvent.phase,'runtime-exit');assert.equal(lateEvent.failedAt,exited.State.FinishedAt)
 return {id:'P2-S1',status:'passed',fault:'real-owned-ready-peer-wrong-identity',faultRoute:fault,negativeCandidate:{buildId:id,sourceHash:candidate.source.sourceHash,artifactSHA256:candidate.artifactSHA256},probeFailure:event,lateRuntimeFailure:lateEvent,rollback:good.buildId,referencesReleased:true,underSevenDays:'retained',expiredUnreferenced:'collected',rawLogs:'retained'}
}
