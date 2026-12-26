import * as fs from 'node:fs/promises'
import { join } from 'node:path'
import { hash,fail } from './core.mjs'
import { loadArtifact,recheckArtifact,releasePath } from './artifact.mjs'
export async function fixtureHash(build,version=''){
 const inputs=await Promise.all(['e2e-fixture.py','starter_fixture.py'].map(name=>fs.readFile(releasePath(build,name))))
 if(version.startsWith('module:')){const module=version.slice(7).replace(/\/v1$/,''),recipes=JSON.parse(await fs.readFile(releasePath(build,'module-fixtures.json')));if(!recipes[module])fail('module fixture missing from immutable artifact');inputs.push(Buffer.from(JSON.stringify(recipes[module])))}
 return hash(Buffer.concat(inputs))
}
export async function candidateBuild(d,id=d.pendingBuild?.buildId){
 if(!id)fail('a built candidate is required')
 if(id===d.build?.buildId)return recheckArtifact(d.build,{allowDirty:d.mode!=='test'})
 if(!/^[a-f0-9-]{36}$/.test(id))fail('invalid candidate build ID')
 const candidate=await loadArtifact(join(d.pendingBuild?.buildId===id&&d.pendingBuild.releaseDirectory?d.pendingBuild.releaseDirectory:join(d.root,'builds',id,'release'),'manifest.json'),{allowDirty:true});
 if(d.pendingBuild?.buildId===id&&d.pendingBuild.artifactSHA256&&candidate.artifactSHA256!==d.pendingBuild.artifactSHA256)fail('pending artifact hash changed');if(candidate.buildId!==id)fail('candidate identity mismatch');return candidate
}
export async function fixturePlan(d){
 const candidate=await candidateBuild(d),codeSHA256=await fixtureHash(candidate,d.dataset.fixtureVersion)
 const plan={format:'starter-preview-fixture-compatibility/v1',instanceId:d.instanceId,allocationId:d.allocationId,datasetId:d.dataset.datasetId,fixtureVersion:d.dataset.fixtureVersion,fromCodeSHA256:d.dataset.fixtureCodeSHA256,toCodeSHA256:codeSHA256,candidateBuildId:candidate.buildId,artifactSHA256:candidate.artifactSHA256,action:'record compatibility only; no seed, grant or password replay'}
 return {plan,planSHA256:hash(JSON.stringify(plan)),candidate}
}
export async function resetPlan(d,fixture,id){
 if(d.targetKind!=='artifact'||!['ready','stopped'].includes(d.state)||d.datasetOwner||!['roles-basic','none'].includes(fixture))fail('reset requires an artifact and explicit roles-basic|none fixture')
 if(d.cleanupJournal)fail('cleanup in progress')
 if(d.resetJournal&&['stopping','creating','starting','failed-recovery-required'].includes(d.resetJournal.stage))fail('pending reset needs exact reset-recover before a new reset')
 if((d.retiredDatasets||[]).length)fail('retired Dataset retention budget full; explicitly purge its exact identity before another reset')
 const candidate=await candidateBuild(d,id||d.build.buildId)
 const plan={format:'starter-preview-reset/v1',instanceId:d.instanceId,allocationId:d.allocationId,fromDatasetId:d.dataset.datasetId,fromBuildId:d.build.buildId,fromRealmId:d.idp?.realmId||null,replaceIdentity:Boolean(d.tls),toBuildId:candidate.buildId,artifactSHA256:candidate.artifactSHA256,fixture,retainOldDataset:true,rotateRuntimeKeys:true}
 return {plan,planSHA256:hash(JSON.stringify(plan)),candidate}
}
