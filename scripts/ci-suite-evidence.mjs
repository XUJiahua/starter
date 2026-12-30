#!/usr/bin/env node
// Independent CI check of the existing test-e2e discovery/index/attempt contract.
import * as fs from 'node:fs/promises'
import {join,resolve} from 'node:path'
import {createHash} from 'node:crypto'
import {parseArgs} from 'node:util'
import {pathToFileURL} from 'node:url'
import {suiteDirectory,suites as definitions} from './runtime-env/suites.mjs'
import {caseResults,requireCompleteResult} from './runtime-env/results.mjs'
const uuid=value=>typeof value==='string'&&/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/.test(value)
const digest=value=>typeof value==='string'&&/^[a-f0-9]{64}$/.test(value)
const owns=(object,key)=>Object.hasOwn(object,key)
const validSource=(value,commit)=>value&&value.commit===commit&&digest(value.sourceHash)&&value.dirty===false
function validBuild(value,kind){
 if(!owns(value,'buildId')||!owns(value,'artifactSHA256'))return false
 return kind==='artifact'?uuid(value.buildId)&&digest(value.artifactSHA256):value.buildId===null&&value.artifactSHA256===null
}
const hash=bytes=>createHash('sha256').update(bytes).digest('hex')
async function receipt(path){
 const stat=await fs.lstat(path)
 if(!stat.isFile()||stat.isSymbolicLink()||await fs.realpath(path)!==resolve(path))throw Error('ordinary suite receipt required')
 const bytes=await fs.readFile(path)
 try{return {value:JSON.parse(bytes),sha256:hash(bytes)}}catch{throw Error('invalid suite receipt JSON')}
}
const same=(a,b)=>JSON.stringify(a)===JSON.stringify(b)
const identity=c=>[c.caseId,c.file,c.title,c.project,c.networkMode]
function inventory(rows,suite){
 if(!rows.length||rows.some(c=>[c.caseId,c.file,c.title,c.project].some(v=>typeof v!=='string'||!v.trim())||c.project!==suite)||new Set(rows.map(c=>c.caseId)).size!==rows.length)throw Error('empty, duplicate or invalid discovery identity')
 return new Map(rows.map(c=>[c.caseId,c]))
}
function completeSelection(selection,ids){
 if(selection.scope!=='full-suite'||!Array.isArray(selection.discovered)||!Array.isArray(selection.selected)||!Array.isArray(selection.uncovered)||selection.uncovered.length||!same([...selection.discovered].sort(),ids)||!same([...selection.selected].sort(),ids))throw Error('selection differs from complete discovery inventory')
}
function passed(c){return c.status==='expected'&&Array.isArray(c.attempts)&&c.attempts.length===1&&c.attempts[0].status==='passed'&&c.attempts[0].retry===0}
export async function requireSuiteEvidence(home,source,suites,options={}){
 const {buildId,sourceHash,artifactSHA256}=options
 if(owns(options,'sourceHash')&&!digest(sourceHash)||owns(options,'buildId')&&buildId!==null&&!uuid(buildId)||owns(options,'artifactSHA256')&&artifactSHA256!==null&&!digest(artifactSHA256))throw Error('invalid expected Source/Build identity')
 if(typeof source!=='string'||!/^[a-f0-9]{40}$/.test(source)||!suites.length||new Set(suites).size!==suites.length)throw Error('explicit Source and suite inventory required')
 const datasets=new Set(),sources=new Set()
 const runs=join(home,'runs'),entries=await fs.readdir(runs,{withFileTypes:true}),found=new Map(suites.map(s=>[s,[]]))
 for(const entry of entries){
  if(!entry.isDirectory()||entry.isSymbolicLink())throw Error('ordinary run directory required')
  const root=join(runs,entry.name)
  // starterverify retains its completed diagnostics alongside browser UUID runs.
  // It is not a browser receipt and can never satisfy any requested suite.
  if(/^independent-verifier-[0-9]+$/.test(entry.name)){
   const contextPath=join(root,'context.json'),directory=await fs.lstat(root),contextStat=await fs.lstat(contextPath)
   if(directory.uid!==process.getuid()||(directory.mode&0o777)!==0o700||contextStat.uid!==process.getuid()||(contextStat.mode&0o777)!==0o600||(await fs.readdir(root)).includes('index.json'))throw Error('unsafe independent verifier family')
   const {value:context}=await receipt(contextPath)
   if(!same(Object.keys(context).sort(),['baselineCommit','candidateSha256','report'])||!/^[a-f0-9]{40}$/.test(context.baselineCommit)||!digest(context.candidateSha256)||typeof context.report!=='string'||resolve(context.report)!==context.report)throw Error('incomplete independent verifier context')
   continue
  }
  const indexFile=await receipt(join(root,'index.json')),index=indexFile.value
  if(index.format!=='starter-test-index/v1'||typeof index.sourceCommit!=='string'||!/^[a-f0-9]{40}$/.test(index.sourceCommit)||!uuid(index.runId)||index.runId!==entry.name||!Array.isArray(index.results)||!index.results.length)throw Error('invalid run index')
  if(index.sourceCommit!==source)continue
  for(const suite of suites){
   const kind=suite.startsWith('module:')?'artifact':definitions[suite]?.kind
   if(!['artifact','dev-fixture'].includes(kind))throw Error('unsupported suite producer kind')
   const refs=index.results.filter(r=>r.suite===suite)
   if(!refs.length)continue
   if(index.status!=='passed'||index.scope!=='full-suites')throw Error('full successful run index required')
   const directory=join(root,suiteDirectory(suite)),discoveryFile=await receipt(join(directory,'case-inventory.json')),selectionFile=await receipt(join(directory,'selection.json'))
   const discovered=inventory(caseResults(discoveryFile.value,suite),suite),ids=[...discovered.keys()].sort()
   completeSelection(selectionFile.value,ids)
   const cases=[],attempts=[],used=new Set()
   for(const attempt of await fs.readdir(directory,{withFileTypes:true})){
    if(attempt.isSymbolicLink())throw Error('symlink attempt refused')
    if(!attempt.isDirectory())continue
    const resultFile=await receipt(join(directory,attempt.name,'result.json')),result=resultFile.value
    if(result.format!=='starter-test-result/v1'||!uuid(result.runId)||result.runId!==index.runId||!uuid(result.attemptId)||result.attemptId!==attempt.name||result.suiteDirectory!==suiteDirectory(suite)||result.suite!==suite||result.project!==suite||result.sourceCommit!==source||!validSource(result.source,source)||!uuid(result.datasetId)||result.targetKind!==kind||!validBuild(result,kind)||result.status!=='passed'||result.cleanup!=='success'||result.exitCode!==0||!Array.isArray(result.cases)||result.caseCount!==result.cases.length)throw Error('successful Source-matched attempt required')
    if(owns(options,'buildId')&&result.buildId!==buildId||owns(options,'sourceHash')&&result.source.sourceHash!==sourceHash||owns(options,'artifactSHA256')&&result.artifactSHA256!==artifactSHA256)throw Error('suite Build/Source mismatch')
    const rawFile=await receipt(join(directory,attempt.name,'raw-result.json'))
    if(rawFile.sha256!==result.rawSHA256)throw Error('raw result hash mismatch')
    const raw=caseResults(rawFile.value,suite);requireCompleteResult(rawFile.value,result.caseCount)
    if(!same(raw.map(identity),result.cases.map(identity))||raw.some(c=>!passed(c))||result.cases.some(c=>!passed(c)))throw Error('structured case differs from actual raw result')
    if(result.selectedCase!==null&&(raw.length!==1||raw[0].caseId!==result.selectedCase)||result.selectedCase===null&&!same(raw.map(c=>c.caseId).sort(),ids))throw Error('attempt differs from selected case/group')
    for(const c of raw){if(!discovered.has(c.caseId)||!same(identity(c),identity(discovered.get(c.caseId))))throw Error('executed identity differs from discovery inventory');cases.push({...Object.fromEntries(['caseId','file','title','project','networkMode'].map(k=>[k,c[k]])),executionStatus:'passed',retry:0})}
    const matches=refs.map((r,i)=>({r,i})).filter(({r})=>r.caseId===result.selectedCase&&r.datasetId===result.datasetId)
    if(matches.length!==1||used.has(matches[0].i))throw Error('missing/duplicate index attempt reference')
    const {r:ref,i}=matches[0];used.add(i)
    if(!uuid(ref.datasetId)||!validSource(ref.source,source)||!validBuild(ref,kind)||ref.status!=='passed'||ref.cleanup!=='success'||ref.source?.commit!==source||ref.source.sourceHash!==result.source.sourceHash||ref.buildId!==result.buildId||ref.artifactSHA256!==result.artifactSHA256||ref.rawSHA256!==rawFile.sha256)throw Error('index/result Source/Build/hash/cleanup mismatch')
    if(datasets.has(result.datasetId))throw Error('Dataset reused by multiple attempts')
    datasets.add(result.datasetId)
    sources.add(result.source.sourceHash)
    if(sources.size!==1)throw Error('inconsistent suite Source hashes')
    attempts.push({attemptId:result.attemptId,datasetId:result.datasetId,buildId:result.buildId,artifactSHA256:result.artifactSHA256,sourceHash:result.source.sourceHash,rawSHA256:rawFile.sha256,resultSHA256:resultFile.sha256,cleanup:'success'})
   }
   if(used.size!==refs.length||new Set(cases.map(c=>c.caseId)).size!==cases.length||!same(cases.map(c=>c.caseId).sort(),ids))throw Error('missing/duplicate suite cases or index references')
   found.get(suite).push({suite,runId:index.runId,caseCount:cases.length,inventorySHA256:discoveryFile.sha256,selectionSHA256:selectionFile.sha256,indexSHA256:indexFile.sha256,attempts,cases})
  }
 }
 for(const [suite,records] of found)if(records.length!==1)throw Error('exactly one complete suite execution required: '+suite)
 return {format:'starter-ci-suite-evidence/v1',status:'passed',sourceCommit:source,suites:[...found.values()].flat()}
}
if(process.argv[1]&&import.meta.url===pathToFileURL(process.argv[1]).href){
 const {values}=parseArgs({options:{fixture:{type:'string'},source:{type:'string'},suite:{type:'string'},out:{type:'string'},'require-runtime':{type:'boolean'},'match-build':{type:'boolean'}}})
 const fixture=values.fixture?(await receipt(values.fixture)).value:null
 if(values['require-runtime']&&fixture?.status!=='runtime-passed')throw Error('fresh runtime stage did not complete')
 if(fixture&&!digest(fixture.sourceHash))throw Error('fixture Source hash is required')
 if(values['match-build']&&(!fixture||!uuid(fixture.buildId)||!digest(fixture.artifactSHA256)))throw Error('fixture artifact Build identity is required')
 const report=await requireSuiteEvidence(process.env.STARTER_PREVIEW_HOME,values.source||fixture?.applicationCommit,(values.suite||'').split(',').filter(Boolean),values['match-build']?fixture:{})
 if(values.out)await fs.writeFile(values.out,JSON.stringify(report,null,2)+'\n',{mode:0o600})
 console.log(JSON.stringify({status:report.status,sourceCommit:report.sourceCommit,suites:report.suites.map(({suite,caseCount})=>({suite,caseCount}))}))
}
