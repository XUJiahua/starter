// Finite projection for the existing release/preview result. Never exports raw logs.
import * as fs from 'node:fs/promises'
import {constants} from 'node:fs'
import {dirname,resolve,join} from 'node:path'
import {uuid} from './core.mjs'
import {safeCompilerObservation} from './vite-diagnostics.mjs'
export const releasePhases=Object.freeze(['source-output','vite','embed-assets','ctl-formatter','agent-stamp','go-control','go-edge','go-fixture','agent-descriptor','advanced-check','package','licenses','fixtures','manifest-hash'])
const managerPhases=new Set(['preflight','snapshot','dependency-install','lint','release-script','artifact-check','scratch-cleanup','replay-compare','export'])
const exact=(value,pattern)=>typeof value==='string'&&pattern.test(value)?value:null
const exit=value=>Number.isInteger(value)&&value>=0&&value<=255?value:null
function projectRecords(rows){
 if(!Array.isArray(rows)||rows.length>releasePhases.length)return {state:'invalid',records:[]}
 if(!rows.length)return {state:'missing',records:[]}
 const records=[]
 for(const [index,row] of rows.entries()){
  if(!row||Object.keys(row).sort().join(',')!=='exitCode,phase'||row.phase!==releasePhases[index]||exit(row.exitCode)===null||(row.exitCode!==0&&index!==rows.length-1))return {state:'invalid',records:[]}
  records.push({phase:row.phase,exitCode:row.exitCode})
 }
 return {state:'recorded',records}
}
export function releasePhaseRecords(text){
 if(typeof text!=='string'||Buffer.byteLength(text)>8192)return {state:'invalid',records:[]}
 if(!text)return {state:'missing',records:[]}
 try{return projectRecords(text.trimEnd().split('\n').map(line=>JSON.parse(line)))}
 catch{return {state:'invalid',records:[]}}
}
export async function readReleasePhases(file){
 let handle
 try {
  handle=await fs.open(file,constants.O_RDONLY|constants.O_NOFOLLOW)
  const stat=await handle.stat()
  if(!stat.isFile()||stat.uid!==process.getuid()||(stat.mode&0o777)!==0o600||stat.size>8192)return {state:'invalid',records:[]}
  const buffer=Buffer.alloc(8193),{bytesRead}=await handle.read(buffer,0,buffer.length,0)
  return releasePhaseRecords(buffer.subarray(0,bytesRead).toString('utf8'))
 }catch{return {state:'missing',records:[]}}finally{await handle?.close().catch(()=>{})}
}
export function releaseBuildEvidence({source,buildId,phase='preflight',exitCode=null,script,compiler,cleanup='unknown',status='failed'}={}){
 // Project every value anew. No arbitrary key/message/path is ever forwarded.
 const observed=script?.state==='recorded'?projectRecords(script.records):{state:script?.state==='invalid'?'invalid':'missing',records:[]}
 return {format:'starter-release-build/v1',status:status==='passed'?'passed':'failed',
  source:{commit:exact(source?.commit,/^[a-f0-9]{40}$/),sourceHash:exact(source?.sourceHash,/^[a-f0-9]{64}$/)},
  buildId:exact(buildId,/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/),
  phase:managerPhases.has(phase)?phase:'preflight',exitCode:exit(exitCode),script:observed,...(compiler===undefined?{}:{compiler:safeCompilerObservation(compiler,source)}),
  // Only this build's scratch cleanup. CI resource/action cleanup is separate evidence.
  cleanup:['not-started','removed','failed','unknown'].includes(cleanup)?cleanup:'unknown'}
}
export async function publishReleaseReport(path,evidence){
 // An explicit new file outside the checkout, under an ordinary owned directory.
 // Publication failure is observational; callers preserve the original verdict.
 let temporary
 try {
  const file=resolve(path),parent=dirname(file),stat=await fs.lstat(parent),cwd=await fs.realpath(process.cwd())
  if(file===cwd||file.startsWith(cwd+'/')||parent!==await fs.realpath(parent)||!stat.isDirectory()||stat.uid!==process.getuid())return false
  const candidate=join(parent,'.starter-release-report-'+uuid()+'.tmp')
  const handle=await fs.open(candidate,'wx',0o600)
  // Set only after exclusive creation; a collision never owns the foreign name.
  temporary=candidate
  try{await handle.writeFile(JSON.stringify(releaseBuildEvidence(evidence),null,2)+'\n')}
  finally{await handle.close()}
  // Same-directory link is atomic and never replaces any existing file/symlink.
  // Readers can only see the complete, closed snapshot of the winning attempt.
  await fs.link(temporary,file)
  return true
 }catch{return false}
 finally{if(temporary)await fs.unlink(temporary).catch(()=>{})}
}
