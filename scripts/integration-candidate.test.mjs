import test from 'node:test'
import assert from 'node:assert/strict'
import {execFileSync,spawnSync} from 'node:child_process'
import {mkdtempSync,mkdirSync,writeFileSync,rmSync,chmodSync,symlinkSync} from 'node:fs'
import {join,dirname} from 'node:path'
import {tmpdir} from 'node:os'
import {fileURLToPath} from 'node:url'
import {checkMigrationLineage,resolveCandidate,requireCandidateReceipt,migrationRoot} from './integration-candidate.mjs'
import {selectLane} from './ci-lanes.mjs'
import {inventory,requireAllNeeds,DRAFT_NOTICE} from './require-starter-gates.mjs'
const fixture=(t,fn)=>{
 const cwd=process.cwd(),dir=mkdtempSync(join(tmpdir(),'starter-candidate-'))
 const git=(...args)=>execFileSync('git',args,{encoding:'utf8',stdio:['ignore','pipe','pipe']}).trim()
 const put=(name,body='CREATE TABLE example (id INT);\n')=>{mkdirSync(dirname(name),{recursive:true});writeFileSync(name,body)}
 const sql=(name,body)=>put(migrationRoot+name,body)
 const commit=(message='change')=>{git('add','-A');git('commit','-qm',message);return git('rev-parse','HEAD')}
 try{
  process.chdir(dir);git('init','-qb','main');git('config','user.email','ci@example.invalid');git('config','user.name','CI');git('config','core.filemode','true')
  sql('0001_initial.sql');sql('0002_previous.sql');sql('v2/0001_accounts_postgres.sql');sql('v2/0001_accounts_sqlite.sql')
  const base=commit('base');git('update-ref','refs/remotes/origin/main',base)
  const pr=(head,draft=false,eventBase=base)=>({pull_request:{draft,base:{ref:'main',sha:eventBase},head:{sha:head}}})
  return fn({git,sql,put,commit,base,pr})
 }finally{process.chdir(cwd);rmSync(dir,{recursive:true,force:true})}
}
test('two independent PRs: stale Ready rejects, Draft diagnoses, combined same-number migration rejects, corrected candidate passes',t=>fixture(t,({git,sql,commit,base,pr})=>{
 git('checkout','-qb','a');sql('0003_inventory.sql');const a=commit()
 assert.equal(resolveCandidate('pull_request',pr(a),'unused').migration.added,1)
 git('checkout','-qb','b',base);sql('0003_notification.sql');const b=commit()
 const early=resolveCandidate('pull_request',pr(b),'unused')
 assert.equal(early.base,base);assert.equal(early.head,b)
 git('update-ref','refs/remotes/origin/main',a)
 assert.throws(()=>resolveCandidate('pull_request',pr(b),'unused'),/stale PR candidate/)
 assert.throws(()=>requireCandidateReceipt(early,'pull_request',pr(b),'unused'),/stale PR candidate/)
 const diagnostic=resolveCandidate('pull_request',pr(b,true),'unused',{diagnostic:true})
 assert.equal(diagnostic.base,base);assert.equal(diagnostic.latestMain,a);assert.equal(diagnostic.scope,'diagnostic')
 git('merge','--no-edit',a)
 const combined=git('rev-parse','HEAD')
 assert.throws(()=>resolveCandidate('pull_request',pr(combined,false,a),'unused'),/duplicate/)
 git('mv',migrationRoot+'0003_notification.sql',migrationRoot+'0004_notification.sql')
 const fixed=commit()
 const receipt=resolveCandidate('pull_request',pr(fixed,false,a),'unused')
 assert.equal(receipt.base,a);assert.equal(receipt.migration.currentMax,4)
 assert.deepEqual(requireCandidateReceipt(receipt,'pull_request',pr(fixed,false,a),'unused'),receipt)
 assert.throws(()=>requireCandidateReceipt({...receipt,tree:base},'pull_request',pr(fixed,false,a),'unused'),/receipt/)
 assert.throws(()=>resolveCandidate('pull_request',pr(a),'unused'),/checkout/)
}))
test('migration history compares committed blobs/modes including nested legacy; no retrofit or deletion',t=>fixture(t,({git,sql,commit,base})=>{
 const edits=[
  ()=>sql('0001_initial.sql','ALTER TABLE test ADD x INT;'),
  ()=>git('rm',migrationRoot+'0002_previous.sql'),
  ()=>git('mv',migrationRoot+'0002_previous.sql',migrationRoot+'0004_rename.sql'),
  ()=>chmodSync(migrationRoot+'0001_initial.sql',0o755),
  ()=>{rmSync(migrationRoot+'0001_initial.sql');symlinkSync('0002_previous.sql',migrationRoot+'0001_initial.sql')},
  ()=>sql('v2/0001_accounts_postgres.sql','changed'),
  ()=>sql('0000_backfill.sql'),
  ()=>sql('0002_collision.sql'),
  ()=>sql('bad.sql'),
  ()=>sql('v2/0002_other.sql')
 ]
 for(const edit of edits){
  git('reset','--hard',base);edit();const head=commit()
  assert.throws(()=>checkMigrationLineage(base,head),/migration/)
 }
 git('reset','--hard',base);sql('0003_new.sql');sql('0004_next.sql');const head=commit()
 assert.deepEqual(checkMigrationLineage(base,head),{status:'passed',previousMax:2,currentMax:4,added:2})
 assert.throws(()=>checkMigrationLineage('0'.repeat(40),head),/invalid candidate commit/)
}))
test('push uses pinned prior before; dispatch resolves latest main; wrong head, unknown base, stale dispatch fail',t=>fixture(t,({git,sql,commit,base,pr})=>{
 sql('0003_new.sql');const head=commit()
 const push=resolveCandidate('push',{before:base},head)
 assert.equal(push.base,base);assert.equal(push.latestMain,null)
 assert.throws(()=>resolveCandidate('push',{before:'0'.repeat(40)},head),/invalid candidate/)
 const manual=resolveCandidate('workflow_dispatch',{},head)
 assert.equal(manual.base,base);assert.equal(manual.head,head)
 assert.throws(()=>resolveCandidate('pull_request',{pull_request:{...pr(head).pull_request,base:{ref:'other',sha:base}}},'unused'),/main-target/)
 assert.throws(()=>resolveCandidate('pull_request',pr(head,true),'unused'),/Draft/)
 git('checkout','-qb','other',base);sql('0004_new.sql');const other=commit()
 git('update-ref','refs/remotes/origin/main',head)
 assert.throws(()=>resolveCandidate('workflow_dispatch',{},other),/include origin\/main/)
}))
test('Draft / Ready same SHA / returned Draft / partial never confuses formal lane',()=>{
 const full={lane:'full',reason:'code'},docs={lane:'docs',reason:'guides'}
 for(const lane of [full,docs]){
  for(const action of ['opened','synchronize','converted_to_draft']){
   const p={action,pull_request:{draft:true}}
   assert.equal(selectLane(lane,'pull_request',p,'non-directive').lane,'draft')
   assert.equal(selectLane(lane,'pull_request',p,'ci-lanes: backend').lane,'partial')
  }
  assert.deepEqual(selectLane(lane,'pull_request',{action:'ready_for_review',pull_request:{draft:false}},''),lane)
  for(const event of ['push','workflow_dispatch'])assert.deepEqual(selectLane(lane,event,{pull_request:{draft:true}},'ci-lanes: backend'),lane)
 }
 const ids=['changes',...inventory.docs,...inventory.draft,...inventory.full]
 const needs=Object.fromEntries(ids.map(id=>[id,{result:['changes','draft-fast'].includes(id)?'success':'skipped',...(id==='changes'?{outputs:{lane:'draft'}}:{})}]))
 assert.throws(()=>requireAllNeeds(needs,'draft'),/DRAFT RUN/)
 assert.throws(()=>requireAllNeeds(needs,'full'))
 const run=spawnSync(process.execPath,['scripts/require-starter-gates.mjs'],{encoding:'utf8',env:{...process.env,STARTER_GATE_LANE:'draft',STARTER_GATE_NEEDS:JSON.stringify(needs),GITHUB_STEP_SUMMARY:''}})
 assert.equal(run.status,1);assert.ok(run.stdout.includes(DRAFT_NOTICE));assert.ok(run.stdout.includes('"draftPassed":true'))
})

test('actual changes and final gate CLI bind receipt to formal HEAD and reject changed latest main',t=>fixture(t,({git,sql,put,commit,base,pr})=>{
 const classify=fileURLToPath(new URL('./ci-lanes.mjs',import.meta.url)),gate=fileURLToPath(new URL('./require-starter-gates.mjs',import.meta.url))
 git('checkout','-qb','candidate');sql('0003_new.sql');const head=commit()
 const eventPath=join(process.cwd(),'event.json')
 put('event.json',JSON.stringify(pr(head)))
 const env={...process.env,GITHUB_EVENT_NAME:'pull_request',GITHUB_EVENT_PATH:eventPath,GITHUB_SHA:head,GITHUB_OUTPUT:'',GITHUB_STEP_SUMMARY:''}
 const runChanges=()=>spawnSync(process.execPath,[classify],{env,encoding:'utf8'})
 const changes=runChanges()
 assert.equal(changes.status,0,changes.stderr)
 const receipt=JSON.parse(changes.stdout).candidate
 const ids=['changes',...inventory.docs,...inventory.draft,...inventory.full]
 const needs=Object.fromEntries(ids.map(id=>[id,{result:['changes',...inventory.full].includes(id)?'success':'skipped',...(id==='changes'?{outputs:{lane:'full',candidate:JSON.stringify(receipt)}}:{})}]))
 const runGate=()=>spawnSync(process.execPath,[gate],{encoding:'utf8',env:{...env,STARTER_GATE_LANE:'full',STARTER_GATE_NEEDS:JSON.stringify(needs)}})
 assert.equal(runGate().status,0)
 needs.changes.outputs.candidate=JSON.stringify({...receipt,tree:base})
 assert.equal(runGate().status,1)
 needs.changes.outputs.candidate=JSON.stringify(receipt)
 git('checkout','main');sql('0004_other.sql');const latest=commit();git('update-ref','refs/remotes/origin/main',latest);git('checkout','candidate')
 put('event.json',JSON.stringify(pr(head)))
 assert.match(runGate().stderr,/stale PR candidate/)
 assert.notEqual(runChanges().status,0)
}))
