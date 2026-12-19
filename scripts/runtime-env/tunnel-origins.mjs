// Explicit operator-provided canonical origins for the existing finite tunnel
// fixture. This is configuration for the same topology, not a second proxy or
// origin router; the default private fixture origins remain unchanged.
import {isIP} from 'node:net'
import {hash,fail} from './core.mjs'
import {readTunnelPrivate} from './tunnel-materials.mjs'

export const publicOriginsFormat='starter-tunnel-public-origins/v1'
// Public override contract is deliberately limited to the four approved
// canonical endpoints; internal onboarding/stream fixture origins stay fixed.
const allowedKeys=['control','a','b','idp']
const requiredOIDC=['control','a','b','idp'],requiredLocal=['control','a','b']
const label=/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/

function canonicalOrigin(key,value,authentication){
 if(typeof value!=='string'||value.length>2048||value!==value.trim())fail('public origin must be an exact HTTPS origin: '+key)
 let u
 try{u=new URL(value)}catch{fail('public origin must be an exact HTTPS origin: '+key)}
 if(u.protocol!=='https:'||u.href!==value+'/')fail('public origin must be an exact HTTPS origin without path/userinfo/query/fragment: '+key)
 if(u.username||u.password||u.search||u.hash||u.pathname!=='/')fail('public origin must be an exact HTTPS origin without path/userinfo/query/fragment: '+key)
 if(u.port!=='8443')fail('public origin must use the owned fixture HTTPS port 8443: '+key)
 const host=u.hostname
 if(!host||host!==host.toLowerCase()||host.length>253||host.endsWith('.')||isIP(host)||!host.includes('.'))fail('public origin requires a lowercase public DNS hostname: '+key)
 const labels=host.split('.')
 if(labels.length<2||labels.some(part=>!label.test(part)))fail('public origin requires a lowercase public DNS hostname: '+key)
 if(['localhost','internal','local','tunnel.test'].includes(host)||host.endsWith('.tunnel.test')||host.endsWith('.internal')||host.endsWith('.local'))fail('public origin cannot reuse an internal fixture name: '+key)
 if(key==='idp'&&authentication!=='oidc')fail('local tunnel profile has no public IdP origin')
 return u.origin
}

export function parseTunnelPublicOrigins(raw,{authentication}){
 if(!Buffer.isBuffer(raw)||raw.length>64*1024)fail('public origin file bounds invalid')
 let value
 try{value=JSON.parse(raw.toString('utf8'))}catch{fail('public origin file must be strict JSON')}
 if(!value||typeof value!=='object'||Array.isArray(value)||JSON.stringify(Object.keys(value).sort())!==JSON.stringify(['format','origins'])||value.format!==publicOriginsFormat)fail('public origin file format mismatch')
 const input=value.origins
 if(!input||typeof input!=='object'||Array.isArray(input))fail('public origin map required')
 const keys=Object.keys(input).sort()
 if(!keys.length||keys.some(key=>!allowedKeys.includes(key)))fail('unknown public origin key')
 const required=authentication==='oidc'?requiredOIDC:requiredLocal
 if(required.some(key=>!keys.includes(key)))fail('public origin file lacks required canonical origins')
 const origins={}
 const hosts=new Set(),hostPorts=new Set()
 for(const key of keys){
  const origin=canonicalOrigin(key,input[key],authentication),u=new URL(origin)
  if(hosts.has(u.hostname)||hostPorts.has(u.host))fail('public origin hostnames must be unique')
  origins[key]=origin;hosts.add(u.hostname);hostPorts.add(u.host)
 }
 return {format:publicOriginsFormat,origins,keys,sha256:hash(raw)}
}

export function mergeTunnelPublicOrigins(base,overrides){
 if(!base||typeof base!=='object'||Array.isArray(base)||!overrides||typeof overrides!=='object'||Array.isArray(overrides))fail('public origin merge requires finite maps')
 const origins={...base}
 for(const [key,origin] of Object.entries(overrides)){
  if(!allowedKeys.includes(key)||!Object.hasOwn(origins,key)||typeof origin!=='string'||new URL(origin).origin!==origin)fail('public origin override key mismatch')
  origins[key]=origin
 }
 const hostnames=new Set(),hostPorts=new Set()
 for(const [key,origin] of Object.entries(origins)){
  const u=new URL(origin)
  if(hostnames.has(u.hostname)||hostPorts.has(u.host))fail('resolved origin hostnames must be unique: '+key)
  hostnames.add(u.hostname);hostPorts.add(u.host)
 }
 return origins
}

export async function readTunnelPublicOrigins(path,{authentication}){
 if(typeof path!=='string'||!path.startsWith('/')||path.split('/').includes('..'))fail('public origin file requires absolute private path')
 const raw=await readTunnelPrivate(path,64*1024)
 return parseTunnelPublicOrigins(raw,{authentication})
}
