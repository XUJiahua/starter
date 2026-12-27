// Git-object checks only: no live DB, checkout mutation, runner or network operations.
// The workflow fetches origin/main before resolving a candidate and again before
// accepting its gate. This detects staleness at those points, not at future merge time.
import {execFileSync} from 'node:child_process'

const git=(...args)=>execFileSync('git',['--no-replace-objects',...args],{
  stdio:['ignore','pipe','pipe'],maxBuffer:16*1024*1024
})
const decode=b=>new TextDecoder('utf-8',{fatal:true}).decode(b)
const revision=/^[a-f0-9]{40}$/
export const migrationRoot='server/internal/starter/migrate/sql/'
const migrationName=/^(\d{4})_[a-z0-9_]+\.sql$/
function commit(value){
  if(typeof value!=='string'||!revision.test(value)||/^0+$/.test(value))throw Error('invalid candidate commit')
  if(decode(git('rev-parse','--verify',value+'^{commit}')).trim()!==value)throw Error('candidate commit unavailable')
  return value
}
function ancestor(base,head){
  try{git('merge-base','--is-ancestor',base,head);return true}catch(error){if(error.status===1)return false;throw Error('candidate ancestry unavailable')}
}
function mergeBase(base,head){
  const value=decode(git('merge-base','--all',base,head)).trim()
  return commit(value)
}
function migrationEntries(ref){
  const raw=decode(git('ls-tree','-r','-z','--full-tree',ref,'--',migrationRoot))
  if(!raw.endsWith('\0'))throw Error('migration inventory unavailable')
  const entries=new Map(),numbers=new Set()
  let max=0
  for(const row of raw.slice(0,-1).split('\0')){
    const m=/^(\d{6}) (\w+) ([a-f0-9]{40})\t(.+)$/.exec(row)
    if(!m||!m[4].startsWith(migrationRoot)||m[1]!=='100644'||m[2]!=='blob'||entries.has(m[4]))throw Error('invalid migration tree entry')
    const name=m[4].slice(migrationRoot.length),ordinary=migrationName.exec(name)
    // Preserve the existing nested dialect-specific baseline, never allocate
    // new numbers in that historical lineage.
    if(!ordinary&&!/^v2\/0001_accounts_(postgres|sqlite)\.sql$/.test(name))throw Error('unsupported migration path')
    if(ordinary){
      const number=Number(ordinary[1])
      if(number<1||numbers.has(number))throw Error('duplicate or invalid migration sequence: '+ordinary[1])
      numbers.add(number);max=Math.max(max,number)
    }
    entries.set(m[4],{mode:m[1],sha:m[3],number:ordinary?Number(ordinary[1]):null})
  }
  if(!max)throw Error('missing root migration history')
  return {entries,max}
}
export function checkMigrationLineage(base,head){
  const previous=migrationEntries(commit(base)),current=migrationEntries(commit(head))
  for(const [path,entry] of previous.entries){
    const next=current.entries.get(path)
    if(!next||next.mode!==entry.mode||next.sha!==entry.sha)throw Error('historical migration deleted, renamed or modified: '+path)
  }
  let added=0
  for(const [path,entry] of current.entries){
    if(previous.entries.has(path))continue
    if(entry.number===null||entry.number<=previous.max)throw Error('new migration must append to root history: '+path)
    added++
  }
  return {status:'passed',previousMax:previous.max,currentMax:current.max,added}
}
export function resolveCandidate(event,payload,sha,{diagnostic=false,latestMain}={}){
  const head=commit(event==='pull_request'?payload.pull_request?.head?.sha:sha)
  if(decode(git('rev-parse','--verify','HEAD^{commit}')).trim()!==head)throw Error('checkout does not match pinned candidate HEAD')
  if(decode(git('rev-parse','--is-shallow-repository')).trim()!=='false')throw Error('candidate requires complete Git history')
  let base,eventBase=null,latest=null
  if(event==='pull_request'){
    if(typeof payload.pull_request?.draft!=='boolean')throw Error('invalid PR draft state')
    if(payload.pull_request.draft&&!diagnostic)throw Error('Draft PR cannot produce formal candidate evidence')
    if(payload.pull_request?.base?.ref!=='main')throw Error('only main-target PRs use Starter integration verification')
    eventBase=commit(payload.pull_request.base?.sha)
    latest=commit(latestMain??decode(git('rev-parse','--verify','refs/remotes/origin/main^{commit}')).trim())
    if(!ancestor(eventBase,latest))throw Error('target baseline changed non-fast-forward or is unavailable')
    if(diagnostic)base=mergeBase(latest,head)
    else {
      if(!ancestor(latest,head))throw Error('stale PR candidate: update from current origin/main before formal verification')
      base=latest
    }
  }else if(event==='push'){
    eventBase=commit(payload.before);base=eventBase
    if(!ancestor(base,head))throw Error('push baseline is not an ancestor of candidate')
  }else if(event==='workflow_dispatch'){
    latest=commit(latestMain??decode(git('rev-parse','--verify','refs/remotes/origin/main^{commit}')).trim())
    if(!ancestor(latest,head))throw Error('manual full candidate must include origin/main')
    base=latest
  }else throw Error('unsupported verification event')
  const tree=decode(git('rev-parse','--verify',head+'^{tree}')).trim()
  return {format:'starter-integration-candidate/v1',event,base,head,tree,eventBase,latestMain:latest,
    scope:diagnostic?'diagnostic':'formal',migration:checkMigrationLineage(base,head)}
}
export function requireCandidateReceipt(receipt,event,payload,sha){
  const expected=resolveCandidate(event,payload,sha)
  if(!receipt||JSON.stringify(receipt)!==JSON.stringify(expected))throw Error('candidate receipt missing or target/source changed: rerun formal verification')
  return expected
}
