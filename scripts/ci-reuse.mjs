// Only a successful, same-repository full PR run may supply evidence for
// the second parent of a main merge. Never execute or extract PR artifacts.
import assert from 'node:assert/strict'
import {execFileSync} from 'node:child_process'
import {createHash} from 'node:crypto'
import {readFileSync,writeFileSync} from 'node:fs'

const inventory=JSON.parse(readFileSync(new URL('./ci-inventory.json',import.meta.url)))
const repo=process.env.GITHUB_REPOSITORY
const proofName='starter-full-pr-1'
const command=(bin,args)=>execFileSync(bin,args,{encoding:'utf8',timeout:20000,stdio:['ignore','pipe','pipe']}).trim()
const git=(...args)=>command('git',args)
const api=path=>JSON.parse(command('gh',['api','repos/'+repo+'/'+path]))

function toolchain(){
  const {ImageOS,ImageVersion}=process.env
  assert(ImageOS && ImageVersion,'missing runner image identity')
  return {node:process.version,go:command('go',['version']),pnpm:command('pnpm',['--version']),
    python:command('python3',['--version']),ImageOS,ImageVersion}
}

export function writeProof(path,candidate,number){
  assert(candidate.event==='pull_request' && candidate.scope==='formal')
  writeFileSync(path,JSON.stringify({format:'starter-full-pr/v1',repo,number,candidate,
    run:Number(process.env.GITHUB_RUN_ID),attempt:Number(process.env.GITHUB_RUN_ATTEMPT),tools:toolchain()}),{flag:'wx'})
}

function readProof(run){
  const path='actions/runs/'+run+'/artifacts?name='+proofName
  const {artifacts,total_count}=api(path)
  assert(total_count===1 && artifacts.length===1)
  const [file]=artifacts
  assert(file.name===proofName && file.workflow_run.id===run && file.expired===false &&
    Number.isSafeInteger(file.id) && file.size_in_bytes>0 && file.size_in_bytes<16384)
  const bytes=execFileSync('gh',['api','repos/'+repo+'/actions/artifacts/'+file.id+'/zip'],
    {timeout:20000,maxBuffer:65536,stdio:['ignore','pipe','pipe']})
  assert.equal(bytes.length,file.size_in_bytes)
  assert.equal(file.digest,'sha256:'+createHash('sha256').update(bytes).digest('hex'))
  const json=execFileSync('python3',['-I','-c',`
import io,sys,zipfile
with zipfile.ZipFile(io.BytesIO(sys.stdin.buffer.read())) as z:
    entry, = z.infolist()
    if entry.filename != 'full-pr.json' or entry.file_size > 8192:
        raise ValueError('unexpected receipt')
    sys.stdout.buffer.write(z.read(entry))
`],{input:bytes,maxBuffer:16384,stdio:['pipe','pipe','pipe']})
  return JSON.parse(json)
}

export function fullJobNames(){
  return ['changes',...inventory.full.flatMap(id=>inventory.matrix[id]?.map(v=>id+' ('+v+')')||[id]),'starter-gate']
}

export function checkEvidence({repository,merge,head,pr,run,jobs,proof,tools}){
  const {base,tree,migration}=merge
  assert(merge.event==='push' && merge.scope==='formal' && merge.eventBase===base)
  assert(pr.merged_at && pr.state==='closed' && pr.merge_commit_sha===merge.head && pr.base.ref==='main')
  assert(Number.isSafeInteger(pr.number) && pr.head.sha===head && pr.base.sha===base)
  assert(pr.head.repo.full_name===repository && pr.base.repo.full_name===repository)
  assert(run.event==='pull_request' && run.path==='.github/workflows/ci.yaml' && run.head_sha===head &&
    run.head_repository.full_name===repository && run.repository.full_name===repository)
  assert(run.status==='completed' && run.conclusion==='success' && run.run_attempt===1 &&
    Date.parse(run.updated_at)<=Date.parse(pr.merged_at))
  assert.deepEqual(proof,{format:'starter-full-pr/v1',repo:repository,number:pr.number,run:run.id,attempt:1,tools,
    candidate:{format:merge.format,event:'pull_request',head,base,tree,eventBase:base,latestMain:base,scope:'formal',migration}})
  const skipped=[...inventory.docs,...inventory.draft]
  assert.equal(jobs.total_count,jobs.jobs.length)
  assert.deepEqual(jobs.jobs.map(j=>j.name).sort(),[...fullJobNames(),...skipped].sort())
  for(const job of jobs.jobs){
    assert(job.run_id===run.id && job.run_attempt===1 && job.head_sha===head && job.status==='completed')
    assert.equal(job.conclusion,skipped.includes(job.name)?'skipped':'success')
  }
  return {pr:pr.number,head,run:run.id,attempt:run.run_attempt}
}

export function mergeParent(merge){
  const parents=git('show','-s','--format=%P',merge.head).split(' ')
  assert(parents.length===2 && parents[0]===merge.base)
  const head=parents[1]
  git('merge-base','--is-ancestor',merge.base,head)
  assert.equal(git('rev-parse',head+'^{tree}'),merge.tree)
  return head
}

// This only adds an offline distribution check inside the native release job.
// It never narrows the CI lane or changes the gate inventory.
export function distributionChange(path) {
 return /^(?:\.goreleaser(?:\.publish)?\.yaml$|\.github\/workflows\/release(?:-cleanup)?\.yaml$|Makefile$|deploy\/starter\/Dockerfile|scripts\/(?:release[./]|build-starter-release\.sh$|verify-artifact\.mjs$|runtime-env\/artifact\.mjs$))/.test(path)
}

export function distributionRequired(candidate){
  if(candidate.event==='workflow_dispatch'||!candidate.base)return true
  const files=execFileSync('git',['diff','--name-only','--no-renames','-z',candidate.base,candidate.head],{maxBuffer:16*1024*1024})
  return files.toString().split('\0').some(distributionChange)
}

export function lookupEvidence(merge,payload){
  assert(payload.forced===false && payload.deleted===false && payload.after===merge.head)

  assert(process.env.GITHUB_EVENT_NAME==='push' && process.env.GITHUB_REF==='refs/heads/main')
  const head=mergeParent(merge)
  const pulls=api('commits/'+merge.head+'/pulls')
  assert.equal(pulls.length,1)
  const {workflow_runs:runs}=api('actions/workflows/ci.yaml/runs?event=pull_request&head_sha='+head+'&per_page=1')
  assert(runs.length===1 && Number.isSafeInteger(runs[0].id))
  const run=runs[0]
  return checkEvidence({repository:repo,merge,head,pr:pulls[0],run,tools:toolchain(),
    jobs:api('actions/runs/'+run.id+'/jobs?per_page=100'),proof:readProof(run.id)})
}
