#!/usr/bin/env node
// Inventory only: official Playwright discovery executes no fixture, listener or business test.
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {parseArgs} from 'node:util'
import assert from 'node:assert/strict'
import {Environment} from './runtime-env/environment.mjs'
import {checkoutSource,fingerprint} from './runtime-env/source.mjs'
import {prepareBrowserSource,releaseBrowserSource} from './runtime-env/browser.mjs'
import {caseResults} from './runtime-env/results.mjs'
import {suites} from './runtime-env/suites.mjs'
import {run,write,uuid,hash,withCleanup} from './runtime-env/core.mjs'
const {values}=parseArgs({options:{baseline:{type:'string'},source:{type:'string'}}}),manager=new Environment();await manager.init()
const baseline=values.baseline||'b1fe4e6f28c833450c38dcab9b7f9512b0cf4eaa',source=values.source||(await run('git',['rev-parse','HEAD'])).toString().trim(),runId=uuid(),root=join(manager.root,'case-maps',runId),refs=[],paths=[];await fs.mkdir(root,{recursive:true,mode:0o700})
// This gate replays the frozen original inventory. New explicit suites run in
// their own gates and must not be loaded without their Dataset/personas here.
const committed=join(process.cwd(),'plans/PREVIEW-CASE-MAP.json'),expected=JSON.parse(await fs.readFile(committed,'utf8'))
assert.equal(expected.denominator,expected.rows.length)
const projects=[...new Map(expected.rows.map(({project,file})=>[project,{name:project,testMatch:'**/'+file}])).values()],files=projects.map(p=>p.testMatch)
for(const project of projects)assert.equal(project.testMatch,'**/'+suites[project.name].file+'.spec.js','original suite declaration drift')
async function inventory(commit,name){
 const path=join(root,name);await checkoutSource(process.cwd(),path,commit);paths.push(path);const ref=await prepareBrowserSource(manager,path,{commit,...await fingerprint(path)},runId);refs.push(ref)
 const config=join(root,name+'.config.mjs'),settings={testDir:join(ref.directory,'source/web/tests'),fullyParallel:false,workers:1,...(name==='old'?{testMatch:files}:{projects}),use:{baseURL:'http://127.0.0.1:1'}}
 const bytes='export default '+JSON.stringify(settings)+'\n';await fs.writeFile(config,bytes,{mode:0o600})
 let raw;try{raw=await run('corepack',['pnpm','exec','playwright','test','--config',config,'--list','--reporter=json'],{cwd:join(ref.directory,'source/web'),env:{...process.env,STARTER_E2E_SUITE:'app',STARTER_E2E_KEYCLOAK_ISSUER:'http://127.0.0.1:1/realms/discovery-only'}})}catch(error){if(error.stdout)await fs.writeFile(join(root,name+'-inventory.json'),error.stdout,{mode:0o600});await fs.writeFile(join(root,name+'-failure.log'),String(error.cause||error.stack),{mode:0o600});throw error}await fs.writeFile(join(root,name+'-inventory.json'),raw,{mode:0o600});const report=JSON.parse(raw);assert.equal(report.errors?.length||0,0);return {source:ref.source,rawSHA256:hash(raw),configSHA256:hash(bytes),cases:caseResults(report)}
}
let result
try{
 const old=await inventory(baseline,'old'),current=await inventory(source,'current'),rows=[]
 const key=row=>row.file.split('/').at(-1)+'\0'+row.title
 assert.equal(new Set(old.cases.map(key)).size,old.cases.length)
 for(const before of old.cases){const matches=current.cases.filter(after=>key(before)===key(after));assert.equal(matches.length,1,before.title);const after=matches[0];rows.push({file:before.file.split('/').at(-1),title:before.title,oldCaseId:before.caseId,newCaseId:after.caseId,project:after.project,networkMode:after.networkMode,coverageNote:before.title.includes('matching email')?'Historical title. Real same-username local password positive plus unbound SSO refusal. No local email column/collision evidence; separate Go email-claim exclusion assertion.':'Original assertions retained; fixture/lifecycle wiring changed.'})}
 const originalKeys=new Set(old.cases.map(key)),additional=current.cases.filter(row=>!originalKeys.has(key(row)))
 const additionalIdentity=row=>[row.title,row.project,row.networkMode]
 const byTitle=([a],[b])=>a.localeCompare(b)
 assert.deepEqual(additional.map(additionalIdentity).sort(byTitle),[
  ['E+ fault-injected-live Keycloak cookie replacement stops a confirmed batch before the next order','oidc','fault-injected-live'],
  ['E+ fault-injected-live Keycloak cookie replacement stops a confirmed batch before the automatic list reload','oidc','fault-injected-live'],
  ['E+ fault-injected-live Keycloak link completion is never replayed after the response is lost','oidc','fault-injected-live'],
  ['E+ fault-injected-live Keycloak switch after account check rejects the first PATCH','oidc','fault-injected-live'],
  ['E+ fault-injected-live Keycloak switch after account check rejects the first CSV read','oidc','fault-injected-live'],
  ['fault-injected-live committed membership create with gateway 502 keeps the form locked after reading','members','fault-injected-live'],
  ['fault-injected-live member state waits for row reload before the next audited action','members','fault-injected-live'],
  ['fault-injected-live committed role create with gateway 502 locks confirmation until manual resolution','roles','fault-injected-live'],
  ['R1 ST1 captcha failures use safe localized messages in zh-CN','frontend-integration','mocked'],
  ['R1 ST1 captcha failures use safe localized messages in en-US','frontend-integration','mocked'],
  ['R1 ST1 superseded and old-session captcha failures remain silent','frontend-integration','mocked'],
  ['confirmed identity pins bootstrap, governance, projects and binary requests','frontend-integration','mocked'],
  ['E+ late account refusals cannot expire another view or a replacement login','frontend-integration','mocked'],
  ['record editor keeps footer focus while opening at 320px','frontend-integration','mocked'],
  ['E+ remounting an unfinished link locks account changes without repeating completion','frontend-integration','mocked'],
  ['E+ closing another tab cannot reopen a link callback in progress','frontend-integration','mocked'],
  ['E+ an in-flight link can close its active account tab without returning','frontend-integration','mocked'],
  ['late detail responses respect drawer navigation focus','frontend-integration','mocked'],
  ['leaving attachments while an upload is pending stops the remaining queue','attachments','fault-injected-live'],
  ['returning from a pending detail keeps the shared list usable','frontend-integration','mocked'],
  ['unknown upload locks new uploads and stops the remaining files until outcome review','attachments','fault-injected-live'],
  ['workspace New shortcut opens the editor once and drops the flag','customers','live'],
  ['foreign tenant notice names the opened space, closes to the main region and clears on navigation','frontend-integration','mocked'],
  ['a cancelled foreign-tenant navigation leaves no notice for the next navigation','frontend-integration','mocked']
 ].sort(byTitle),'unexpected additions or provenance in original-suite inventory')
 assert.equal(rows.length+additional.length,current.cases.length);result={format:'starter-case-migration/v1',status:'passed',scope:'discovery-only; no live test PASS implied',baseline:old.source.commit,source:current.source.commit,oldInventorySHA256:old.rawSHA256,newInventorySHA256:current.rawSHA256,denominator:rows.length,rows,additionalDenominator:additional.length,additional}
 const identity=rows=>rows.map(({file,title,oldCaseId,newCaseId,project})=>({file,title,oldCaseId,newCaseId,project}));assert.deepEqual(identity(rows),identity(expected.rows),'original case IDs/projects differ from reviewed map')
 await write(join(root,'case-map.json'),result)
 console.log(JSON.stringify({status:'passed',denominator:rows.length,evidence:root}))
}catch(error){const raw=String(error.cause||error.stack);await fs.writeFile(join(root,'failure.log'),raw,{mode:0o600});await write(join(root,'failure.json'),{status:'environment-failed',scope:'discovery-only',baseline,source,error:error.message,rawLogSHA256:hash(raw)});throw error}finally{await withCleanup(async()=>{for(const ref of refs)await releaseBrowserSource(manager,ref);for(const path of paths)await run('git',['worktree','remove','--force',path])})}
