import './release.test.mjs'
import './tests/local-plan.mjs'
import './integration-candidate.test.mjs'
import test from 'node:test'
import assert from 'node:assert/strict'
import {mkdtempSync,writeFileSync,mkdirSync,symlinkSync,readFileSync,rmSync,chmodSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {execFileSync} from 'node:child_process'
import {spawnSync} from 'node:child_process'
import {classify,eventRefs,parseLaneDirective,resolveJobs,applyDirective} from './ci-lanes.mjs'
import {inventory,requireAllNeeds,partialReport,PARTIAL_NOTICE} from './require-starter-gates.mjs'
test('ordinary Starter guides use docs while mixed code and governance changes stay full',()=>{
 const original=process.cwd(),dir=mkdtempSync(join(tmpdir(),'ci-guide-paths-'))
 const git=(...a)=>execFileSync('git',a,{encoding:'utf8'}).trim()
 try{
  process.chdir(dir);git('init','-q');git('config','user.email','ci@example.invalid');git('config','user.name','CI')
  writeFileSync('README.md','base\n');git('add','.');git('commit','-qm','base');const base=git('rev-parse','HEAD')
  const commit=()=>{git('add','-A');git('commit','-qm','case');return git('rev-parse','HEAD')}
  const guides=['README','architecture','operations','production-delivery','advanced-modules','tunnel'].map(name=>'docs/starter/'+name+'.md')
  for(const path of guides){
   git('reset','--hard',base);mkdirSync('docs/starter',{recursive:true});writeFileSync(path,'# Usage\n')
   const added=commit();assert.equal(classify(base,added).lane,'docs',path+' added')
   writeFileSync(path,'# Updated usage\n');assert.equal(classify(added,commit()).lane,'docs',path+' modified')
  }
  for(const path of ['AGENT.MD','AGENTS.md','CONTRIBUTING.md','aiDoc/security/policy.md','docs/starter/handoff.md','docs/starter/starter-contract.md','docs/starter/development-workflow.md','plans/archive/README.md','plans/009-DECISIONS.md','plans/009-LEDGER.md','contracts/test.md','contracts/advanced/tunnel.json','scripts/ci-lanes.mjs','scripts/require-starter-gates.mjs','scripts/ci-inventory.json','.github/workflows/ci.yaml','server/app.go','web/src/app.vue','web/package.json','pnpm-lock.yaml','docs/starter/unreviewed.md']){
   git('reset','--hard',base);mkdirSync('docs/starter',{recursive:true});writeFileSync('docs/starter/tunnel.md','# Usage\n');mkdirSync(join(path,'..'),{recursive:true});writeFileSync(path,'changed\n')
   assert.equal(classify(base,commit()).lane,'full','mixed guide and '+path)
  }
 }finally{process.chdir(original);rmSync(dir,{recursive:true,force:true})}
})
test('newly approved guides retain mode, symlink, deletion, rename and text rejection',()=>{
 const original=process.cwd(),dir=mkdtempSync(join(tmpdir(),'ci-guide-types-'))
 const git=(...a)=>execFileSync('git',a,{encoding:'utf8'}).trim()
 try{
  process.chdir(dir);git('init','-q');git('config','user.email','ci@example.invalid');git('config','user.name','CI');git('config','core.filemode','true')
  const path='docs/starter/tunnel.md';mkdirSync('docs/starter',{recursive:true});writeFileSync(path,'# Usage\n');git('add','.');git('commit','-qm','base');const base=git('rev-parse','HEAD')
  const commit=()=>{git('add','-A');git('commit','-qm','case');return git('rev-parse','HEAD')}
  const changes=[()=>chmodSync(path,0o755),()=>{rmSync(path);symlinkSync('target',path)},()=>rmSync(path),()=>git('mv',path,'docs/starter/moved.md'),()=>writeFileSync(path,Buffer.from([255])),()=>writeFileSync(path,'text\0binary')]
  for(const change of changes){git('reset','--hard',base);change();assert.equal(classify(base,commit()).lane,'full')}
 }finally{process.chdir(original);rmSync(dir,{recursive:true,force:true})}
})
test('real git changes and unsafe boundaries fail closed',()=>{
 const original=process.cwd(),dir=mkdtempSync(join(tmpdir(),'ci-lanes-'))
 const git=(...a)=>execFileSync('git',a,{encoding:'utf8'}).trim()
 try{
  process.chdir(dir);git('init','-q');git('config','user.email','ci@example.invalid');git('config','user.name','CI')
  writeFileSync('README.md','first\n');git('add','.');git('commit','-qm','base');const base=git('rev-parse','HEAD')
  function commit(){git('add','-A');git('commit','-qm','case');return git('rev-parse','HEAD')}
  writeFileSync('README.md','second\n');assert.equal(classify(base,commit()).lane,'docs')
  for(const path of ['scripts/ci-lanes.mjs','.github/workflows/test.yml','web/test.js','contracts/test.md','docs/unknown.md','pnpm-lock.yaml']){
   git('reset','--hard',base);mkdirSync(join(path,'..'),{recursive:true});writeFileSync(path,'x');assert.equal(classify(base,commit()).lane,'full',path)
  }
  git('reset','--hard',base);git('mv','README.md','moved.md');assert.equal(classify(base,commit()).lane,'full')
  git('reset','--hard',base);rmSync('README.md');assert.equal(classify(base,commit()).lane,'full')
  git('reset','--hard',base);rmSync('README.md');symlinkSync('target','README.md');assert.equal(classify(base,commit()).lane,'full')
  git('reset','--hard',base);writeFileSync('README.md',Buffer.from([255]));assert.equal(classify(base,commit()).lane,'full')
  git('reset','--hard',base);writeFileSync(Buffer.concat([Buffer.from(dir+'/'),Buffer.from([255])]),'x');assert.equal(classify(base,commit()).lane,'full')
  for(const bad of [undefined,'0'.repeat(40),'a'.repeat(40),'x'])assert.equal(classify(bad,base).lane,'full')
  assert.equal(classify(base,base).lane,'full')
 }finally{process.chdir(original);rmSync(dir,{recursive:true,force:true})}
})
test('event identity uses current base and never dispatch override',()=>{
 const p={pull_request:{base:{sha:'new-base'},head:{sha:'head'}},before:'before',inputs:{lane:'docs'}}
 assert.deepEqual(eventRefs('pull_request',p,'merge'),{base:'new-base',head:'head'})
 assert.deepEqual(eventRefs('push',p,'pushhead'),{base:'before',head:'pushhead'})
 assert.equal(eventRefs('workflow_dispatch',p,'head').base,null)
})
test('every active inventory rejects failed cancelled skipped missing and absent report',()=>{
 const all=['changes',...inventory.docs,...inventory.draft,...inventory.full]
 for(const lane of ['docs','full']){
  const active=['changes',...inventory[lane]],needs=Object.fromEntries(all.map(id=>[id,{result:active.includes(id)?'success':'skipped',...(id==='changes'?{outputs:{lane}}:{})}]))
  assert.deepEqual(requireAllNeeds(needs,lane),active)
  for(const id of active)for(const result of ['failure','cancelled','skipped',undefined])assert.throws(()=>requireAllNeeds({...needs,[id]:{result}},lane))
  for(const id of all){const missing={...needs};delete missing[id];assert.throws(()=>requireAllNeeds(missing,lane))}
  assert.throws(()=>requireAllNeeds({...needs,extra:{result:'success'}},lane));assert.throws(()=>requireAllNeeds({...needs,changes:{result:'success'}},lane))
  assert.throws(()=>requireAllNeeds(needs,'unknown'));assert.throws(()=>requireAllNeeds(needs));assert.throws(()=>requireAllNeeds(needs,''))
 }
})
test('real YAML graph and exact gate inventory agree; original acceptance commands retained',()=>{
 const wf=readFileSync('.github/workflows/ci.yaml','utf8'),jobs=wf.split('\njobs:\n')[1],names=[...jobs.matchAll(/^  ([\w-]+):$/gm)].map(m=>m[1]),expected=['changes',...inventory.docs,...inventory.draft,...inventory.full]
 assert.deepEqual(names.filter(n=>n!=='starter-gate').sort(),[...expected].sort())
 const gate=jobs.split('\n  starter-gate:')[1];assert.deepEqual(gate.match(/needs: \[([^\]]+)\]/)[1].split(',').map(x=>x.trim()).sort(),[...expected].sort())
 for(const id of inventory.full){const chunk=jobs.split(`  ${id}:\n`)[1].split(/^  [\w-]+:/m)[0];assert.match(chunk,/needs: .*changes/);assert.ok(chunk.includes(`\n    if: needs.changes.outputs.lane == 'full' || contains(needs.changes.outputs.jobs, ',${id},')\n`),id)}
 for(const command of ['scripts/verify-default-experience.py','scripts/verify-delivery.py','scripts/verify-fresh-application.py','scripts/verify-fresh-runtime.py','scripts/verify-fresh-browser-retention.py','bash scripts/verify.sh','--suite module-quality','--suite module:stocktasks','STARTER_E2E_SUITE=oidc'])assert.ok(wf.includes(command),command)
 assert.equal((wf.match(/python3 scripts\/verify-fresh-application.py/g)||[]).length,1)
 const needsOf=id=>jobs.split(`  ${id}:\n`)[1].split(/^  [\w-]+:/m)[0].match(/needs: ([^\n]+)/)[1]
 for(const id of ['preview-manager','delivery','module-quality'])assert.equal(needsOf(id),'[changes, release]')
 for(const id of ['fresh-runtime','fresh-verify','fresh-postgres','fresh-dependencies','fresh-oidc','fresh-retention'])assert.equal(needsOf(id),'[changes, fresh-prepare]')
 for(const id of ['release','default-shape','fresh-prepare'])assert.equal(needsOf(id),'changes')
 assert.match(jobs.split('  fresh-prepare:\n')[1].split(/^  [\w-]+:/m)[0],/fetch-depth: 0/,'transport requires complete ancestry')
 for(const id of ['fresh-runtime','fresh-verify','fresh-oidc'])assert.match(jobs.split(`  ${id}:\n`)[1].split(/^  [\w-]+:/m)[0],/name: Independently require complete declared suite receipts\n        run: node scripts\/ci-suite-evidence.mjs/,'receipt guard must be a separate step outside stage stdin')
 const frozen=JSON.parse(readFileSync('plans/010-BASELINE.json','utf8'))
 // The frozen baseline predates retiring the self-managed TLS job (Starter no longer manages CA/certificate files).
 const retired=new Set(['strict-tls'])
 for(const id of frozen.jobs.filter(id=>id!=='starter-gate'&&!retired.has(id)))assert.ok(inventory.full.includes(id),'original job retained: '+id)
 for(const id of retired)assert.ok(!inventory.full.includes(id)&&!names.includes(id),'retired job removed: '+id)
 // Pin event transitions, including same-SHA Draft to Ready and Ready to Draft.
 assert.equal(wf.match(/^on:\n([\s\S]*?)(?=^\S)/m)[1].trimEnd(),[
  '  pull_request:',
  '    types: [opened, synchronize, reopened, ready_for_review, converted_to_draft]',
  '  push:',
  '    branches: [main]',
  '  workflow_dispatch:',
 ].join('\n'))
 assert.doesNotMatch(wf,/paths-ignore|types:.*edited/)
})

test('unknown inventory format is rejected',()=>{const original=inventory.format;try{inventory.format='unknown';assert.throws(()=>requireAllNeeds({},'full'),/inventory/)}finally{inventory.format=original}})

// 008/main integration: assert the real producer-to-independent-guard seam,
// keeping original full10 fixture history separate from the current11/76.
test('full verification guard and parallel shape jobs preserve current 008 acceptance',()=>{
 const wf=readFileSync('.github/workflows/ci.yaml','utf8'),jobs=wf.split('\njobs:\n')[1]
 const chunk=id=>jobs.split(`  ${id}:\n`)[1].split(/^  [\w-]+:/m)[0]
 const required=['app','frontend-integration','presentation','product-experience','roles','workorders','admin-boundary','members','attachments','provisioning','customers']
 const verify=readFileSync('scripts/verify.sh','utf8'),produced=[...verify.matchAll(/corepack pnpm run test:e2e --suite ([\w,-]+)/g)].flatMap(m=>m[1].split(','))
 assert.deepEqual(produced,required)
 // starterverify invokes verify-generated-web.mjs against downstream dependencies.
 assert.match(chunk('fresh-verify'),/if \[\[ "\$\{\{ matrix\.part \}\}" != e2e \]\]; then\s+cd "\$RUNNER_TEMP\/starter-fresh\/application\/web"\s+corepack pnpm install --frozen-lockfile/)
 assert.deepEqual(chunk('fresh-verify').match(/ci-suite-evidence\.mjs[^\n]*--suite ([\w,-]+)/)[1].split(','),required)
 const frontend=chunk('frontend');assert.match(frontend,/STARTER_E2E_SUITE: 'product-experience'/)
 const shapes=chunk('default-shape')
 for(const command of ['python3 scripts/verify-default-experience.py --out "$RUNNER_TEMP/starter-default-product"','python3 scripts/verify-default-experience.py --module inventory --out "$RUNNER_TEMP/starter-noenum-product"','python3 scripts/verify-default-experience.py --columns-subset --out "$RUNNER_TEMP/starter-columns-subset-product"','python3 scripts/verify-default-experience.py --module fieldmatrix --out "$RUNNER_TEMP/starter-fieldmatrix-product"']){
  assert.ok(shapes.includes(command),command);assert.equal(wf.split(command).length-1,1,'exactly one shape producer')
 }
 assert.equal((shapes.match(/bash scripts\/ci-step.sh <<'STARTER_CI_STAGE'/g)||[]).length,5,'four shapes and unchanged-source stage use private stdin-isolated runner')
 for(const out of ['starter-default-product','starter-noenum-product','starter-columns-subset-product','starter-fieldmatrix-product']){
  assert.ok(shapes.includes('${{ runner.temp }}/'+out+'/report.json'))
  assert.ok(shapes.includes('${{ runner.temp }}/'+out+'/independent-verification.json'))
 }
 assert.doesNotMatch(chunk('delivery'),/verify-default-experience|--suite module-quality/,'independent parallel jobs own these checks')
})

test('CI image preparation is explicit and limited to suites that require cached runtime images',()=>{
 const wf=readFileSync('.github/workflows/ci.yaml','utf8'),jobs=wf.split('\njobs:\n')[1]
 const chunk=id=>jobs.split(`  ${id}:\n`)[1].split(/^  [\w-]+:/m)[0]
 const selections={tunnel:'tunnel','tunnel-oidc':'tunnel-oidc',keycloak:'oidc','module-quality':'module-quality','default-shape':'module:qualitytasks,module:inventory,module:fieldmatrix','fresh-oidc':'oidc'}
 for(const [job,suites] of Object.entries(selections))assert.ok(chunk(job).includes('image-suites: '+suites),'explicit image preparation for '+job)
 const action=readFileSync('.github/actions/preview-setup/action.yml','utf8')
 assert.match(action,/STARTER_PREVIEW_IMAGE_SUITES: \$\{\{ inputs.image-suites \}\}/)
 assert.match(action,/if \[\[ -n "\$STARTER_PREVIEW_IMAGE_SUITES" \]\]; then setup_args\+=\(--suite "\$STARTER_PREVIEW_IMAGE_SUITES" --prepare-images\); fi/)
 assert.match(action,/node scripts\/preview-setup.mjs "\$\{setup_args\[@\]\}"/)
})

test('ci-lanes directive parsing accepts one list and rejects malformed or unknown selections',()=>{
 assert.equal(parseLaneDirective('fix: thing\n\nbody'),null);assert.equal(parseLaneDirective(''),null);assert.equal(parseLaneDirective(undefined),null)
 assert.deepEqual(parseLaneDirective('fix\n\nci-lanes: frontend, provisioning\n'),['frontend','provisioning'])
 assert.deepEqual(parseLaneDirective('CI-Lanes:frontend\r\n'),['frontend'])
 assert.equal(parseLaneDirective('mentions ci-lanes: inline only'),null,'directive must start a line')
 assert.throws(()=>parseLaneDirective('ci-lanes:   \n'),/empty ci-lanes directive; selectable jobs: release,/)
 for(const names of [',',',frontend','backend,','tunnel, ,backend'])
  assert.throws(()=>parseLaneDirective('ci-lanes: '+names+'\n'),/empty/)
 assert.throws(()=>parseLaneDirective('ci-lanes: frontend\nci-lanes: backend'),/multiple/)
 for(const bad of [['nope'],['frontend','docs'],['changes'],['starter-gate'],['Frontend']])assert.throws(()=>resolveJobs(bad),new RegExp('unknown ci-lanes job\\(s\\): .*; selectable jobs: '+inventory.full.join(', ')))
})
test('selected jobs are closed over their workflow needs and keep inventory order',()=>{
 assert.deepEqual(resolveJobs(['provisioning','frontend']),['frontend','provisioning'])
 assert.deepEqual(resolveJobs(['preview-manager']),['release','preview-manager'])
 assert.deepEqual(resolveJobs(['fresh-oidc','delivery','fresh-oidc']),['release','delivery','fresh-prepare','fresh-oidc'])
 assert.deepEqual(resolveJobs(['fresh-prepare']),['fresh-prepare'])
 // requires mirrors the real YAML graph, so closure can never drop a needed job
 const jobs=readFileSync('.github/workflows/ci.yaml','utf8').split('\njobs:\n')[1]
 for(const id of inventory.full){
  const needs=jobs.split(`  ${id}:\n`)[1].split(/^  [\w-]+:/m)[0].match(/needs: ([^\n]+)/)[1].replace(/[[\]]/g,'').split(',').map(x=>x.trim()).filter(x=>x!=='changes')
  assert.deepEqual(inventory.requires[id]||[],needs,id)
  assert.deepEqual(resolveJobs([id]).filter(x=>x!==id).sort(),[...needs].sort(),id)
 }
})
test('without a directive classification is unchanged; only pull_request honours it',()=>{
 for(const base of [{lane:'full',reason:'non-whitelisted change'},{lane:'docs',reason:'verified ordinary documentation diff',files:['README.md']}]){
  for(const event of ['pull_request','push','workflow_dispatch'])assert.deepEqual(applyDirective(base,event,'fix: no directive\n'),base)
  for(const event of ['push','workflow_dispatch'])assert.deepEqual(applyDirective(base,event,'x\n\nci-lanes: frontend'),base)
  assert.deepEqual(applyDirective(base,'push','ci-lanes: nope'),base,'push never parses a directive')
 }
 const partial=applyDirective({lane:'full',reason:'x'},'pull_request','x\n\nci-lanes: preview-manager')
 assert.equal(partial.lane,'partial');assert.deepEqual(partial.jobs,['release','preview-manager']);assert.deepEqual(partial.requested,['preview-manager'])
 assert.throws(()=>applyDirective({lane:'full'},'pull_request','ci-lanes: bogus'),/selectable jobs/)
 // Evaluate each job's real `if` for both outputs: full runs every job, partial exactly the closure.
 const jobs=readFileSync('.github/workflows/ci.yaml','utf8').split('\njobs:\n')[1]
 const runs=(id,lane,selected)=>{const m=jobs.split(`  ${id}:\n`)[1].match(/^    if: needs\.changes\.outputs\.lane == '(\w+)'(?: \|\| contains\(needs\.changes\.outputs\.jobs, '([\w,-]+)'\))?$/m);return lane===m[1]||(!!m[2]&&selected.includes(m[2]))}
 for(const id of [...inventory.full,'docs','draft-fast'])assert.equal(runs(id,'full',''),inventory.full.includes(id),id)
 for(const id of [...inventory.full,'docs','draft-fast'])assert.equal(runs(id,'draft',''),id==='draft-fast',id)
 const selected=','+partial.jobs.join(',')+','
 for(const id of [...inventory.full,'docs','draft-fast'])assert.equal(runs(id,'partial',selected),partial.jobs.includes(id),id)
 assert.match(readFileSync('.github/workflows/ci.yaml','utf8'),/\n      jobs: \$\{\{ steps\.classify\.outputs\.jobs \}\}\n/)
})
test('a partial run never passes starter-gate, even when every selected job succeeded',()=>{
 const all=['changes',...inventory.docs,...inventory.draft,...inventory.full],jobs=resolveJobs(['preview-manager','frontend'])
 const needs=Object.fromEntries(all.map(id=>[id,{result:id==='changes'||jobs.includes(id)?'success':'skipped',...(id==='changes'?{outputs:{lane:'partial',jobs:','+jobs.join(',')+','}}:{})}]))
 assert.throws(()=>requireAllNeeds(needs,'partial'),/PARTIAL RUN.*never be used as merge evidence/)
 assert.throws(()=>requireAllNeeds(needs,'full'))
 const report=partialReport(needs);assert.equal(report.status,'partial-not-passing');assert.equal(report.selectedPassed,true);assert.deepEqual(report.selected,jobs)
 assert.equal(partialReport({...needs,frontend:{result:'failure'}}).selectedPassed,false)
 assert.throws(()=>partialReport({...needs,changes:{result:'success',outputs:{lane:'full'}}}),/classification/)
 assert.throws(()=>partialReport({...needs,changes:{result:'success',outputs:{lane:'partial',jobs:',bogus,'}}}),/selection/)
 const summary=join(mkdtempSync(join(tmpdir(),'ci-gate-')),'summary.md');writeFileSync(summary,'')
 const run=spawnSync(process.execPath,['scripts/require-starter-gates.mjs'],{encoding:'utf8',env:{...process.env,STARTER_GATE_LANE:'partial',STARTER_GATE_NEEDS:JSON.stringify(needs),GITHUB_STEP_SUMMARY:summary}})
 assert.equal(run.status,1);assert.ok(run.stdout.includes('::error title=starter-gate partial run::'+PARTIAL_NOTICE))
 assert.match(readFileSync(summary,'utf8'),/starter-gate: PARTIAL \(not passing\)[\s\S]*must never be used as merge evidence/)
 rmSync(join(summary,'..'),{recursive:true,force:true})
})

test('both native CPUs must run the release and its real consumers with isolated artifacts',()=>{
 const jobs=readFileSync('.github/workflows/ci.yaml','utf8').split('\njobs:\n')[1]
 const chunk=id=>jobs.split('\n  '+id+':\n')[1].split(/^  [\w-]+:/m)[0]
 const consumers=['preview-manager','delivery','tunnel','tunnel-oidc','agent-native']
 const suffix='-${{ matrix.arch }}'
 const postgres=JSON.parse(readFileSync('contracts/advanced/postgres16/index.json'))
 const pg=arch=>'postgres@'+postgres.manifests.find(m=>m.platform.os==='linux'&&m.platform.architecture===arch).digest
 for(const id of ['release','backend','postgres','frontend','keycloak',...consumers]){
  const job=chunk(id)
  assert.ok(job.includes('fail-fast: false\n      matrix:\n        arch: [amd64, arm64]'),id)
  assert.ok(job.includes("runs-on: ${{ matrix.arch == 'arm64' && 'ubuntu-24.04-arm' || 'ubuntu-24.04' }}"),id)
  assert.ok(job.includes('test "$(uname -sm)" = "Linux '),id)
  assert.doesNotMatch(job,/continue-on-error: true/)
  for(const [,name] of job.matchAll(/^          name: (.+)$/gm))assert.ok(name.endsWith(suffix),id+' '+name)
  if(id==='release'||consumers.includes(id))assert.ok(job.includes('name: starter-shared-embedded'+suffix+'\n'),id)
  if(consumers.includes(id))assert.match(job,/needs: \[changes, release\]/)
  if(['postgres','delivery'].includes(id))assert.ok(job.includes("image: ${{ matrix.arch == 'arm64' && '"+pg('arm64')+"' || '"+pg('amd64')+"' }}"),id)
 }
 assert.ok(chunk('module-quality').includes('name: starter-shared-embedded-amd64\n'))
 assert.ok(chunk('backend').includes('run: bash scripts/dev-linux.sh --check'))
 assert.ok(chunk('backend').includes('docker build --platform linux/${{ matrix.arch }} --target demo --file .loopool/preview/Dockerfile .'))
 assert.ok(chunk('fresh-postgres').includes('image: '+pg('amd64')+'\n'))
})

import {checkEvidence,fullJobNames,mergeParent} from './ci-reuse.mjs'
test('reuse requires a matching merged PR, complete formal matrix and exact tools',()=>{
 const repository='owner/project',head='1'.repeat(40),base='2'.repeat(40),tree='3'.repeat(40)
 const merge={format:'starter-integration-candidate/v1',head:'4'.repeat(40),base,tree,eventBase:base,
  scope:'formal',event:'push',latestMain:null,migration:{status:'passed',added:0}}
 const repo={full_name:repository},tools={go:'go1.27.2',node:'v24.24.0',pnpm:'10.34.8',ImageVersion:'image'}
 const pr={state:'closed',number:3,merged_at:'2026-12-30T04:00:00Z',merge_commit_sha:merge.head,
  base:{repo,ref:'main',sha:base},head:{repo,sha:head}}
 const run={id:123,status:'completed',event:'pull_request',head_sha:head,path:'.github/workflows/ci.yaml',run_attempt:1,
  repository:repo,head_repository:repo,conclusion:'success',updated_at:'2026-12-30T03:00:00Z'}
 const proof={format:'starter-full-pr/v1',repo:repository,run:123,attempt:1,tools,number:3,
  candidate:{...merge,event:'pull_request',head,latestMain:base}}
 const names=fullJobNames()
 const rows=[...names,'docs','draft-fast'].map(name=>({name,head_sha:head,run_id:123,run_attempt:1,status:'completed',
  conclusion:names.includes(name)?'success':'skipped'}))
 const jobs={total_count:rows.length,jobs:rows}
 const ok={merge,repository,head,pr,run,proof,jobs,tools}
 assert.deepEqual(checkEvidence(ok),{pr:3,head,run:123,attempt:1})
 for(const [key,patches] of Object.entries({
  merge:[{event:'pull_request'},{scope:'diagnostic'},{tree:'other'},{migration:{added:1}}],
  pr:[{state:'open'},{number:4},{merge_commit_sha:head},{base:{...pr.base,sha:head}}],
  run:[{event:'push'},{head_repository:{full_name:'other/repo'}},{run_attempt:2},{conclusion:'failure'},
   {updated_at:'2026-12-31T03:00:00Z'},{path:'other.yaml'},{head_sha:base}],
  proof:[{run:124},{candidate:{...proof.candidate,scope:'diagnostic'}},{tools:{...tools,node:'v25'}}],
  jobs:[{total_count:1},{jobs:rows.slice(1),total_count:rows.length-1},{jobs:[rows[1],...rows.slice(1)]}]
 }))for(const patch of patches)assert.throws(()=>checkEvidence({...ok,[key]:{...ok[key],...patch}}))
 for(const job of rows)assert.throws(()=>checkEvidence({...ok,jobs:{...jobs,jobs:rows.map(j=>j===job?{...j,conclusion:'cancelled'}:j)}}))
 const lane='reuse',outputs={lane,jobs:','+inventory.reuse.join(',')+','}
 const needs=Object.fromEntries(['changes','docs','draft-fast',...inventory.full].map(id=>[id,
  {result:id==='changes'||inventory.reuse.includes(id)?'success':'skipped'}]))
 needs.changes.outputs=outputs
 assert.deepEqual(requireAllNeeds(needs,lane),['changes','release','delivery','agent-native'])
 for(const id of inventory.reuse)assert.throws(()=>requireAllNeeds({...needs,[id]:{result:'skipped'}},lane))
 assert.throws(()=>requireAllNeeds(needs,'full'))
})

test('merge reuse verifies the actual second parent tree, ancestry and push baseline',t=>{
 const cwd=process.cwd(),dir=mkdtempSync(join(tmpdir(),'starter-proof-'))
 t.after(()=>{process.chdir(cwd);rmSync(dir,{recursive:true,force:true})})
 process.chdir(dir)
 const git=(...args)=>execFileSync('git',args,{encoding:'utf8'}).trim()
 git('init','-qb','main');git('config','user.name','test');git('config','user.email','test@example.invalid')
 git('commit','-qm','base','--allow-empty')
 const base=git('rev-parse','HEAD')
 git('checkout','-qb','topic');writeFileSync('a','a');git('add','a');git('commit','-qm','feature')
 const head=git('rev-parse','HEAD')
 git('checkout','-q','main');git('merge','-q','--no-ff','topic','-m','merge')
 const merge={base,head:git('rev-parse','HEAD'),tree:git('rev-parse','HEAD^{tree}')}
 assert.equal(mergeParent(merge),head)
 for(const patch of [{head},{base:head},{tree:git('rev-parse',base+'^{tree}')}])assert.throws(()=>mergeParent({...merge,...patch}))
})

test('full job receipt names match every real workflow matrix and both evolution applications',()=>{
 const yaml=readFileSync('.github/workflows/ci.yaml','utf8')
 const matrices={}
 for(const id of inventory.full){
  const block=yaml.split('\n  '+id+':\n')[1].split(/^  [\w-]+:/m)[0]
  const values=block.match(/matrix:\n +\w+: \[([^\]]+)\]/)
  if(values)matrices[id]=values[1].split(', ')
 }
 assert.deepEqual(inventory.matrix,matrices)
 assert.deepEqual(matrices.evolution,JSON.parse(readFileSync('contracts/upgrade-fixture.json','utf8')).applications.map(a=>a.name))
 assert.equal(new Set(fullJobNames()).size,fullJobNames().length)
 assert.match(yaml,/verify-evolution.py --application "\$\{\{ matrix.application \}\}"/)
})
