// Post-cleanup test evidence only. The controller generates the correlation
// ID itself. Never derive it from a browser, request header or upstream log.
import {constants} from 'node:fs'
import * as fs from 'node:fs/promises'
import {basename,join} from 'node:path'
import {hash} from './core.mjs'

const unavailable=reason=>({status:'unavailable',reason})
const uuid=value=>typeof value==='string'&&/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/.test(value)
const finite=(value,allowed)=>allowed.includes(value)?value:'unknown'
const context=value=>finite(value,['active','cancelled','deadline'])

// Mirror only the finite fields of tunnel/proxy_diagnostics.go. No raw row,
// message, timestamp, caller, request data or unknown extension is copied.
function project(row){
 return {
  requestID:row.request_id,
  proxyErrorClass:finite(row.proxy_error_class,['stream_capacity','control_queue_capacity','frame_limit','receive_window','window_credit','protocol','cancelled','deadline','peer_eof','connection_closed','websocket_closed','tls_verification','io_timeout','transport_unavailable']),
  requestContext:context(row.request_context),rootContext:context(row.root_context),
  leaseState:finite(row.lease_state,['active','ended']),
  leaseReason:finite(row.lease_reason,['lease_expired','authorization_failed','authorization_deadline','parent_cancelled','resource_changed','closed']),
  transportOperation:finite(row.transport_operation,['connect_submit','stream_write','stream_read']),
  sessionContext:context(row.session_context),streamContext:context(row.stream_context),
  connectionErrorClass:finite(row.connection_error_class,['none','eof','sync_removed','closed_pipe','connection_closed','cancelled','deadline','frame_limit','buffer_limit','queue_limit','stream_limit','protocol','credit']),
  upstreamDialState:finite(row.upstream_dial_state,['not_started','in_flight','failed','connected','unknown']),
  upstreamFirstReadErrorClass:finite(row.upstream_first_read_error_class,['none','eof','cancelled','deadline','connection_closed','closed_pipe','stream_limit','frame_limit','buffer_limit','queue_limit','protocol','credit','websocket_closed','tls_verification','timeout','unknown']),
  upstreamFirstWriteErrorClass:finite(row.upstream_first_write_error_class,['none','eof','cancelled','deadline','connection_closed','closed_pipe','stream_limit','frame_limit','buffer_limit','queue_limit','protocol','credit','websocket_closed','tls_verification','timeout','unknown']),
  upstreamFirstIOOperation:finite(row.upstream_first_io_operation,['none','read','write','unknown']),
  upstreamLocalCloseState:finite(row.upstream_local_close_state,['not_started','started','unknown'])
 }
}

function eventsFromLog(raw){
 const events=[],counts=new Map()
 const lines=raw.toString('utf8').split('\n',16385)
 if(lines.length>16384)return unavailable('limit')
 for(const line of lines){
  if(line.length>65536)return unavailable('limit')
  // docker logs --timestamps followed by the production zap record.
  const record=/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{9}Z (\{.*)$/.exec(line)
  if(!record)continue
  let row
  try{row=JSON.parse(record[1])}catch{return unavailable('invalid-event')}
  if(row.msg!=='tunnel_event'||row.level!=='info'||typeof row.caller!=='string'||!/^runtime\/runtime\.go:\d+$/.test(row.caller))continue
  if(uuid(row.request_id))counts.set(row.request_id,(counts.get(row.request_id)||0)+1)
  if(row.kind!=='gateway_proxy_failed')continue
  if(row.reason!=='transport_failure'||!uuid(row.request_id))return unavailable('invalid-event')
  if(events.length===32)return unavailable('limit')
  events.push(project(row))
 }
 if(!events.length)return unavailable('no-event')
 if(events.some(row=>counts.get(row.requestID)!==1))return unavailable('ambiguous')
 return {status:'available',events}
}

function bound(home,started,closed,result){
 const {instanceId,runId,datasetId,sourceCommit,source,buildId,artifactSHA256}=result
 const proof=closed.tunnel.controlBuildProof
 return result.cleanup==='success'&&started.state==='ready'&&closed.state==='destroyed'&&
  [instanceId,runId,datasetId,started.managerId,started.allocationId].every(uuid)&&
  typeof buildId==='string'&&/^[a-f0-9-]{36}$/.test(buildId)&&
  /^[a-f0-9]{40}$/.test(sourceCommit)&&source.commit===sourceCommit&&source.dirty===false&&
  [artifactSHA256,source.sourceHash].every(s=>typeof s==='string'&&/^[a-f0-9]{64}$/.test(s))&&
  ['managerId','allocationId','task'].every(k=>started[k]&&started[k]===closed[k])&&
  [started,closed].every(d=>d.mode==='test'&&d.targetKind==='tunnel-topology'&&d.root===join(home,'instances',instanceId)&&
   d.instanceId===instanceId&&d.runId===runId&&d.dataset.datasetId===datasetId&&
   d.source.dirty===false&&d.source.commit===sourceCommit&&d.source.sourceHash===source.sourceHash&&
   d.build.source.commit===sourceCommit&&d.build.source.sourceHash===source.sourceHash&&
   d.activeBuildId===buildId&&d.build.buildId===buildId&&d.build.artifactSHA256===artifactSHA256)&&
  proof.instanceId===instanceId&&proof.revision===sourceCommit&&proof.sourceHash===source.sourceHash&&proof.buildId===buildId
}

// Preserve only process-level failure indicators from the owned Chrome log.
// A flag is diagnostic, never a reason to skip or retry a failed case.
function browserSignals(raw){
 const facts={status:'available',networkServiceCrash:false,gpuExit:false,memoryPressure:false,signal:false}
 for(const line of raw.toString().split('\n')){
  const message=/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{9}Z (.*)$/.exec(line)?.[1]
  if(!message)continue
  if(/^Received signal (?:4|5|6|7|11)\b/.test(message))facts.signal=true
  const event=/^\[\d+:\d+:\d{4}\/[\d.]+:(?:ERROR|FATAL):([\w/]+\.cc):\d+\] (.*)$/.exec(message)
  if(!event)continue
  const [,source,body]=event
  if(source.endsWith('/network_service_instance_impl.cc')&&body.startsWith('Network service crashed'))facts.networkServiceCrash=true
  if(source.endsWith('/gpu_process_host.cc')&&body.startsWith('GPU process exited unexpectedly'))facts.gpuExit=true
  if(/^(?:Out of memory|No space left on device|Cannot allocate memory)\b/.test(body))facts.memoryPressure=true
 }
 return facts
}

export function gatewayProxyEvidence(home,started,closed,result){
 return verifiedLog(home,started,closed,result,'starter-control',eventsFromLog)
}
export function browserFailureEvidence(home,started,closed,result){
 if(result.status!=='failed')return unavailable('not-failed')
 return verifiedLog(home,started,closed,result,'browser',browserSignals)
}

async function verifiedLog(home,started,closed,result,key,projectLog){
 try{
  if(!bound(home,started,closed,result))return unavailable('identity')
  const refs=(closed.tunnel.logEvidence||[]).filter(r=>r.key===key)
  if(refs.length!==1)return unavailable(refs.length?'ambiguous':'missing')
  const {path,bytes,sha256}=refs[0],dir=join(closed.root,'runtime')
  const name=basename(path),prefix='tunnel-'+key+'-'
  if(path!==join(dir,name)||!name.startsWith(prefix)||!name.endsWith('.log')||
   !uuid(name.slice(prefix.length,-4))||await fs.realpath(dir)!==dir)return unavailable('unsafe-log')
  const parent=await fs.lstat(dir)
  if(!parent.isDirectory()||parent.uid!==process.getuid()||parent.mode&0o077)return unavailable('unsafe-log')
  if(!Number.isSafeInteger(bytes)||bytes<0||bytes>4*1024*1024)return unavailable('limit')
  const before=await fs.lstat(path)
  if(!before.isFile()||before.uid!==process.getuid()||before.nlink!==1||before.mode&0o077)return unavailable('unsafe-log')
  const file=await fs.open(path,constants.O_RDONLY|constants.O_NOFOLLOW|constants.O_NONBLOCK)
  try{
   const stat=await file.stat()
   if(stat.dev!==before.dev||stat.ino!==before.ino||stat.nlink!==1||stat.mode&0o077)return unavailable('unsafe-log')
   if(stat.size!==bytes)return unavailable('integrity')
   const raw=Buffer.alloc(bytes+1)
   if((await file.read(raw)).bytesRead!==bytes||hash(raw.subarray(0,bytes))!==sha256)return unavailable('integrity')
   return projectLog(raw.subarray(0,bytes))
  }finally{await file.close()}
 }catch(error){return unavailable(error.code==='ENOENT'?'missing':'unreadable')}
}
