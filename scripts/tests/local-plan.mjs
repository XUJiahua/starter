import test,{before,after} from 'node:test'
import assert from 'node:assert/strict'
import {execFileSync,spawnSync} from 'node:child_process'
import {chmodSync,copyFileSync,existsSync,mkdirSync,mkdtempSync,readFileSync,rmSync,symlinkSync,writeFileSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {dirname,join} from 'node:path'
import {applyDirective} from '../ci-lanes.mjs'
import {feedback} from '../local-verification.mjs'

// These tests and the older ci-lanes fixtures create and reset disposable
// repositories. No parent hook, index, object store or injected config applies.
const gitKeys=key=>key.startsWith('GIT_')
const inherited=Object.fromEntries(Object.entries(process.env).filter(([key])=>gitKeys(key)))
before(()=>{
 for(const key of Object.keys(process.env).filter(gitKeys))delete process.env[key]
 process.env.GIT_CONFIG_GLOBAL='/dev/null'
 process.env.GIT_CONFIG_NOSYSTEM='1'
})
after(()=>{
 for(const key of Object.keys(process.env).filter(gitKeys))delete process.env[key]
 Object.assign(process.env,inherited)
})

const page='web/src/view/starter/projects.vue',customer='web/src/view/starter/customers.vue'
const unit='server/internal/starter/listquery/query_test.go',format='web/src/starter/format.js'
const view=text=>'<template><p>'+text+'</p></template>\n<script setup>\nconst fields = []\n</script>\n'

// Real Git and the real verify entry point. Only the expensive stage commands
// are substituted. Fixtures, log and fake GitHub outputs live outside the repo.
function checkout(t){
 const root=mkdtempSync(join(tmpdir(),'starter-impact-'))
 t.after(()=>rmSync(root,{recursive:true,force:true}))
 const cwd=join(root,'source'),bin=join(root,'bin')
 const env={...process.env,
  PATH:bin+':'+process.env.PATH,REAL_NODE:process.execPath,STARTER_PREVIEW_BUILD_MODE:'',
  STARTER_VERIFY_PARALLEL:'0',STARTER_STAGE_BUDGET_SECONDS:'900',COMMAND_LOG:join(root,'calls'),GITHUB_OUTPUT:join(root,'output'),
  GITHUB_STEP_SUMMARY:join(root,'summary')}
 mkdirSync(bin);mkdirSync(cwd)
 const file=p=>join(cwd,p)
 const put=(p,value)=>{mkdirSync(dirname(file(p)),{recursive:true});writeFileSync(file(p),value)}
 for(const script of ['verify.sh','local-verification.mjs','ci-lanes.mjs','ci-reuse.mjs','integration-candidate.mjs','ci-inventory.json','require-starter-gates.mjs','runtime-env/platform.mjs']){
  const path=file('scripts/'+script)
  mkdirSync(dirname(path),{recursive:true})
  copyFileSync(new URL('../'+script,import.meta.url),path)
 }
 const stub=['#!/bin/bash','if [[ $1 == scripts/local-verification.mjs ]]; then exec "$REAL_NODE" "$@"; fi',
  'echo "$*" >> "$COMMAND_LOG"',
  'if [[ $BARRIER == yes && $1 != --format-only ]]; then',
  '  case "$0 $*" in',
  '    *verify-backend.sh*) task=backend ;;',
  '    *verify-generated.sh*) task=generated ;;',
  '    *"run test:e2e"*) task=browser ;;',
  '    *) task= ;;',
  '  esac',
  '  if [[ -n $task ]]; then',
  '    touch "$COMMAND_LOG.$task"',
  '    for i in {1..200}; do',
  '      if [[ -f $COMMAND_LOG.backend && -f $COMMAND_LOG.generated && -f $COMMAND_LOG.browser ]]; then',
  '        if [[ $task == browser && -n $TEST_VERIFY_PID ]]; then',
  '          kill -s "$TEST_CANCEL" "$TEST_VERIFY_PID"',
  '          sleep .15',
  '          echo cleanup-complete >> "$COMMAND_LOG"',
  '        fi',
  '        if [[ $FAIL_BRANCH == "$task" ]]; then exit 23; fi',
  '        exit 0',
  '      fi',
  '      sleep .01',
  '    done',
  '    exit 88',
  '  fi',
  'fi',
  'if [[ $0 == *verify-generated.sh ]]; then',
  '  case $CHANGE_PIN in',
  '    head) git commit --allow-empty -qm "changed during verification" ;;',
  '    base) git update-ref refs/remotes/origin/main HEAD ;;',
  '    dirty) echo change >> README.md ;;',
  '  esac',
  'fi','if [[ "$*" == *"run test:state"* ]]; then',
  '  if [[ $MODIFY == 1 ]]; then echo change >> ../README.md; fi',
  // Bash 3 uses whole-second timestamps. Cross two ticks for a one-second budget.
  '  if [[ $SLOW == 1 ]]; then sleep 2.05; fi',
  '  if [[ -n $STATUS ]]; then exit "$STATUS"; fi','fi','exit 0',''].join('\n')
 for(const name of ['go','corepack','node','python3'])writeFileSync(join(bin,name),stub,{mode:0o700})
 for(const name of ['backend','generated'])put('scripts/verify-'+name+'.sh',stub)
 put('web/.gitignore','node_modules\n');put('README.md','base\n');put(page,view('Projects'));put(customer,view('Customers'));put(unit,'package listquery\n');put(format,'export const n=1\n')
 const git=(...args)=>execFileSync('git',args,{cwd,env,encoding:'utf8'}).trim()
 const commit=(message='test')=>{git('add','-A');git('commit','-qm',message);return git('rev-parse','HEAD')}
 git('init','-q');git('config','user.name','Test');git('config','user.email','test@example.invalid');git('config','core.filemode','true')
 const base=commit(),ref='refs/remotes/origin/main'
 git('update-ref',ref,base)
 const run=(args,overrides={},expected=0)=>{
  writeFileSync(env.COMMAND_LOG,'')
  const wrapper=overrides.TEST_CANCEL?['-c','export TEST_VERIFY_PID=$$; exec /bin/bash "$@"','test']:[]
  const result=spawnSync('/bin/bash',[...wrapper,'scripts/verify.sh',...args],{cwd,env:{...env,...overrides},encoding:'utf8'})
  assert.equal(result.status,expected,result.stderr)
  for(const path of [env.GITHUB_OUTPUT,env.GITHUB_STEP_SUMMARY])assert.equal(existsSync(path),false)
  const ends=result.stderr.trim().split('\n').filter(row=>row.startsWith('{')).map(row=>JSON.parse(row)).filter(row=>row.event==='end')
  return {...result,commands:readFileSync(env.COMMAND_LOG,'utf8'),ends,stages:ends.map(e=>e.stage)}
 }
 const plan=()=>JSON.parse(run(['--plan']).stdout)
 return {file,put,git,commit,base,ref,run,plan}
}

test('quick advice reuses the PR inventory, never dispatches, and includes dependency closure',()=>{
 for(const [path,expected] of [
  ['scripts/preview-setup.mjs',['release','preview-manager','fresh-prepare','fresh-verify']],
  ['server/internal/starter/identity/auth.go',['backend','postgres','keycloak']],
  ['web/src/view/starter/customers.vue',['frontend','customers']],
  ['scripts/runtime-env/tunnel-images.mjs',['release','preview-manager','tunnel','tunnel-oidc']]
 ]){
  const hint=feedback([path,path])
  assert.deepEqual(hint.jobs,expected)
  assert.equal(hint.mergeEvidence,false)
  assert.deepEqual(applyDirective({lane:'full'},'pull_request',hint.directive).jobs,expected)
  assert.equal(applyDirective({lane:'full'},'workflow_dispatch',hint.directive).lane,'full')
 }
 assert.equal(feedback(['README.md']).directive,null)
})

test('local plan uses the branch, handles dirty work and refuses to finalize partial or ambiguous inputs',t=>{
 const {git,put,commit,ref,base,run,plan}=checkout(t)
 assert.equal(plan().local.profile,'full')
 put('server/auth.go','package auth\n');commit()
 put('README.md','only the last commit is documentation\n');const head=commit()
 const whole=plan()
 assert.equal(whole.base,base);assert.equal(whole.head,head);assert.equal(whole.changedFiles,2)
 assert.equal(whole.local.profile,'full')
 assert.equal(whole.requiresFinalCI,true);assert.equal(whole.mergeEvidence,false)
 const candidate=['--local','--candidate',head]
 const refused=(args,status=1,pattern=/--candidate FULL_HEAD_SHA/)=>{
  const result=run(args,{},status)
  assert.match(result.stderr,pattern)
  assert.equal(result.commands,'')
  assert.deepEqual(result.stages,[])
  assert.doesNotMatch(result.stderr,/"event":"start"/)
 }
 refused(['--local'])
 for(const sha of ['',head.slice(0,12),'z'.repeat(40),base,'0'.repeat(40),head+'\n'])
  refused(['--local','--candidate',sha])
 for(const args of [['--local','--candidate'],['--local','--candidate',head,'--candidate',head],
  ['--local','--part','core'],['--quick','--candidate',head],['--plan','--candidate',head],
  ['--part','core','--candidate',head],['--quick','HEAD'],['--plan','--base',head]])
  refused(args,2,/usage:/)
 const confirmed=run(candidate),original=run([])
 assert.deepEqual(confirmed.stages,original.stages)
 assert.equal(confirmed.commands,original.commands)
 put('scripts/verify.sh.txt','untracked\n')
 put('scripts/preview-setup.mjs','staged\n');git('add','scripts/preview-setup.mjs')
 put('web/untracked\n$(touch unwanted).vue','test\n')
 assert.equal(plan().clean,false)
 const quick=run(['--quick'])
 assert.ok(quick.stages.includes('verification-tests'));assert.ok(quick.stages.includes('test-state'))
 assert.ok(!quick.stages.includes('backend')&&!quick.stages.includes('e2e-dev-suites'))
 refused(candidate,1,/clean final HEAD/)
 commit('diagnostic\n\nci-lanes: preview-manager')
 assert.deepEqual(plan().headDiagnosticJobs,['release','preview-manager'])
 refused(['--local','--candidate',git('rev-parse','HEAD')],1,/clean final HEAD/)
 git('commit','--allow-empty','-qm','ci-lanes: unknown')
 refused(['--local','--candidate',git('rev-parse','HEAD')],1,/unknown ci-lanes job/)
 git('reset','--hard',base);put('README.md','guide\n');commit()
 assert.equal(plan().local.profile,'docs')
 for(const flag of ['assume-unchanged','skip-worktree']){
  git('update-index','--'+flag,unit)
  assert.equal(plan().clean,false);refused(['--local','--candidate',git('rev-parse','HEAD')],1,/clean final HEAD/)
  git('update-index','--no-'+flag,unit)
 }
 git('update-ref','-d',ref);assert.equal(plan().local.profile,'full')
 refused(['--local'])
})

test('a confirmed full candidate must still match its pin after the final heavy stage',t=>{
 const {git,put,commit,ref,base,run}=checkout(t)
 put('server/auth.go','package auth\n')
 const head=commit(),candidate=['--local','--candidate',head]
 for(const change of ['head','base','dirty']){
  git('reset','--hard',head);git('update-ref',ref,base)
  const result=run(candidate,{CHANGE_PIN:change},1)
  assert.equal(result.stages.at(-1),'generated')
  assert.match(result.stderr,/local verification source changed/)
 }
})

test('parallel local full overlaps the three branches and joins them even after a failure',t=>{
 for(const fault of ['','browser','backend','generated']){
  const {put,commit,run}=checkout(t)
  put('server/auth.go','package auth\n')
  const args=['--local','--candidate',commit()]
  const serial=run(args)
  const concurrent=run(args,{STARTER_VERIFY_PARALLEL:'1',BARRIER:'yes',FAIL_BRANCH:fault},fault?23:0)
  assert.deepEqual(concurrent.stages.sort(),[...serial.stages,...(fault?[]:['suite-evidence'])].sort())
  if(!fault)assert.match(concurrent.commands,/test:e2e .*--parallel-dev/)
  assert.equal(concurrent.ends.filter(e=>e.status==='failed').length,fault?1:0)
 }
})

test('parallel cancellation waits for delayed cleanup and preserves the signal status',t=>{
 for(const [signal,status] of [['TERM',143],['INT',130]]){
  const {put,commit,run}=checkout(t)
  put('server/auth.go','package auth\n')
  const result=run(['--local','--candidate',commit()],{STARTER_VERIFY_PARALLEL:'1',BARRIER:'yes',TEST_CANCEL:signal},status)
  assert.match(result.commands,/cleanup-complete/)
  assert.ok(result.stages.includes('e2e-dev-suites'))
  assert.ok(!result.stages.includes('suite-evidence'))
 }
})

test('small profiles run real selections, check links and pin source even after the last stage',t=>{
 const {git,put,commit,run,base,plan}=checkout(t)
 const change=(path,value)=>{git('reset','--hard',base);put(path,value);commit()}
 change('README.md','[ok](web/src/starter/format.js)\n')
 assert.equal(run(['--local']).commands,'')
 assert.equal(run(['--local','--candidate',git('rev-parse','HEAD')]).commands,'')
 const stale=run(['--local','--candidate',base],{},1)
 assert.match(stale.stderr,/--candidate FULL_HEAD_SHA/)
 assert.equal(stale.commands,'');assert.deepEqual(stale.stages,[])
 change('README.md','[broken](absent.md)\n')
 assert.match(run(['--local'],{},1).stderr,/missing link/)
 change(page,view('New label'))
 assert.equal(plan().local.profile,'pages')
 const pageCheck=run(['--local'])
 assert.deepEqual(pageCheck.stages,['environment','frontend-install','test-state','lint-starter','browser-check','build','e2e-dev-suites','suite-evidence'])
 assert.match(pageCheck.commands,/ci-suite-evidence\.mjs --source [a-f0-9]{40} --suite app,frontend-integration,presentation,product-experience,roles\n/)
 assert.match(pageCheck.commands,/test:e2e --suite app,frontend-integration,presentation,product-experience,roles\n/)
 put(customer,view('New'));commit()
 assert.match(run(['--local']).commands,/test:e2e --suite .*roles,customers\n/)
 change(format,'export const n=2\n')
 assert.equal(plan().local.profile,'web')
 assert.match(run(['--local']).commands,/test:e2e --suite .*roles,workorders,admin-boundary,members,attachments,provisioning,customers\n/)
 const failure=run(['--local'],{STATUS:'27',SLOW:'1',STARTER_STAGE_BUDGET_SECONDS:'1'},27)
 assert.match(failure.stderr,/starter-budget\/v1/)
 assert.equal(failure.ends.at(-1).stage,'test-state')
 assert.equal(failure.ends.at(-1).overBudget,true);assert.equal(failure.ends.at(-1).exitCode,27)
 assert.match(run(['--local'],{MODIFY:'1'},1).stderr,/source changed/)
 change(unit,'package listquery\n// Example\n')
 assert.equal(plan().local.profile,'go-unit')
 if(process.platform==='linux'){
  const tests=run(['--local'])
  assert.deepEqual(tests.stages,['backend-format','unit-vet','unit-race'])
  assert.deepEqual(run(['--quick']).stages,['local-diff','backend-format','unit-vet','unit-race'])
  assert.match(tests.commands,/test -race -count=1 -timeout=15m .\/internal\/starter\/display .\/internal\/starter\/listquery/)
 }
})

test('quick and local frontend checks cannot install through shared dependency links',t=>{
 const {put,file,run,commit}=checkout(t)
 const shared=mkdtempSync(join(tmpdir(),'starter-shared-'))
 t.after(()=>rmSync(shared,{recursive:true,force:true}))
 put(format,'export const n=2\n')
 commit()
 symlinkSync(shared,file('web/node_modules'))
 for(const mode of ['--quick','--local']){
  const result=run([mode],{},1)
  assert.match(result.stderr,/private dependency directories/)
  assert.doesNotMatch(result.commands,/pnpm install/)
  assert.equal(result.ends.at(-1).stage,'frontend-install')
 }
})

test('an inherited CDPATH cannot select a different checkout or directory for frontend commands',t=>{
 const other=checkout(t),subject=checkout(t)
 other.put('README.md','other checkout\n');other.commit()
 subject.put(format,'export const n=2\n')
 const head=subject.commit(),env={CDPATH:other.file('.')}
 assert.equal(JSON.parse(subject.run(['--plan'],env).stdout).head,head)
 const local=subject.run(['--local'],env)
 assert.equal(local.stdout,'')
 assert.ok(local.stages.includes('frontend-install'))
 assert.equal(other.git('status','--porcelain'),'')
})

test('foreign worktrees, indexes and repository config cannot supply verification evidence',t=>{
 const sentinel=checkout(t),subject=checkout(t)
 sentinel.put('README.md','clean guide\n')
 const head=sentinel.commit(),index=readFileSync(sentinel.file('.git/index'))
 for(const overrides of [
  {GIT_DIR:sentinel.file('.git'),GIT_WORK_TREE:sentinel.file('.')},
  {GIT_INDEX_FILE:sentinel.file('.git/index')},
  {GIT_CONFIG_COUNT:'1',GIT_CONFIG_KEY_0:'core.worktree',GIT_CONFIG_VALUE_0:sentinel.file('.')}
 ]){
  for(const mode of ['--plan','--quick','--local'])
   assert.equal(subject.run([mode],overrides,1).commands,'')
 }
 assert.equal(sentinel.git('rev-parse','HEAD'),head)
 assert.equal(sentinel.git('rev-parse',sentinel.ref),sentinel.base)
 assert.deepEqual(readFileSync(sentinel.file('.git/index')),index)
 assert.equal(readFileSync(sentinel.file('README.md'),'utf8'),'clean guide\n')
})

test('non-presentation changes and unsafe file types always select full',t=>{
 const {file,put,commit,git,base,plan}=checkout(t)
 for(const modify of [
  ()=>put(page,view('Projects').replace('fields','other')),
  ()=>put(page,view('Projects').replace('<p>','<p @click="remove">')),
  ()=>{put(page,view('x'));put(unit,'updated\n')},
  ()=>put('web/src/starter/session/auth.js','test\n'),
  ()=>put('scripts/verify.sh',readFileSync(file('scripts/verify.sh'),'utf8')+'# changed runner\n'),
  ()=>put(format,'binary\0data'),()=>put(format,Buffer.from([255])),()=>chmodSync(file(format),0o755),
  ()=>{rmSync(file(format));symlinkSync('other',file(format))},()=>rmSync(file(format)),
  ()=>git('mv',format,'web/src/starter/viewport.js')
 ]){
  git('reset','--hard',base);modify();commit()
  assert.equal(plan().local.profile,'full',String(modify))
 }
})
