// GHCR's REST API deletes a whole version, never just a tag.
import assert from 'node:assert/strict'
import {execFileSync} from 'node:child_process'
import {appendFileSync} from 'node:fs'
import {pathToFileURL} from 'node:url'
import {api, releases, version} from './policy.mjs'
import {images,sha256} from './bundle.mjs'
import {inspect,packageName,repository} from './registry.mjs'

const retention=30*86400000
const candidate=/^run-([1-9]\d*)-([1-9]\d*)(?:-(?:amd64|arm64))?$/
const stale=(date,now)=>Date.parse(date)<now-retention

// A read-only token can miss drafts. Require positive evidence that no attempt
// ever started publication. A partial or ambiguous job history is insufficient.
export function neverPublished(run,{total_count,jobs}){
  const publishing=jobs.filter(job=>job.name==='publish')
  return jobs.length===total_count && publishing.length===run.run_attempt
    && publishing.every(job=>job.run_id===run.id && job.conclusion==='skipped')
    && publishing.map(job=>job.run_attempt).sort((a,b)=>a-b).every((n,i)=>n===i+1)
}

export function eligibleVersions(versions,{now,repo,protectedTags,runFor,jobsFor,manifestFor}){
  const possible=[]
  for(const row of versions){
    assert.match(row.name,/^sha256:[a-f0-9]{64}$/)
    assert(Number.isSafeInteger(row.id) && row.id>0)
    const tags=row.metadata.container.tags
    assert(Array.isArray(tags))
    if(tags.length!==1 || !stale(row.updated_at,now))continue
    const match=candidate.exec(tags[0])
    if(!match)continue
    const [,id,attempt]=match
    const run=runFor(id)
    if(run.head_repository?.full_name!==repo || run.path!=='.github/workflows/release.yaml'
      || run.event!=='push' || String(run.id)!==id || String(run.run_attempt)!==attempt
      || run.status!=='completed' || !['cancelled','failure','timed_out'].includes(run.conclusion)
      || !stale(run.updated_at,now) || protectedTags.has(run.head_branch))continue
    version(run.head_branch)
    if(!neverPublished(run,jobsFor(id)))continue
    possible.push({id:row.id,digest:row.name,tag:tags[0],updated:row.updated_at})
  }
  if(!possible.length)return []
  // Include untagged indexes and OCI referrers. A child only becomes eligible
  // on a subsequent plan after all referencing parent versions are gone.
  const referenced=new Set()
  for(const row of versions){
    const m=manifestFor(row.name)
    assert.equal(m.schemaVersion,2)
    assert(Array.isArray(m.manifests)||Array.isArray(m.layers))
    for(const ref of [...(m.manifests||[]),...(m.subject?[m.subject]:[])]){
      assert.match(ref.digest,/^sha256:[0-9a-f]{64}$/)
      referenced.add(ref.digest)
    }
  }
  return possible.filter(row=>!referenced.has(row.digest))
}

const get=path=>JSON.parse(execFileSync('gh',['api',path],{encoding:'utf8',maxBuffer:16*1024*1024}))

function list(path){
  const rows=[]
  for(let page=1; ;page++){
    const batch=get(path+'?per_page=100&page='+page)
    assert(Array.isArray(batch))
    rows.push(...batch)
    if(batch.length<100)break
  }
  assert.equal(new Set(rows.map(r=>r.name)).size,rows.length,'unstable version inventory')
  return rows
}

function plan(repo){
  const {owner}=get('repos/'+repo)
  assert(['User','Organization'].includes(owner.type))
  const account=owner.type==='User'?'users':'orgs'
  const protectedTags=new Set(releases().map(r=>r.tag_name))
  const runs=new Map()
  const jobs=new Map()
  const jobsFor=id=>{
    if(!jobs.has(id))jobs.set(id,api('actions/runs/'+id+'/jobs?filter=all&per_page=100'))
    return jobs.get(id)
  }
  const runFor=id=>{
    if(!runs.has(id))runs.set(id,api('actions/runs/'+id))
    return runs.get(id)
  }
  const rows=[]
  for(const image of images){
    const name=packageName(repo,image)
    const pkg=account+'/'+owner.login+'/packages/container/'+name
    assert.equal(get(pkg).repository?.full_name,repo,'package not owned by this repository')
    const manifestFor=digest=>{
      const result=inspect(repository(image)+'@'+digest)
      assert.equal(result.digest,digest)
      return result.manifest
    }
    const path=pkg+'/versions'
    for(const item of eligibleVersions(list(path),{now:Date.now(),repo,protectedTags,runFor,jobsFor,manifestFor})){
      rows.push({path:path+'/'+item.id,...item})
    }
  }
  return rows.sort((a,b)=>a.path.localeCompare(b.path))
}

export function applyPlan(rows,confirmation,refresh,remove){
  assert(rows.length && sha256(JSON.stringify(rows))===confirmation,'review the current non-empty plan first')
  for(const item of rows){
    assert(refresh().some(r=>JSON.stringify(r)===JSON.stringify(item)),'candidate changed, stop')
    remove(item.path)
  }
}

if(process.argv[1] && import.meta.url===pathToFileURL(process.argv[1]).href){
  const {GITHUB_REPOSITORY:repo,GITHUB_STEP_SUMMARY:summary,CONFIRM_PLAN:confirmation}=process.env
  const refresh=()=>plan(repo)
  const rows=refresh()
  const report=JSON.stringify(rows,null,2)+'\nPlan SHA-256 '+sha256(JSON.stringify(rows))
  console.log(report)
  if(summary)appendFileSync(summary,'\n~~~\n'+report+'\n~~~\n')
  if(confirmation){
    assert.equal(process.env.GITHUB_EVENT_NAME,'workflow_dispatch')
    assert.equal(process.env.GITHUB_REF_PROTECTED,'true')
    assert.equal(process.env.GITHUB_REF_TYPE,'tag')
    version(process.env.GITHUB_REF_NAME)
    applyPlan(rows,confirmation,refresh,path=>{
      execFileSync('gh',['api','--method','DELETE',path],{stdio:'inherit'})
      console.log('Removed',path)
    })
  }
}
