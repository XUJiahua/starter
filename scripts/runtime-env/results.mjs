// Reporting classification never changes test selection or assertions.
const mockedProjects=new Set(['frontend-integration','presentation'])
const injectedTitles=new Set([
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
   rows.push({caseId:test.testId||test.id||spec.id,title:spec.title,file:spec.file,line:spec.line,project:actualProject,networkMode:mockedProjects.has(actualProject)?'mocked':injectedTitles.has(spec.title)?'fault-injected-live':'live',status:test.status,attempts:(test.results||[]).map(r=>({retry:r.retry,status:r.status,duration:r.duration,...failureDiagnostic(spec,r)}))})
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
