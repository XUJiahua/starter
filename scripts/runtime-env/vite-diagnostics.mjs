// Node-only, opt-in observation of the real bundler error. Never parses messages.
import * as fs from 'node:fs/promises'
import {constants} from 'node:fs'
import {createHash} from 'node:crypto'
import {resolve,dirname,relative,join,isAbsolute,basename} from 'node:path'
const sha=value=>createHash('sha256').update(value).digest('hex')
const uuid=/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/
const categories=new Set(['parse','missing-export','unresolved-import','plugin','syntax','vue','css','unclassified'])
const codes=new Map([['PARSE_ERROR','parse'],['MISSING_EXPORT','missing-export'],['UNRESOLVED_IMPORT','unresolved-import'],['PLUGIN_ERROR','plugin']])
const pathShape=value=>typeof value==='string'&&value.length<=240&&/^web\/[A-Za-z0-9_./-]+\.(?:vue|[cm]?js|jsx|ts|tsx|css|scss|sass|html|json)$/.test(value)&&!value.split('/').some(p=>p==='..'||p==='.'||!p)
function inventory(source){
 if(!Array.isArray(source?.files)||source.files.length>20000||typeof source.sourceHash!=='string'||source.sourceHash.length!==64)return null
 if(!source.files.every(row=>row&&Object.keys(row).sort().join(',')==='mode,path,sha256,size'&&typeof row.path==='string'&&row.path.length<=512&&Number.isInteger(row.mode)&&row.mode>=0&&row.mode<=0o777&&Number.isSafeInteger(row.size)&&row.size>=0&&typeof row.sha256==='string'&&row.sha256.length===64&&/^[a-f0-9]{64}$/.test(row.sha256)))return null
 if(sha(JSON.stringify(source.files))!==source.sourceHash)return null
 return new Set(source.files.map(row=>row.path).filter(pathShape))
}
async function privateJson(file,limit){
 const handle=await fs.open(file,constants.O_RDONLY|constants.O_NOFOLLOW|constants.O_NONBLOCK)
 try {
  const stat=await handle.stat()
  if(!stat.isFile()||stat.uid!==process.getuid()||(stat.mode&0o777)!==0o600||stat.size>limit)throw Error('invalid private observation')
  const buffer=Buffer.alloc(limit+1),{bytesRead}=await handle.read(buffer,0,buffer.length,0)
  if(bytesRead>limit)throw Error('oversized observation')
  return JSON.parse(buffer.subarray(0,bytesRead).toString('utf8'))
 }finally{await handle.close()}
}
function sourcePath(id,root,files){
 if(typeof id!=='string'||id.length>1024||/[\x00-\x20\x7f-\x9f\\%#]/u.test(id)||id.includes('://')||id.startsWith('//'))return null
 const path=id.split('?')[0]
 if(path.split('/').includes('..'))return null
 const full=isAbsolute(path)?path:resolve(path.startsWith('web/')?root:join(root,'web'),path)
 const candidate=relative(root,full)
 return pathShape(candidate)&&files.has(candidate)?candidate:null
}
export function safeCompilerObservation(value,source){
 const invalid={state:'invalid',records:[],truncated:false}
 try {
  if(!value||Object.keys(value).sort().join(',')!=='records,state,truncated'||!['recorded','missing','invalid'].includes(value.state)||!Array.isArray(value.records)||value.records.length>4||typeof value.truncated!=='boolean')return invalid
  if(value.state!=='recorded')return value.records.length===0&&!value.truncated?{state:value.state,records:[],truncated:false}:invalid
  if(!value.records.length)return invalid
  const files=inventory(source)
  const records=[]
  for(const row of value.records){
   if(!row||Object.keys(row).sort().join(',')!=='category,column,file,hook,line'||!['build-end','render-error'].includes(row.hook)||!categories.has(row.category))return invalid
   if(row.file!==null&&(!files||!pathShape(row.file)||!files.has(row.file)))return invalid
   const number=(value,min)=>value===null||(Number.isInteger(value)&&value>=min&&value<=1000000)
   if(!number(row.line,1)||!number(row.column,0)||row.file===null&&(row.line!==null||row.column!==null))return invalid
   records.push({hook:row.hook,category:row.category,file:row.file,line:row.line,column:row.column})
  }
  return {state:'recorded',records,truncated:value.truncated}
 }catch{return invalid}
}
export function projectCompilerError(error,hook,{source,root}){
 try {
 const files=inventory(source)
 if(!files)return {state:'invalid',records:[],truncated:false}
 // Bounded documented error collection/cause only. Never inspect message/stack/frame.
 const errors=Array.isArray(error?.errors)?error.errors:[error]
 const records=errors.slice(0,4).map(value=>{
  const row=value?.cause&&typeof value.cause==='object'&&!value.id&&!value.loc?value.cause:value
  const loc=row?.loc,file=sourcePath(loc?.file??row?.id,root,files)
  const category=codes.get(row?.code)??(row?.name==='SyntaxError'?'syntax':row?.plugin==='vite:vue'?'vue':row?.plugin==='vite:css'?'css':'unclassified')
  return {hook,category,file,line:file&&Number.isInteger(loc?.line)&&loc.line>=1&&loc.line<=1000000?loc.line:null,column:file&&Number.isInteger(loc?.column)&&loc.column>=0&&loc.column<=1000000?loc.column:null}
 })
 return safeCompilerObservation({state:'recorded',records,truncated:errors.length>4},source)
 }catch{return {state:'invalid',records:[],truncated:false}}
}
export async function readViteDiagnostics(file,{source,buildId}){
 try {
  const value=await privateJson(file,8192)
  if(Object.keys(value).sort().join(',')!=='buildId,compiler,format,source'||value.format!=='starter-vite-diagnostic/v1'||Object.keys(value.source).sort().join(',')!=='commit,sourceHash'||value.source.commit!==source.commit||value.source.sourceHash!==source.sourceHash||value.buildId!==buildId)return {state:'invalid',records:[],truncated:false}
  return safeCompilerObservation(value.compiler,source)
 }catch(error){return {state:error.code==='ENOENT'?'missing':'invalid',records:[],truncated:false}}
}
export function releaseCompilerObservation({root,environment=process.env}){
 const output=environment.STARTER_RELEASE_VITE_DIAGNOSTIC,metadata=environment.STARTER_SOURCE_METADATA,buildId=environment.STARTER_BUILD_ID
 if(!output||!metadata||typeof buildId!=='string'||buildId.length!==36||!uuid.test(buildId))return false
 let context
 const capture=async(error,hook)=>{
  if(!error||!context)return
  let handle
  try {
   const compiler=projectCompilerError(error,hook,context)
   handle=await fs.open(output,'wx',0o600)
   await handle.writeFile(JSON.stringify({format:'starter-vite-diagnostic/v1',source:{commit:context.source.commit,sourceHash:context.source.sourceHash},buildId,compiler})+'\n')
  }catch{/* Observation must never throw into the original bundler failure. */}
  finally{await handle?.close().catch(()=>{})}
 }
 return {name:'starter-release-compiler-observation',apply:'build',
  async configResolved(){
   try {
    const parent=dirname(resolve(metadata)),stat=await fs.lstat(parent)
    if(parent!==await fs.realpath(parent)||!stat.isDirectory()||stat.uid!==process.getuid()||(stat.mode&0o777)!==0o700||dirname(resolve(output))!==parent||!basename(output).startsWith('vite-diagnostic-')||!basename(output).endsWith('.json')||basename(output).length!=='vite-diagnostic-'.length+36+5||!uuid.test(basename(output).slice('vite-diagnostic-'.length,-5)))return
    const source=await privateJson(metadata,2*1024**2)
    if(source.format!=='starter-source/v1'||typeof source.commit!=='string'||source.commit.length!==40||!/^[a-f0-9]{40}$/.test(source.commit)||!inventory(source))return
    context={root:resolve(root),source}
   }catch{/* Missing/invalid metadata disables observation, never the build. */}
  },
  async buildEnd(error){await capture(error,'build-end')},
  async renderError(error){await capture(error,'render-error')}
 }
}
