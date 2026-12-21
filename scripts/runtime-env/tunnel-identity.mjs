// Finite acceptance process identities, derived only from the task OS owner.
import {fail} from './core.mjs'
const components=new Set(['browser','idp','starter-control','starter-a','starter-b','pg-control','pg-a','pg-b','agent-a','agent-b','front','edge-tls-a','edge-tls-b','echo-a','echo-b','issues-a','issues-b'])
const negatives=Object.freeze({'negative-whole-private-root':'browser','negative-copied-foreign-key':'browser','negative-copied-ca-signer':'browser','negative-foreign-owner-dsn':'browser','negative-foreign-pg-data':'pg-a'})
export function fixtureOwner(uid=process.getuid(),gid=process.getgid()){
 if(!Number.isSafeInteger(uid)||uid<1||uid>0xffffffff||!Number.isSafeInteger(gid)||gid<0||gid>0xffffffff)fail('nonroot numeric task owner required')
 return {uid,gid}
}
function component(key){const name=negatives[key]||key;if(!components.has(name))fail('unknown finite process component');return name}
export function requireFixtureOwner(owner){const actual=fixtureOwner();if(owner?.uid!==actual.uid||owner?.gid!==actual.gid)fail('fixture owner differs from current task');return actual}
export function fixtureContainerUser(key,owner=fixtureOwner()){
 fixtureOwner(owner.uid,owner.gid);const name=component(key)
 return name==='browser'?'0:0':owner.uid+':'+(name==='idp'?0:owner.gid)
}
export function fixtureExecUser(key,owner=fixtureOwner()){
 fixtureOwner(owner.uid,owner.gid);return owner.uid+':'+(component(key)==='idp'?0:owner.gid)
}
export function parseProcessIdentity(raw){
 if(typeof raw!=='string'||raw.length>32768)fail('process identity unavailable')
 const fields={}
 for(const line of raw.split('\n')){const m=line.match(/^(Uid|Gid|NoNewPrivs|CapEff):\s*(.*?)\s*$/);if(m){if(Object.hasOwn(fields,m[1]))fail('duplicate process identity');fields[m[1]]=m[2]}}
 const ids=name=>{const parts=fields[name]?.split(/\s+/);if(parts?.length!==4||parts.some(x=>!/^\d{1,10}$/.test(x)||Number(x)>0xffffffff))fail('invalid process numeric identity');return parts.map(Number)}
 if(!/^[01]$/.test(fields.NoNewPrivs)||!/^[0-9a-fA-F]{1,16}$/.test(fields.CapEff))fail('invalid process privilege evidence')
 return {uids:ids('Uid'),gids:ids('Gid'),noNewPrivileges:Number(fields.NoNewPrivs),effectiveCapabilities:fields.CapEff.toLowerCase()}
}
export function verifyProcessIdentity(key,owner,before,after,raw,phase='started'){
 fixtureOwner(owner.uid,owner.gid);const name=component(key)
 if(!['started','ready'].includes(phase)||before.Id!==after.Id||!before.State?.Running||!after.State?.Running||!Number.isSafeInteger(before.State.Pid)||before.State.Pid<=0||before.State.Pid!==after.State.Pid||!before.State.StartedAt||before.State.StartedAt!==after.State.StartedAt)fail('owned PID identity changed during observation')
 if(before.Config?.User!==fixtureContainerUser(key,owner)||after.Config?.User!==before.Config.User)fail('Docker user changed during process observation')
 const identity=parseProcessIdentity(raw),cap=BigInt('0x'+identity.effectiveCapabilities)
 // PID1 may already have completed the legitimate setpriv before the first
 // post-start sample. Accept the two complete states, never a mixed identity.
 const rootSetup=name==='browser'&&phase==='started'&&identity.uids.every(n=>n===0)&&identity.gids.every(n=>n===0)
 const uid=rootSetup?0:owner.uid,gid=rootSetup?0:name==='idp'?0:owner.gid
 // Browser alone needs its existing six setup capabilities. After setpriv and
 // for every nonroot component the observed effective set must be empty.
 if(identity.uids.some(n=>n!==uid)||identity.gids.some(n=>n!==gid)||identity.noNewPrivileges!==1||(!rootSetup&&cap!==0n)||(rootSetup&&(cap&~0x1cbn)!==0n))fail('observed process owner or privilege mismatch')
 return {component:key,phase,observedPrivilegeState:rootSetup?'browser-root-setup':'nonroot-owner',hostOwner:owner,dockerUser:before.Config.User,pid:before.State.Pid,startedAt:before.State.StartedAt,...identity,classification:'actual owned PID1 host numeric identity; Docker config recorded separately'}
}
