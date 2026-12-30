#!/usr/bin/env node
import {execFileSync} from 'node:child_process'
import {readFileSync,appendFileSync} from 'node:fs'
import {pathToFileURL} from 'node:url'
import {inventory,PARTIAL_NOTICE,DRAFT_NOTICE} from './require-starter-gates.mjs'
import {resolveCandidate} from './integration-candidate.mjs'
import {lookupEvidence} from './ci-reuse.mjs'
const git=(...args)=>execFileSync('git',args,{maxBuffer:16*1024*1024})
export const docsPaths=[
 'README.md','docs/starter/ci-throughput.md',
 'docs/starter/README.md','docs/starter/architecture.md','docs/starter/operations.md',
 'docs/starter/production-delivery.md','docs/starter/advanced-modules.md','docs/starter/tunnel.md',
]
export function classify(base,head){
 if(!/^[a-f0-9]{40}$/.test(base)||/^0+$/.test(base)||!/^[a-f0-9]{40}$/.test(head))return {lane:'full',reason:'invalid base/head'}
 try{
  git('cat-file','-e',base+'^{commit}');git('cat-file','-e',head+'^{commit}')
  const raw=git('diff','--raw','-z','--no-renames',base,head),text=new TextDecoder('utf-8',{fatal:true}).decode(raw),tokens=text.split('\0');tokens.pop()
  const files=[]
  for(let i=0;i<tokens.length;i+=2){
   const m=/^:(\d{6}) (\d{6}) [a-f0-9]+ [a-f0-9]+ ([AM])$/.exec(tokens[i]),path=tokens[i+1]
   if(!m||!['000000','100644'].includes(m[1])||m[2]!=='100644'||!docsPaths.includes(path))return {lane:'full',reason:'non-whitelisted change'}
   // Decode content too: binary/invalid UTF8 is never documentation validation.
   const body=new TextDecoder('utf-8',{fatal:true}).decode(git('show',head+':'+path));if(body.includes('\0'))throw Error('binary document')
   files.push(path)
  }
  return files.length?{lane:'docs',reason:'verified ordinary documentation diff',files}:{lane:'full',reason:'empty diff'}
 }catch{return {lane:'full',reason:'classification unavailable'}}
}
// This only adds an offline distribution check inside the native release job.
// It never narrows the CI lane or changes the gate inventory.
export function distributionChange(path) {
 return /^(?:\.goreleaser(?:\.publish)?\.yaml$|\.github\/workflows\/release(?:-cleanup)?\.yaml$|Makefile$|deploy\/starter\/Dockerfile|scripts\/(?:release[./]|build-starter-release\.sh$|verify-artifact\.mjs$|runtime-env\/artifact\.mjs$))/.test(path)
}
export function eventRefs(event,payload,sha){
 if(event==='pull_request')return {base:payload.pull_request?.base?.sha,head:payload.pull_request?.head?.sha}
 if(event==='push')return {base:payload.before,head:sha}
 return {base:null,head:sha}
}
// Diagnostic job selection: one `ci-lanes: a,b` line in the PR head commit message.
export function parseLaneDirective(message){
 const lines=String(message??'').split(/\r?\n/).filter(line=>/^\s*ci-lanes\s*:/i.test(line))
 if(!lines.length)return null
 if(lines.length>1)throw Error('multiple ci-lanes directives in head commit message')
 const names=lines[0].replace(/^\s*ci-lanes\s*:/i,'').split(',').map(name=>name.trim())
 if(names.includes(''))throw Error('empty ci-lanes directive; selectable jobs: '+inventory.full.join(', '))
 return names
}
export function resolveJobs(names){
 const unknown=names.filter(name=>!inventory.full.includes(name))
 if(unknown.length)throw Error('unknown ci-lanes job(s): '+unknown.join(', ')+'; selectable jobs: '+inventory.full.join(', '))
 const selected=new Set(),visit=id=>{if(selected.has(id))return;selected.add(id);for(const dep of inventory.requires[id]||[])visit(dep)}
 names.forEach(visit)
 return inventory.full.filter(id=>selected.has(id))
}
// Only pull_request honours the directive; push to main and dispatch always classify normally.
export function applyDirective(result,event,message){
 if(event!=='pull_request')return result
 const names=parseLaneDirective(message)
 return names?{...result,lane:'partial',reason:'ci-lanes directive in head commit message',requested:names,jobs:resolveJobs(names)}:result
}
// Explicit partial diagnostics retain their existing behavior, including in Draft.
export function selectLane(result,event,payload,message){
 const selected=applyDirective(result,event,message)
 if(selected.lane==='partial')return selected
 return event==='pull_request'&&payload.pull_request?.draft===true
  ?{...selected,lane:'draft',reason:'draft PR: fast feedback, not merge evidence'}:selected
}
if(process.argv[1]&&import.meta.url===pathToFileURL(process.argv[1]).href){
 const payload=JSON.parse(readFileSync(process.env.GITHUB_EVENT_PATH,'utf8')),event=process.env.GITHUB_EVENT_NAME,
  refs=eventRefs(event,payload,process.env.GITHUB_SHA),docsCheck=process.argv.includes('--docs-check')
 const message=event==='pull_request'?git('log','-1','--format=%B',refs.head).toString('utf8'):''
 const diagnostic=event==='pull_request'&&(payload.pull_request?.draft===true||!!parseLaneDirective(message))
 const candidate=resolveCandidate(event,payload,process.env.GITHUB_SHA,{diagnostic})
 const classification=event==='workflow_dispatch'?{lane:'full',reason:'manual full verification'}:classify(candidate.base,candidate.head)
 let result={format:'starter-ci-lane/v1',event,base:candidate.base,head:candidate.head,...classification,candidate}
 result=selectLane(result,event,payload,message)
 const distribution=event==='workflow_dispatch'||!candidate.base||git('diff','--name-only','--no-renames','-z',candidate.base,candidate.head).toString().split('\0').some(distributionChange)
 if(result.lane==='full' && event==='push' && !distribution && !payload.forced && !payload.deleted){
  try{
   const evidence=lookupEvidence(candidate)
   result={...result,lane:'reuse',reason:'full PR evidence verified for identical merge tree',jobs:inventory.reuse,evidence}
  }catch{
   console.log('::notice::No matching full PR evidence. Running all jobs.')
  }
 }
 if(docsCheck){
  if(result.lane!=='docs'||candidate.scope!=='formal')throw Error('documentation lane could not be independently verified')
  git('diff','--check',candidate.base,candidate.head)
 }
 console.log(JSON.stringify(result))
 if(result.lane==='partial')console.log('::warning title=ci-lanes partial run::'+PARTIAL_NOTICE)
 if(result.lane==='draft')console.log('::notice title=ci-lanes draft run::'+DRAFT_NOTICE)
 if(process.env.GITHUB_OUTPUT && result.evidence)appendFileSync(process.env.GITHUB_OUTPUT,'evidence='+JSON.stringify(result.evidence)+'\n')
 if(process.env.GITHUB_OUTPUT)appendFileSync(process.env.GITHUB_OUTPUT,`distribution=${distribution}\nlane=${result.lane}\njobs=${result.jobs?','+result.jobs.join(',')+',':''}\ncandidate=${JSON.stringify(candidate)}\n`)
}
