#!/usr/bin/env node
import {setup} from './preview-setup.mjs'
import {timed} from './runtime-env/timing.mjs'
import {nativeBrowserTemp} from './runtime-env/native-browser-temp.mjs'
import {datasetPrivate} from './runtime-env/state.mjs'
import { parseArgs } from 'node:util'
import * as fs from 'node:fs/promises'
import { join,resolve } from 'node:path'
import { selectSuites,suites,moduleSuite,suiteDirectory } from './runtime-env/suites.mjs'
import { Environment,describe } from './runtime-env/environment.mjs'
import {isTunnelSuite,tunnelProfile} from './runtime-env/tunnel-profile.mjs'
import {verifyFixtureImage} from './runtime-env/tunnel-images.mjs'
import {gatewayProxyEvidence,browserFailureEvidence} from './runtime-env/tunnel-proxy-evidence.mjs'
import { home,uuid,run,write,json,hash,fail,installCancellation,withCleanup } from './runtime-env/core.mjs'
import { build as buildArtifact } from './runtime-env/build.mjs'
import {prepareBrowserSource,releaseBrowserSource} from './runtime-env/browser.mjs'
import { loadArtifact } from './runtime-env/artifact.mjs'
import { prepareEmbeddedSamples } from './runtime-env/embedded-fixture.mjs'
import { caseResults,requireCompleteResult,escapeCaseTitle,requireCaseIdentity } from './runtime-env/results.mjs'
import { publishServiceLogs,secretValues,secureEvidence } from './runtime-env/evidence.mjs'
import { fingerprint,checkoutSource } from './runtime-env/source.mjs'
import { probe } from './runtime-env/probe.mjs'
const cancellation=installCancellation()
async function main(){
 const {values}=parseArgs({options:{suite:{type:'string'},'parallel-dev':{type:'boolean'},source:{type:'string'},artifact:{type:'string'},target:{type:'string'},case:{type:'string'}}})
 const selected=selectSuites(values.suite)
 if(values['parallel-dev']&&(!values.source||values.case||selected.length<2||
  selected.some(s=>suites[s]?.kind!=='dev-fixture'||s==='oidc')))fail('parallel execution requires independent development suites')
 if(process.env.STARTER_E2E_SUITE&&process.env.STARTER_E2E_SUITE!==values.suite)fail('conflicting suite environment and explicit selection')
 for(const key of ['APPLICATION','ROLES','CUSTOMERS','PROVISIONING','ATTACHMENTS','MEMBERS','ADMIN_BOUNDARY','MODULE'])if(process.env['STARTER_E2E_'+key])fail('retired ambiguous suite flag: STARTER_E2E_'+key)
 if(process.env.STARTER_E2E_KEYCLOAK_ISSUER)fail('external issuer hint refused; common runner creates its own owned realm/client')
 if(values.case&&(selected.length!==1||values.target))fail('explicit case requires one suite and a new source/artifact test run')
 if([values.source,values.artifact,values.target].filter(Boolean).length!==1)fail('exactly one source/artifact/target required')
 const artifact=values.artifact?await loadArtifact(values.artifact):null
 const sourceCommit=values.source||artifact?.source.commit
 const definitions={...suites}
 if(!values.target){if(!/^[a-f0-9]{40}$/.test(sourceCommit))fail('source requires full immutable commit SHA');for(const suite of selected.filter(s=>s.startsWith('module:')))definitions[suite]=await moduleSuite(process.cwd(),sourceCommit,suite)}
 await timed('e2e-preflight','preparation',()=>setup({suite:values.suite,signal:cancellation}))
 const manager=new Environment();await manager.init()
 if(values.target){
  if(selected.length!==1||selected[0]!=='smoke')fail('existing human preview permits only non-mutating smoke')
  const target=await json(resolve(values.target));if(target.format!=='starter-environment/v1'||target.targetKind!=='artifact')fail('invalid target descriptor')
  const actual=await manager.select(target.instanceId)
  if(actual.allocationId!==target.allocationId||actual.mode!==target.mode||actual.dataset?.datasetId!==target.dataset?.datasetId||actual.build?.buildId!==target.build?.buildId||actual.build?.artifactSHA256!==target.build?.artifactSHA256||actual.source?.sourceHash!==target.source?.sourceHash||actual.origins.local!==target.origins.local||actual.state!=='ready')fail('target allocation/source/artifact/Dataset/origin mismatch')
  await probe(actual.origins.local,actual,actual.build)
  console.log(JSON.stringify({format:'starter-test-result/v1',status:'passed',layer:'probe',instanceId:actual.instanceId,source:actual.source,buildId:actual.build.buildId,artifactSHA256:actual.build.artifactSHA256}));return
 }
 if(!/^[a-f0-9]{40}$/.test(sourceCommit))fail('source requires full immutable commit SHA')
 if(values.artifact&&selected.some(s=>definitions[s].kind!=='artifact'))fail('artifact cannot be mixed with dev-fixture suites')
 if(selected.some(s=>['smoke','downstream'].includes(s)))fail('smoke requires target; downstream uses generated-application adapter')
 let groups=[selected]
 if(values['parallel-dev']){
  const registry=await manager.registry()
  const occupied=new Set(registry.instances.filter(d=>!d.destroyed).map(d=>d.slot))
  if(registry.slots.filter(slot=>!occupied.has(slot)).length>=2){
   // The product journey accounts for about half of the live cases.
   const heavy=selected.includes('product-experience')?'product-experience':selected[0]
   groups=[[heavy],selected.filter(name=>name!==heavy)]
  }
 }
 // One run, checkout and reusable build per worker. Join cleanup even when a
 // sibling cannot start. Neither a later success nor cancellation masks failure.
 // Disk budget probes walk the entire scratch directory. Don't remove a
 // worker's source while its sibling can still be measuring that directory.
 const workers=groups.map(()=>Promise.withResolvers())
 const drained=Promise.all(workers.map(w=>w.promise))
 const outcomes=await Promise.allSettled(groups.map((group,i)=>{
  const done=workers[i].resolve
  const drain=()=>{done();return drained}
  // Also unblock siblings if startup fails before reaching cleanup.
  return runGroup(group,{manager,sourceCommit,artifact,definitions,values,drain}).finally(done)
 }))
 const error=outcomes.find(o=>o.status==='rejected')
 if(error)throw error.reason
 process.exitCode=outcomes.every(o=>o.value===true)?0:1
}

async function runGroup(selected,{manager,sourceCommit,artifact,definitions,values,drain}){
 const runId=uuid(),root=join(home(),'runs',runId);await fs.mkdir(root,{recursive:true,mode:0o700})
 const worktree=join(root,'worktree'),results=[]
 await write(join(root,'suites.json'),{format:'starter-suite-paths/v1',entries:selected.map(suite=>({suite,directory:suiteDirectory(suite)}))})
 let failed=false,devSourceRef,browserSourceRef
 async function prepare(suite){
  const embedded=definitions[suite].kind==='artifact'
  const d=await timed('fixture-prepare','preparation',()=>manager.prepareRun(embedded?artifact:sourceCommit,isTunnelSuite(suite)?tunnelProfile(suite).fixture:embedded?(definitions[suite].module?'module:'+definitions[suite].module:'embedded-delivery'):'dev:'+suite,{worktree,clean:true,targetKind:isTunnelSuite(suite)?'tunnel-topology':embedded?'artifact':'dev-fixture',build:embedded?artifact:undefined,suite,runId,devSourceRef:embedded?undefined:devSourceRef}))
  if(d.devSourceRef)devSourceRef=d.devSourceRef
  return d
 }
 async function close(d){if(d)await timed('fixture-close','cleanup',()=>manager.closeRun(d.instanceId,d.allocationId))}
 async function playwright(d,suite,evidence,extra=[]){
  const embedded=definitions[suite].kind==='artifact',target=join(evidence,'target.json')
  await write(target,describe(d))
  const runtime=embedded?{}:await json(d.privateEnvironmentFile)
  const testEnv=d.testEnvironmentFile?await json(d.testEnvironmentFile):{}
  const env={...process.env,...runtime,...testEnv,...(embedded?{}:{TMPDIR:await nativeBrowserTemp(manager.root)}),STARTER_E2E_SUITE:suite,STARTER_E2E_TARGET:target,...(embedded?{STARTER_E2E_PERSONAS:datasetPrivate(d.dataset,'personas.json'),...(definitions[suite].module?{STARTER_E2E_MODULE_FILES:JSON.stringify(definitions[suite].files)}:{})}:{})}
  const web=embedded?join(browserSourceRef.directory,'source/web'):join(d.devDirectory,'source/web')
  const config=embedded?['--config='+ (isTunnelSuite(suite)?'playwright.tunnel.config.js':'playwright.artifact.config.js')]:[]
  return {env,web,args:['pnpm','exec','playwright','test',...config,'--project='+suite,...extra]}
 }
 try{
  await timed('e2e-checkout','preparation',()=>checkoutSource(process.cwd(),worktree,sourceCommit,artifact?.source))
  if(artifact&&(await fingerprint(worktree)).sourceHash!==artifact.source.sourceHash)fail('artifact source does not match exact case checkout')
  const imageKeys=new Set(selected.filter(isTunnelSuite).flatMap(suite=>tunnelProfile(suite).images))
  if(imageKeys.size)await timed('fixture-image-preparation','preparation',async()=>{
   for(const name of imageKeys)await verifyFixtureImage(worktree,name)
  })
  if(selected.some(s=>definitions[s].kind==='artifact')&&!artifact){const dir=join(root,'artifacts');await fs.mkdir(dir,{mode:0o700});artifact=await buildArtifact(manager.root,worktree,dir,{clean:true})}
  if(selected.some(s=>definitions[s].kind==='artifact'))browserSourceRef=await prepareBrowserSource(manager,worktree,artifact.source,runId)
  for(const suite of selected){
   let first
   const suiteRoot=join(root,suiteDirectory(suite));await fs.mkdir(suiteRoot,{mode:0o700})
   try{
    first=await prepare(suite)
    const listCommand=await playwright(first,suite,suiteRoot,['--list','--reporter=json'])
    const raw=await timed('case-discovery','preparation',()=>run('corepack',listCommand.args,{cwd:listCommand.web,env:listCommand.env}))
    const inventory=caseResults(JSON.parse(raw),suite)
    if(!inventory.length)fail('zero matched tests')
    await fs.writeFile(join(suiteRoot,'case-inventory.json'),raw,{mode:0o600})
    // Pure mocked integration has no mutable backend state. Every live case gets a new Dataset/personas.
    let selections=suite==='frontend-integration'?[null]:inventory
    if(values.case){selections=inventory.filter(c=>c.caseId===values.case||c.title===values.case);if(selections.length!==1)fail('explicit case did not select exactly one discovered case')}
    await write(join(suiteRoot,'selection.json'),{scope:values.case?'explicit-case':'full-suite',discovered:inventory.map(c=>c.caseId),selected:selections[0]===null?inventory.map(c=>c.caseId):selections.map(c=>c.caseId),uncovered:values.case?inventory.filter(c=>!selections.includes(c)).map(c=>c.caseId):[]})
    for(const selection of selections){
     const attemptId=uuid(),evidence=join(suiteRoot,attemptId);await fs.mkdir(evidence,{mode:0o700})
     let d=first,logSecrets=[];first=undefined
     const result={format:'starter-test-result/v1',runId,attemptId,suite,suiteDirectory:suiteDirectory(suite),project:suite,sourceCommit,layer:definitions[suite].layer,targetKind:definitions[suite].kind,selectedCase:selection?.caseId||null,caseCount:selection?1:inventory.length,status:'environment-failed',cleanup:'not-run'}
     try{
      d||=await prepare(suite)
      Object.assign(result,{source:d.source,instanceId:d.instanceId,datasetId:d.dataset.datasetId,origin:d.origins.local,buildId:d.build?.buildId||null,artifactSHA256:d.build?.artifactSHA256||null})
      if(suite==='embedded')await prepareEmbeddedSamples(d)
      const extra=selection?[selection.file,'--grep',escapeCaseTitle(selection.title)+'$']:[]
      const command=await playwright(d,suite,evidence,[...extra,'--retries=0','--reporter=json','--output',join(evidence,'browser')])
      logSecrets= isTunnelSuite(suite)?[]:secretValues({...command.env,...await json(d.privateEnvironmentFile)})
      result.command=['corepack',...command.args];result.status='failed'
      const raw=await timed('case-execution','test',()=>run('corepack',command.args,{cwd:command.web,env:command.env}))
      await fs.writeFile(join(evidence,'raw-result.json'),raw,{mode:0o600});result.rawSHA256=hash(raw)
      const report=JSON.parse(raw);result.cases=caseResults(report,suite);requireCompleteResult(report,result.caseCount);requireCaseIdentity(result.cases,selection?[selection.caseId]:inventory.map(c=>c.caseId))
      result.exitCode=0;result.status='passed'
     }catch(e){
      failed=true;result.error=e.message;result.exitCode=e.exitCode??1
      if(!e.stdout?.length)result.status='environment-failed'
      if(e.stdout){await fs.writeFile(join(evidence,'raw-result.json'),e.stdout,{mode:0o600});result.rawSHA256=hash(e.stdout);try{result.cases=caseResults(JSON.parse(e.stdout),suite)}catch{}}
      await fs.writeFile(join(evidence,'failure.log'),String(e.cause||e.stack),{mode:0o600})
     }finally{
      if(!d){const allocated=(await manager.status()).filter(x=>x.worktree===worktree&&x.mode==='test'&&x.state!=='destroyed');if(allocated.length===1)d=allocated[0]}
      if(!devSourceRef&&d?.devSourceRef)devSourceRef=d.devSourceRef
      try{await close(d);result.cleanup='success'}catch(e){result.cleanup='failed';result.cleanupError=e.message;result.cleanupEvidence=e.cleanupEvidencePath||null;failed=true}
      if(isTunnelSuite(suite))result.gatewayProxy={status:'unavailable',reason:'cleanup-incomplete'}
      if(d&&result.cleanup==='success'){
       const closed=await manager.select(d.instanceId)
       if(isTunnelSuite(suite)){
        result.gatewayProxy=await gatewayProxyEvidence(manager.root,d,closed,result)
        if(result.status==='failed')result.browserFailure=await browserFailureEvidence(manager.root,d,closed,result)
       }
       result.fixture={version:closed.dataset?.fixtureVersion,codeSHA256:closed.dataset?.fixtureCodeSHA256||null,planHashes:closed.dataset?.planHashes||[]}
       result.datasetDataSHA256=closed.dataset?.dataSHA256||null
       result.privateServiceLogs=closed.dataset?.logEvidence||[]
       try{result.rawLogs=isTunnelSuite(suite)?(closed.tunnel.logEvidence||[]).map(({key,sha256,bytes})=>({key,sha256,bytes,classification:'private original only; never published as raw log'})):await publishServiceLogs(d,evidence,logSecrets);result.evidenceStatus='passed'}catch(e){result.evidenceStatus='failed';result.evidenceError=e.message;result.status='failed';failed=true}
      }
      await write(join(evidence,'result.json'),result);await secureEvidence(evidence);results.push(result)
      console.log(JSON.stringify({suite,caseId:result.selectedCase,status:result.status,cleanup:result.cleanup,evidence}))
     }
    }
   }catch(e){failed=true;if(e.stdout?.length)await fs.writeFile(join(suiteRoot,'failed-inventory.json'),e.stdout,{mode:0o600});const raw=String(e.cause||e.stack);await fs.writeFile(join(suiteRoot,'environment-failure.log'),raw,{mode:0o600});await write(join(suiteRoot,'environment-failure.json'),{format:'starter-test-result/v1',status:'environment-failed',suite,sourceCommit,error:e.message,rawLogSHA256:hash(raw),inventorySHA256:e.stdout?.length?hash(e.stdout):null})}
   finally{if(first)await close(first)}
  }
 }catch(error){failed=true;const raw=String(error.cause||error.stack);await fs.writeFile(join(root,'environment-failure.log'),raw,{mode:0o600});await write(join(root,'environment-failure.json'),{status:'environment-failed',sourceCommit,error:error.message,rawLogSHA256:hash(raw)})}finally{
  await withCleanup(async()=>{
   for(const d of (await manager.status()).filter(d=>d.worktree===worktree&&d.mode==='test')){if(!devSourceRef&&d.devSourceRef)devSourceRef=d.devSourceRef;try{await close(d)}catch(e){failed=true;await write(join(root,'cleanup-'+d.instanceId+'.json'),{status:'failed',error:e.message})}}
   await drain()
   if(browserSourceRef){try{await timed('browser-source-release','cleanup',()=>releaseBrowserSource(manager,browserSourceRef))}catch(e){failed=true;await write(join(root,'browser-source-cleanup.json'),{status:'failed',error:e.message})}}
   if(devSourceRef){try{await timed('source-release','cleanup',()=>manager.releaseDevSource(devSourceRef,runId))}catch(e){failed=true;await write(join(root,'source-cleanup.json'),{status:'failed',error:e.message})}}
   try{await timed('e2e-worktree-remove','cleanup',()=>run('git',['worktree','remove','--force',worktree]))}catch(error){failed=true;const raw=String(error.cause||error.stack);await fs.writeFile(join(root,'worktree-cleanup.log'),raw,{mode:0o600});await write(join(root,'worktree-cleanup.json'),{status:'cleanup-failed',sourceCommit,error:error.message,rawLogSHA256:hash(raw)})}
  })
  failed||=!results.length
  await write(join(root,'index.json'),{format:'starter-test-index/v1',runId,sourceCommit,scope:values.case?'explicit-case':'full-suites',status:failed||!results.length?'failed':'passed',results:results.map(r=>({suite:r.suite,suiteDirectory:suiteDirectory(r.suite),caseId:r.selectedCase,status:r.status,source:r.source,buildId:r.buildId,artifactSHA256:r.artifactSHA256,datasetId:r.datasetId,rawSHA256:r.rawSHA256,cleanup:r.cleanup}))})
 }
 return !failed && !cancellation.aborted
}
main().catch(e=>{console.error(JSON.stringify({format:'starter-test-result/v1',status:'environment-failed',error:e.message}));process.exitCode=1})
