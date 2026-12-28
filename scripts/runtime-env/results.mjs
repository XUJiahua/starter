// Reporting classification never changes test selection or assertions.
const mockedProjects=new Set(['frontend-integration','presentation'])
const injectedTitles=new Set([
 'E+ fault-injected-live cold retry restores the authorized work order link',
 'E+ fault-injected-live unrelated module changes keep the customer draft',
 'E+ fault-injected-live uncertain bulk changes allow read-only cross-page review',
 'fault-injected-live member state waits for row reload before the next audited action',
 'fault-injected-live tunnel keyboard focus canonical navigation and lost registration response',
 '008-B fault-injected-live delayed login chrome still opens the mobile language control',
 '008-B fault-injected-live configured logo 404 falls back in both public consumers',
 'R1 SP2 fault-injected-live customers failed next page never relabels old records',
 'R1 SP2 fault-injected-live projects failed next page never relabels old records',
 'R1 SP2 fault-injected-live attachments failed next page never relabels old records',
 'R1 SP2 fault-injected-live workorders failed next page never relabels old records',
 'R1 SP2 fault-injected-live generated columns subset page failure has no stale range',
 'PX09 fault-injected-live committed create with lost response locks the draft against replay',
 'PX09 fault-injected-live committed create with gateway 502 locks the draft against replay',
 'PX09 fault-injected-live committed create with internal 500 locks the draft against replay',
 // A real backend with a disabled clipboard, delayed reads, or injected brand text.
 'E+ projects keep the current record through split, table drawer and keyboard return',
 'E+ returning before a project list arrives respects focus on original row',
 'E+ returning before a project list arrives respects focus on new search',
 'E+ an older project list arriving after the detail rechecks membership and order once',
 'E+ long brand leaves navigation usable and a reopened role starts at the top',
 'E+ fault-injected-live committed 500 stops the work order batch without replay',
 'E+ fault-injected-live unknown batch remains paused after a real permission change',
 'E+ fault-injected-live unverified 403 progress requires anonymous outcome review',
 'E+ fault-injected-live first password logout remains pinned and exclusive until recovery',
 'E+ fault-injected-live permission refresh interrupts preflight without writing',
 'E+ fault-injected-live real revocation after preview preserves anonymous counts across remount',
 'E+ fault-injected-live second tab account change stops status confirmation',
 'E+ fault-injected-live second tab account change stops CSV delivery',
 'E+ fault-injected-live role edits invalidate a pending preview before confirmation',
 'E+ fault-injected-live platform appointment keeps the confirmed tenant during version lookup',
 'E+ fault-injected-live tenant appointment keeps the picker locked through the final read',
 'E+ fault-injected-live failed focus refresh dismisses an unsubmitted visible password',
 'E+ fault-injected-live confirmed password change retries only the failed sign-out',
 'E+ fault-injected-live unknown password response clears the form and cannot be replayed after refresh',
 'E+ fault-injected-live password cleanup never signs out a replacement session',
 'E+ fault-injected-live password recovery refuses a later session change',
 'E+ fault-injected-live audit preserves the previous summary when a changed search fails',
 'E+ fault-injected-live Keycloak link completion is never replayed after the response is lost',
 'E+ fault-injected-live Keycloak cookie replacement after batch preview prevents confirmation',
 'E+ fault-injected-live Keycloak cookie replacement after batch submission prevents list reload',
 'E+ fault-injected-live Keycloak switch after account check rejects the status command',
 'E+ fault-injected-live Keycloak switch after account check rejects the first CSV read',
 'fault-injected-live unmodified rich product commit followed by gateway 502 never replays POST',
 'fault-injected-live committed role create with gateway 502 locks confirmation until manual resolution',
 'fault-injected-live committed membership create with gateway 502 keeps the form locked after reading',
 'fault-injected-live clipboard denial and malformed display values retain exact identifiers',
 'fault-injected-live unknown enum stays identifiable and is never silently replaced',
 'fault-injected-live late detail response cannot restore revoked data or navigation ownership',
 'unknown upload locks new uploads and stops the remaining files until outcome review',
 'leaving attachments while an upload is pending stops the remaining queue',
 'login about is static and available when authentication endpoints fail',
 'stale customer editor refreshes without overwriting contact changes',
 'stale attachment editor refreshes without overwriting the newer version',
 'stale member editor refreshes and never overwrites a newer grant',
 'stale preview retains editor; matrix remains keyboard accessible at a narrow viewport',
 'workorder captions and unknown fallback preserve actual API enum values',
 'fresh embedded workorder page uses Chinese captions and identifiable unknown status',
 'two generated instances in one Vue app isolate description IDs through lifecycle changes'
])
const actionStates=[
 ['not-found',/element\(s\) not found/i],
 ['not-visible',/Received:\s*hidden|element is not visible/i],
 ['not-enabled',/Received:\s*disabled|element is not enabled/i],
 ['pointer-blocked',/intercepts pointer events/i],
 ['unstable',/element is not stable/i],
 ['detached',/element was detached|element is not attached/i],
 ['ambiguous',/strict mode violation/i]
]
export const provisioningObservationType='starter-provisioning-navigation/v1'
export const provisioningCaseTitle='fresh production account: reviewed CLI plan, no grants, explicit grant, browser CRUD and safe replay'
const exactKeys=(value,keys)=>value&&typeof value==='object'&&!Array.isArray(value)&&JSON.stringify(Object.keys(value).sort())===JSON.stringify([...keys].sort())
const finiteTime=value=>Number.isSafeInteger(value)&&value>=0&&value<=90000
const nullableBoolean=value=>value===null||typeof value==='boolean'
// No free-form text is publishable. This is a diagnostic projection only: it
// never participates in status, case identity, retry or denominator decisions.
export function safeProvisioningObservation(value){
 if(!exactKeys(value,['format','phase','snapshots','requests','truncated','captureFailed','cleanup'])||value.format!==provisioningObservationType||value.phase!=='post-grant'||typeof value.truncated!=='boolean'||typeof value.captureFailed!=='boolean'||!['detached','incomplete'].includes(value.cleanup)||!Array.isArray(value.snapshots)||value.snapshots.length>2||!Array.isArray(value.requests)||value.requests.length>8)return null
 const snapshots=[],requests=[]
 for(const s of value.snapshots){
  if(!exactKeys(s,['point','atMs','state','pathCategory','expectedTenant','documentReady','crudMounted','projectsHeading','contentInert','readBranchMounted','listBusy','emptyVisible','expectedSpaceSelected','visibleAlerts','alertsCapped','contextReady','viewCurrent','hasTenant','canRead','listReady'])||!['goto-complete','assertion-failure'].includes(s.point)||!finiteTime(s.atMs)||!['observed','unavailable','timeout'].includes(s.state)||!['projects','account','login','first-password','home','other','unknown'].includes(s.pathCategory))return null
  if(['expectedTenant','documentReady','crudMounted','projectsHeading','contentInert','readBranchMounted','listBusy','emptyVisible','expectedSpaceSelected','alertsCapped'].some(k=>!nullableBoolean(s[k]))||s.visibleAlerts!==null&&(!Number.isInteger(s.visibleAlerts)||s.visibleAlerts<0||s.visibleAlerts>8))return null
  // These private refs are not exposed by the page. Do not invent readiness or
  // expand production identity/debug interfaces merely to fill these fields.
  if(['contextReady','viewCurrent','hasTenant','canRead','listReady'].some(k=>s[k]!==null))return null
  snapshots.push({...s})
 }
 if(new Set(snapshots.map(s=>s.point)).size!==snapshots.length)return null
 for(const q of value.requests){
  if(!exactKeys(q,['atMs','endMs','status','outcome'])||!finiteTime(q.atMs)||q.endMs!==null&&(!finiteTime(q.endMs)||q.endMs<q.atMs)||q.status!==null&&(!Number.isInteger(q.status)||q.status<100||q.status>599)||!['pending','response','finished','transport-failed'].includes(q.outcome))return null
  requests.push({...q})
 }
 return {format:provisioningObservationType,phase:'post-grant',snapshots,requests,truncated:value.truncated,captureFailed:value.captureFailed,cleanup:value.cleanup}
}
function navigationObservation(spec,test,result,project){
 if(project!=='provisioning'||spec.file!=='provisioning.spec.js'||spec.title!==provisioningCaseTitle)return {}
 const descriptions=new Set()
 for(const annotations of [test.annotations,result.annotations]){
  if(annotations===undefined)continue
  if(!Array.isArray(annotations)||annotations.length>8)return {}
  for(const a of annotations)if(a?.type===provisioningObservationType){if(typeof a.description!=='string'||a.description.length>4096)return {};descriptions.add(a.description)}
 }
 if(descriptions.size!==1)return {}
 try{const value=safeProvisioningObservation(JSON.parse([...descriptions][0]));return value?{navigationObservation:value}:{}}catch{return {}}
}
function failureDiagnostic(spec,result){
 if(!['failed','timedOut','interrupted'].includes(result.status))return {}
 const errors=[result.error,...(Array.isArray(result.errors)?result.errors.slice(0,8):[])].filter(Boolean)
 const error=errors[0],message=typeof error?.message==='string'?error.message.slice(0,2048).replace(/\x1b\[[0-9;]*m/g,''):''
 const kind=result.status==='timedOut'||error?.name==='TimeoutError'?'timeout':error?.name==='AssertionError'||message.includes('expect(')?'assertion':'unknown'
 const expected=typeof spec.file==='string'?spec.file.replaceAll('\\','/'):'',bounded=n=>Number.isSafeInteger(n)&&n>0&&n<=1000000
 let location=null,actionState
 for(const detail of errors){
  const at=detail.location,file=typeof at?.file==='string'?at.file.replaceAll('\\','/'):''
  if(expected&&(file===expected||file.endsWith('/'+expected))&&bounded(at.line)&&bounded(at.column)){
   location={file:spec.file,line:at.line,column:at.column}
   const text=typeof detail.message==='string'?detail.message.slice(0,2048).replace(/\x1b\[[0-9;]*m/g,''):''
   actionState=actionStates.find(([,pattern])=>pattern.test(text))?.[0]
   break
  }
 }
 return {failure:{kind,location,...(actionState?{actionState}:{})}}
}
export function caseResults(raw,project){
 const rows=[]
 const walk=s=>{
  for(const spec of s.specs||[])for(const test of spec.tests||[]){
   const actualProject=test.projectName||project
   rows.push({caseId:test.testId||test.id||spec.id,title:spec.title,file:spec.file,line:spec.line,project:actualProject,networkMode:mockedProjects.has(actualProject)?'mocked':injectedTitles.has(spec.title)?'fault-injected-live':'live',status:test.status,attempts:(test.results||[]).map(r=>({retry:r.retry,status:r.status,duration:r.duration,...failureDiagnostic(spec,r),...navigationObservation(spec,test,r,actualProject)}))})
  }
  for(const child of s.suites||[])walk(child)
 }
 walk(raw);return rows
}
export function requireCompleteResult(raw,expected){
 const rows=caseResults(raw)
 if(rows.length!==expected||rows.some(r=>r.attempts.length!==1||r.attempts[0].status!=='passed')||raw.stats?.unexpected||raw.stats?.skipped)throw new Error('incomplete, skipped or failing case denominator')
 return rows
}

export const escapeCaseTitle=value=>value.replace(/[.*+?^${}()|[\]\\]/g,'\\$&')
export function requireCaseIdentity(rows,expectedIds){
 const actual=rows.map(r=>r.caseId).sort(),expected=[...expectedIds].sort()
 if(JSON.stringify(actual)!==JSON.stringify(expected))throw new Error('executed case identities differ from frozen selection')
}
