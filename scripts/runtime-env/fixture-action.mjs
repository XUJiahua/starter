import * as fs from 'node:fs/promises'
import { join,dirname } from 'node:path'
import { hash,fail } from './core.mjs'
import {registeredBuild} from './build.mjs'
import { loadArtifact,recheckArtifact,releasePath,assertArtifactIdentity,releaseIdentitySHA256 } from './artifact.mjs'
export async function fixtureHash(build,version=''){
 const inputs=await Promise.all(['e2e-fixture.py','starter_fixture.py'].map(name=>fs.readFile(releasePath(build,name))))
 if(version.startsWith('module:')){const module=version.slice(7).replace(/\/v1$/,''),recipes=JSON.parse(await fs.readFile(releasePath(build,'module-fixtures.json')));if(!recipes[module])fail('module fixture missing from immutable artifact');inputs.push(Buffer.from(JSON.stringify(recipes[module])))}
 return hash(Buffer.concat(inputs))
}
export async function candidateBuild(d,id=d.pendingBuild?.buildId,supplied){
 if(!id)fail('a built candidate is required')
 if(!/^[a-f0-9-]{36}$/.test(id))fail('invalid candidate build ID')
 const options={allowDirty:d.mode!=='test'}
 const pending=d.pendingBuild?.buildId===id?d.pendingBuild:null
 const directory=join(d.root,'builds',id),external=supplied||pending
 let candidate
 if(supplied&&supplied.buildId!==id)fail('candidate identity mismatch')
 if(!supplied&&id===d.build?.buildId)candidate=await recheckArtifact(d.build,options)
 else if(external&&external.releaseDirectory!==join(directory,'release')){
  if(!external.releaseDirectory||external.directory!==dirname(external.releaseDirectory))fail('retained build identity mismatch')
  candidate=await loadArtifact(join(external.releaseDirectory,'manifest.json'),options)
 }else candidate=await registeredBuild(directory,id,options)
 for(const stored of [d.build,d.previousBuild,pending,supplied]){
  if(stored?.buildId===id)assertArtifactIdentity(stored,candidate)
 }
 return candidate
}
export async function fixturePlan(d){
 const candidate=await candidateBuild(d),codeSHA256=await fixtureHash(candidate,d.dataset.fixtureVersion)
 const plan={format:'starter-preview-fixture-compatibility/v1',instanceId:d.instanceId,allocationId:d.allocationId,datasetId:d.dataset.datasetId,fixtureVersion:d.dataset.fixtureVersion,fromCodeSHA256:d.dataset.fixtureCodeSHA256,toCodeSHA256:codeSHA256,candidateBuildId:candidate.buildId,artifactSHA256:candidate.artifactSHA256,releaseIdentitySHA256:releaseIdentitySHA256(candidate),action:'record compatibility only; no seed, grant or password replay'}
 return {plan,planSHA256:hash(JSON.stringify(plan)),candidate}
}
export async function resetPlan(d,fixture,id){
 if(d.targetKind!=='artifact'||!['ready','stopped'].includes(d.state)||d.datasetOwner||!['roles-basic','none'].includes(fixture))fail('reset requires an artifact and explicit roles-basic|none fixture')
 if(d.cleanupJournal)fail('cleanup in progress')
 if(d.resetJournal&&['stopping','creating','starting','failed-recovery-required'].includes(d.resetJournal.stage))fail('pending reset needs exact reset-recover before a new reset')
 if((d.retiredDatasets||[]).length)fail('retired Dataset retention budget full; explicitly purge its exact identity before another reset')
 const candidate=await candidateBuild(d,id||d.build.buildId)
 const plan={format:'starter-preview-reset/v1',instanceId:d.instanceId,allocationId:d.allocationId,fromDatasetId:d.dataset.datasetId,fromBuildId:d.build.buildId,fromRealmId:d.idp?.realmId||null,replaceIdentity:Boolean(d.tls),toBuildId:candidate.buildId,artifactSHA256:candidate.artifactSHA256,releaseIdentitySHA256:releaseIdentitySHA256(candidate),fixture,retainOldDataset:true,rotateRuntimeKeys:true}
 return {plan,planSHA256:hash(JSON.stringify(plan)),candidate}
}
