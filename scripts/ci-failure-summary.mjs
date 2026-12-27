#!/usr/bin/env node
// Read only the existing finite browser evidence families. Never read logs,
// traces, credentials, arbitrary receipt paths or encrypted artifacts.
import * as fs from 'node:fs/promises'
import {constants} from 'node:fs'
import {join,resolve} from 'node:path'
import {pathToFileURL} from 'node:url'
import {hash,json} from './runtime-env/core.mjs'
import {publicFailureText,publicSummaryLine,secretValues} from './runtime-env/evidence.mjs'

export function failureSummaries(raw,suite,secrets=[]){
 const rows=[]
 const walk=s=>{
  for(const spec of s.specs||[])for(const test of spec.tests||[]){
   const failed=(test.results||[]).find(r=>['failed','timedOut','interrupted'].includes(r.status))
   if(!failed||test.status==='expected')continue
   const error=failed.errors?.[0]??failed.error
   rows.push({format:'starter-ci-failure/v1',stage:'case-execution',
    suite:publicFailureText(suite,secrets),title:publicFailureText(spec.title,secrets),
    message:publicFailureText(error?.message,secrets,{message:true})})
  }
  for(const child of s.suites||[])walk(child)
 }
 walk(raw);return rows
}

const uuid=/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/
async function privateEntry(path,directory){
 const stat=await fs.lstat(path)
 if(stat.isSymbolicLink()||stat.uid!==process.getuid()||(stat.mode&0o777)!==(directory?0o700:0o600)||await fs.realpath(path)!==resolve(path)||(directory?!stat.isDirectory():!stat.isFile()||stat.size>32*1024**2))throw Error('unsafe summary evidence')
}
async function children(path,pattern){
 try{await privateEntry(path,true)}catch(e){if(e.code==='ENOENT')return [];throw e}
 return (await fs.readdir(path)).filter(name=>pattern.test(name)).sort().map(name=>join(path,name))
}
// GitHub parses workflow commands (`::name::`) only at the start of a log line. Every
// published line is therefore either one single-line JSON object or a fixed notice;
// anything else is replaced, so no field value can start a line.
const notices=new Set(['CI failure summary unavailable for an attempt; private evidence retained.','CI failure summary unavailable; private evidence retained.'])
export function safeLine(line){
 return typeof line==='string'&&(notices.has(line)||line.startsWith('{"format":"starter-ci-failure/v1"')&&!/[\r\n\u2028\u2029]/.test(line))?line:'CI failure summary unavailable for an attempt; private evidence retained.'
}
export async function publishFailureSummaries(root,output=console.log,environment=process.env){
 const emit=line=>output(safeLine(line))
 if(!root)return
 await privateEntry(root,true)
 const secrets=secretValues(environment,{strict:true}),excluded=new Set()
 // A successful retention control deliberately creates a failed variant run.
 // Keep that control separate from product failures in the same job.
 for(const dir of await children(join(root,'retention-controls'),uuid)){
  await privateEntry(dir,true)
  const file=join(dir,'retention-control-result.json')
  try{
   await privateEntry(file,false);const control=await json(file)
   if(control.format==='starter-retention-control/v1'&&control.status==='passed')excluded.add(control.variantSourceCommit)
  }catch{/* Incomplete controls do not suppress failures. */}
 }
 const attempts=[]
 for(const run of await children(join(root,'runs'),uuid)){
  for(const suite of await children(run,/^suite-(?:[a-f0-9]{2}){1,128}$/))attempts.push(...await children(suite,uuid))
 }
 for(const run of await children(join(root,'oracles'),/^(?:delivery|fresh-runtime)-[a-f0-9-]{36}$/))attempts.push(...await children(run,/^browser(?:-source|-restored)?$/))
 for(const dir of attempts){
  try{
   await privateEntry(dir,true)
   const resultPath=join(dir,'result.json');await privateEntry(resultPath,false)
   const result=await json(resultPath)
   if(result.format!=='starter-test-result/v1'||result.status!=='failed'||excluded.has(result.sourceCommit))continue
   const rawPath=join(dir,'raw-result.json');await privateEntry(rawPath,false)
   const handle=await fs.open(rawPath,constants.O_RDONLY|constants.O_NOFOLLOW)
   let bytes
   try{
    if((await handle.stat()).size>32*1024**2)throw Error('oversized summary result')
    bytes=await handle.readFile()
   }finally{await handle.close()}
   if(bytes.length>32*1024**2||hash(bytes)!==result.rawSHA256)throw Error('invalid summary result')
   for(const row of failureSummaries(JSON.parse(bytes),result.suite,secrets))emit(publicSummaryLine(row))
  }catch{emit('CI failure summary unavailable for an attempt; private evidence retained.')}
 }
}
if(process.argv[1]&&import.meta.url===pathToFileURL(process.argv[1]).href){
 try{await publishFailureSummaries(process.env.STARTER_PREVIEW_HOME)}
 catch{console.log('CI failure summary unavailable; private evidence retained.')}
}
