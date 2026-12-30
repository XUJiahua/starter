import test from 'node:test'
import assert from 'node:assert/strict'
import { chmodSync, cpSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { distributionChange } from './ci-lanes.mjs'
import { fullJobNames } from './ci-reuse.mjs'
import { aliases, checkRun, history, previous, version } from './release/policy.mjs'
import { changes, notes, upgrade } from './release/changelog.mjs'
import { checksum, names, verifyBundle, write } from './release/bundle.mjs'
import { checkIndex } from './release/registry.mjs'
import { checkRelease } from './release/publish.mjs'
import { loadArtifact } from './runtime-env/artifact.mjs'

const tag = 'v0.1.0', sha = '1'.repeat(40), digest = '2'.repeat(64), repo = 'XUJiahua/starter'
const stable = version(tag)

test('strict tag policy and numeric ordering across prereleases, backports and major versions', () => {
  for (const bad of ['v0.1','v1','0.1.0','v01.1.0','v1.00.0','v1.1.04','v0.1.0-alpha',
    'v2.9.2-stable','v0.1.0-rc.01','v1.2.3+meta','v1.2.3-x.4','v1.2.3\n','v1.2.3;id']) {
    assert.throws(() => version(bad))
  }
  const versions = ['v0.1.0','v0.1.1','v0.2.1','v0.10.0','v1.0.0','v2.0.0-rc.1'].map(version)
  assert.deepEqual(aliases(stable,[]),['v0.1','v0','latest'])
  assert.deepEqual(aliases(stable,versions),[])
  assert.deepEqual(aliases(version('v0.1.2'),versions),['v0.1'])
  assert.deepEqual(aliases(version('v0.11.0'),versions),['v0.11','v0'])
  assert.deepEqual(aliases(version('v1.0.1'),versions),['v1.0','v1','latest'])
  assert.deepEqual(aliases(version('v2.0.0-beta.2'),[]),[])
  assert.equal(previous(version('v2.0.0'),versions).tag,'v1.0.0')
  assert.equal(previous(version('v2.0.0-rc.2'),versions).tag,'v2.0.0-rc.1')
  assert.deepEqual(history([{tag_name:'v2.9.2',assets:[]},{tag_name:tag,draft:true}]),[])
})

test('main CI must match exact source, workflow and full gate including both native jobs', () => {
  const run = {path:'.github/workflows/ci.yaml',head_repository:{full_name:repo},head_sha:sha,
    head_branch:'main',event:'push',status:'completed',conclusion:'success'}
  const jobs = fullJobNames()
    .map(name => ({name,head_sha:sha,conclusion:'success'}))
  checkRun(run,jobs,sha,repo)
  const mergeOnly=jobs.filter(j=>/^(starter-gate|changes|release |delivery |agent-native )/.test(j.name))
  assert.throws(()=>checkRun(run,mergeOnly,sha,repo),/missing main CI job/)
  checkRun({...run,event:'workflow_dispatch'},jobs,sha,repo)
  for (const changed of [{path:'fake.yaml'},{event:'pull_request'},{head_branch:'other'},
    {head_repository:{full_name:'fork/starter'}},{head_sha:'other'},{status:'queued'},{conclusion:'failure'}]) {
    assert.throws(() => checkRun({...run,...changed},jobs,sha,repo))
  }
  for (const job of jobs) {
    const rest = jobs.filter(j => j !== job)
    assert.throws(() => checkRun(run,rest,sha,repo))
    for (const changed of [{conclusion:'skipped'},{head_sha:'old'}]) {
      assert.throws(() => checkRun(run,[...rest,{...job,...changed}],sha,repo))
    }
  }
})

test('first notes and subsequent changes retain Chinese summary, PR links and uncategorized commits', () => {
  const first = notes({tag,revision:sha,ciRun:12,releaseRun:34,images:[{name:'ghcr.io/xujiahua/starter'}]},[],repo,
    [{login:'contributor'},{login:'contributor'}])
  assert.equal(first.match(/github.com\/contributor/g).length,1)
  for (const phrase of ['首个正式版本','starterctl','v0.1.0','checksums.txt','/runs/34',sha,'docker load','gh attestation verify','spdx.json']) assert(first.includes(phrase))
  const log = changes([{sha,subject:'Merge pull request #107 from org/topic',body:'feat: 模块'},
    {sha,subject:'fix: 修复 (#108)'},{sha,subject:'Ordinary change <test>'}], 'https://example.com')
  assert.match(log,/新功能[\s\S]*模块.*pull\/107/)
  assert.match(log,/问题修复[\s\S]*修复.*pull\/108/)
  assert.match(log,/其他改进[\s\S]*Ordinary change/)
  assert(!log.includes('<test>'))
  const labeled = changes([{sha,subject:'Merge',pull:{number:20,title:'Patch',labels:['security']}}],'https://example.com')
  assert.match(labeled,/安全更新[\s\S]*Patch.*pull\/20/)
})

test('upgrade guidance separates backports, unchanged contracts, grants, migrations and breaking changes',()=>{
  const base=previous(version('v0.1.2'),['v0.2.0','v0.1.1','v0.1.2-rc.1'].map(version))
  const old={模块:'starter-crud/v2',兼容主版:5}
  const same=upgrade(base.tag,old,old,[],false,false)
  assert.match(same,/从 v0.1.1 升级[\s\S]*新增迁移 0 项[\s\S]*兼容性标记未变/)
  assert.doesNotMatch(same,/starterctl migrate|runtime-grants/)
  const grants=upgrade(tag,old,old,[],true,false)
  assert.match(grants,/runtime-grants/)
  assert.doesNotMatch(grants,/starterctl migrate/)
  const next=upgrade(tag,old,{...old,兼容主版:6},['0029_example.sql'],true,true)
  for(const word of ['0029_example.sql','`5` → `6`','不兼容','starterctl migrate','runtime-grants'])assert(next.includes(word))
  for (const commit of [{subject:'fix(auth)!: remove'},{subject:'fix: remove',body:'BREAKING CHANGE: removed'},
    {subject:'Merge',pull:{title:'remove',labels:['breaking-change']}}]){
    assert.match(changes([{sha,...commit}],'https://example.com'),/^### 不兼容变更/)
  }
})

test('archive receipts bind the architecture, revision and both downloaded files', t => {
  const dir = mkdtempSync(join(tmpdir(),'release-bundle-'))
  t.after(() => rmSync(dir,{recursive:true}))
  const files = {}
  for (const file of names(tag,'amd64')) {
    const sbom={spdxVersion:'SPDX-2.3',packages:[{externalRefs:[{referenceType:'purl',referenceLocator:'pkg:golang/test@v1'}]}]}
    writeFileSync(join(dir,file),file.endsWith('.spdx.json')?JSON.stringify(sbom):file)
    files[file] = checksum(join(dir,file))
  }
  const record = {tag,revision:sha,target:'linux/amd64',buildId:'a'.repeat(36),sourceHash:digest,manifestSHA256:digest,files}
  write(join(dir,'amd64.json'),record)
  assert.deepEqual(verifyBundle(dir,tag,'amd64',sha),record)
  assert.throws(() => verifyBundle(dir,tag,'amd64','other'))
  assert.throws(() => verifyBundle(dir,'v0.1.1','amd64',sha))
  write(join(dir,'arm64.json'),record)
  assert.throws(() => verifyBundle(dir,tag,'arm64',sha))
  writeFileSync(join(dir,names(tag,'amd64')[1]),'changed')
  assert.throws(() => verifyBundle(dir,tag,'amd64',sha))
})

test('index rejects missing, mixed or duplicate platforms', () => {
  const children = {amd64:'sha256:'+digest,arm64:'sha256:'+'3'.repeat(64)}
  const manifests = Object.entries(children).map(([architecture,digest]) => ({platform:{os:'linux',architecture},digest}))
  checkIndex({schemaVersion:2,manifests},children)
  for (const items of [manifests.slice(1),[manifests[0],manifests[0]], [...manifests,manifests[1]],
    [manifests[0],{...manifests[1],digest:children.amd64}]]) {
    assert.throws(() => checkIndex({schemaVersion:2,manifests:items},children))
  }
})

test('only missing draft assets can be resumed and existing release data must match', () => {
  const item = {name:'checksums.txt',digest:'sha256:'+digest,state:'uploaded'}
  const draft = {tag_name:tag,name:'Starter '+tag,prerelease:false,body:'notes\r\n',draft:true,assets:[item]}
  const expected = {'checksums.txt':digest}
  assert.deepEqual(checkRelease(draft,stable,'notes',expected),[])
  assert.deepEqual(checkRelease({...draft,assets:[]},stable,'notes',expected),['checksums.txt'])
  for (const change of [{draft:false,assets:[]},{assets:[item,item]},{body:'other'},{prerelease:true},
    {assets:[{...item,digest:'other'}]},{assets:[{...item,state:'starter'}]}]) {
    assert.throws(() => checkRelease({...draft,...change},stable,'notes',expected))
  }
})

test('manual dispatch stops before registry access and release changes run offline checks in native CI', () => {
  const workflow = readFileSync('.github/workflows/release.yaml','utf8')
  const ci = readFileSync('.github/workflows/ci.yaml','utf8')
  for (const file of ['.goreleaser.yaml','.goreleaser.publish.yaml','.github/workflows/release.yaml',
    'scripts/release/publish.mjs','scripts/build-starter-release.sh','deploy/starter/Dockerfile.edge']) assert(distributionChange(file))
  assert(!distributionChange('web/src/example.vue'))
  assert.match(ci,/needs.changes.outputs.distribution == 'true'\n +run: make release-dry-run/)
  assert.match(workflow,/stage:\n +if: github.event_name == 'push' && github.ref_type == 'tag'\n +needs: build/)
  assert.match(workflow,/attest:\n +if: github.event_name == 'push' && github.ref_type == 'tag'\n +needs: verify/)
  assert.match(workflow,/publish:\n +if: github.event_name == 'push' && github.ref_type == 'tag'\n +needs: attest/)
  const signing=workflow.split('  attest:\n')[1].split('  publish:\n')[0]
  assert.match(signing,/id-token: write/)
  assert.match(signing,/attestations: write/)
  assert.doesNotMatch(signing,/(contents|packages): write/)
  assert.equal((signing.match(/uses: actions\/attest@/g)||[]).length,3)
  assert.match(workflow,/SIGNED_CHECKSUM: .*needs.attest.outputs.checksum/)
  const consumer=workflow.split('  public:\n')[1]
  assert.match(consumer,/needs: publish/)
  assert.doesNotMatch(consumer,/write|login|github.token/)
  assert.doesNotMatch(workflow.split('  stage:')[0],/: write|docker login/)
  for (const [,ref] of workflow.matchAll(/uses: [^@]+@(\S+)/g)) assert.match(ref,/^[a-f0-9]{40}$/)
  assert.doesNotMatch(readFileSync('.goreleaser.publish.yaml','utf8'),/changelog:\s+disable: true/)
})

// Mutate only a disposable copy of the real native package when one is supplied.
if (process.env.STARTER_TEST_DISTRIBUTION) test('production inventory fails closed on extra files, special modes and bad checksums', async t => {
  const temp = mkdtempSync(join(tmpdir(),'release-files-'))
  t.after(() => rmSync(temp,{recursive:true}))
  const dir = join(temp,'package')
  cpSync(process.env.STARTER_TEST_DISTRIBUTION,dir,{recursive:true})
  const file = join(dir,'manifest.json')
  const check = () => loadArtifact(file,{production:true})
  await check()
  await assert.rejects(loadArtifact(file),/format/)
  symlinkSync('starterd',join(dir,'tunnel-fixture'))
  await assert.rejects(check(),/inventory/)
  rmSync(join(dir,'tunnel-fixture'))
  chmodSync(join(dir,'starterd'),0o4755)
  await assert.rejects(check(),/mode/)
  chmodSync(join(dir,'starterd'),0o755)
  writeFileSync(join(dir,'SHA256SUMS'),'wrong')
  await assert.rejects(check(),/checksums/)
})

import {parseChecksums} from './release/public.mjs'
test('anonymous checks require exactly the independently pinned inventory',()=>{
  const files=['a.tar.gz','b.json']
  const ok=files.map(f=>digest+'  '+f).join('\n')+'\n'
  assert.deepEqual([...parseChecksums(ok,files).keys()],files)
  for(const bad of ['../b.json','/b.json','a.tar.gz','other','-x']){
    assert.throws(()=>parseChecksums(ok.replace('b.json',bad),files))
  }
  assert.throws(()=>parseChecksums(ok.split('\n')[0],files))
})

import {eligibleVersions,applyPlan} from './release/cleanup.mjs'
import {sha256} from './release/bundle.mjs'
test('GHCR cleanup never deletes shared tags, referenced manifests, releases or resumable candidates',()=>{
  const old='2026-01-01T00:00:00Z',now=Date.parse('2026-04-01T00:00:00Z')
  const candidate={id:1,name:'sha256:'+digest,updated_at:old,metadata:{container:{tags:['run-12-1-amd64']}}}
  const run={id:12,run_attempt:1,event:'push',path:'.github/workflows/release.yaml',head_repository:{full_name:repo},
    updated_at:old,head_branch:tag,status:'completed',conclusion:'failure'}
  const image={schemaVersion:2,layers:[]}
  const skipped={name:'publish',run_id:12,run_attempt:1,conclusion:'skipped'}
  const opts={now,repo,protectedTags:new Set(),runFor:()=>run,manifestFor:()=>image,
    jobsFor:()=>({total_count:1,jobs:[skipped]})}
  const select=(rows,override)=>eligibleVersions(rows,{...opts,...override})
  const path='users/owner/packages/container/starter/versions/1'
  const planned=select([candidate]).map(item=>({...item,path}))
  assert.equal(planned.length,1)
  for(const tags of [[],[tag],['latest','run-12-1'],['run-12-2'],['run-12-1-X']]){
    assert.deepEqual(select([{...candidate,metadata:{container:{tags}}}]),[])
  }
  for(const patch of [{status:'in_progress'},{conclusion:'success'},{event:'pull_request'},{head_repository:null},{path:'other'},{updated_at:new Date(now).toISOString()}]){
    assert.deepEqual(select([candidate],{runFor:()=>({...run,...patch})}),[])
  }
  assert.deepEqual(select([candidate],{protectedTags:new Set([tag])}),[])
  for(const jobs of [[],[{...skipped,conclusion:'failure'}],[{...skipped,run_attempt:2}],[{...skipped,run_id:2}]]){
    assert.deepEqual(select([candidate],{jobsFor:()=>({total_count:jobs.length,jobs})}),[])
  }
  assert.deepEqual(select([candidate],{jobsFor:()=>({total_count:101,jobs:[skipped]})}),[])
  const parent={...candidate,id:2,name:'sha256:'+sha+sha.slice(0,24),metadata:{container:{tags:[]}}}
  for(const m of [{schemaVersion:2,manifests:[{digest:candidate.name}]},{...image,subject:{digest:candidate.name}}]){
    assert.deepEqual(select([candidate,parent],{manifestFor:d=>d===candidate.name?image:m}),[])
  }
  assert.throws(()=>select([candidate],{manifestFor:()=>{throw Error('registry unavailable')}}))
  const removed=[],remove=id=>removed.push(id)
  const confirmation=sha256(JSON.stringify(planned))
  assert.throws(()=>applyPlan(planned,'wrong',()=>planned,remove))
  assert.throws(()=>applyPlan(planned,confirmation,()=>[],remove))
  assert.deepEqual(removed,[])
  applyPlan(planned,confirmation,()=>planned,remove)
  assert.deepEqual(removed,[path])
})

import {checkSBOM} from './release/bundle.mjs'
import {checksumList,requireSignedChecksum} from './release/publish.mjs'
test('SBOMs and signed subjects fail closed on missing dependencies or mutations',t=>{
  for(const bad of [{},{spdxVersion:'SPDX-2.3',packages:[]},{spdxVersion:'other',packages:[{}]}]){
    assert.throws(()=>checkSBOM(bad))
  }
  const root=mkdtempSync(join(tmpdir(),'starter-verify-subjects-'))
  t.after(()=>rmSync(root,{recursive:true,force:true}))
  const files={'release.tar.gz':join(root,'package'),'a.spdx.json':join(root,'sbom')}
  for(const f of Object.values(files))writeFileSync(f,'subject')
  const list=checksumList(files),signed=sha256(list)
  assert.equal(list,sha256('subject')+'  a.spdx.json\n'+sha256('subject')+'  release.tar.gz\n')
  requireSignedChecksum(list,signed)
  assert.throws(()=>requireSignedChecksum(list,undefined))
  writeFileSync(files['a.spdx.json'],'edited')
  assert.throws(()=>requireSignedChecksum(checksumList(files),signed))
})
