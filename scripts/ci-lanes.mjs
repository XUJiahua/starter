#!/usr/bin/env node
import {execFileSync} from 'node:child_process'
import {readFileSync,appendFileSync} from 'node:fs'
import {pathToFileURL} from 'node:url'
import {inventory,PARTIAL_NOTICE} from './require-starter-gates.mjs'
const git=(...args)=>execFileSync('git',args,{maxBuffer:16*1024*1024})
export const docsPaths=[
 'README.md','docs/starter/ci-throughput.md','docs/starter/handoff.md',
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
if(process.argv[1]&&import.meta.url===pathToFileURL(process.argv[1]).href){
 const payload=JSON.parse(readFileSync(process.env.GITHUB_EVENT_PATH,'utf8')),refs=eventRefs(process.env.GITHUB_EVENT_NAME,payload,process.env.GITHUB_SHA)
 let result={format:'starter-ci-lane/v1',event:process.env.GITHUB_EVENT_NAME,...refs,...classify(refs.base,refs.head)}
 if(!process.argv.includes('--docs-check'))result=applyDirective(result,process.env.GITHUB_EVENT_NAME,process.env.GITHUB_EVENT_NAME==='pull_request'?git('log','-1','--format=%B',refs.head).toString('utf8'):'')
 if(process.argv.includes('--docs-check')){
  if(result.lane!=='docs')throw Error('documentation lane could not be independently verified')
  git('diff','--check',refs.base,refs.head)
 }
 console.log(JSON.stringify(result))
 if(result.lane==='partial')console.log('::warning title=ci-lanes partial run::'+PARTIAL_NOTICE)
 if(process.env.GITHUB_OUTPUT)appendFileSync(process.env.GITHUB_OUTPUT,`lane=${result.lane}\njobs=${result.jobs?','+result.jobs.join(',')+',':''}\n`)
 if(process.env.GITHUB_STEP_SUMMARY)appendFileSync(process.env.GITHUB_STEP_SUMMARY,`CI lane: **${result.lane}** (${result.reason}). ${result.lane==='docs'?'Business verification is not executed.':result.lane==='partial'?`Selected jobs: ${result.jobs.join(', ')}. ${PARTIAL_NOTICE}`:'Complete verification required.'}\n`)
}
