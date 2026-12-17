// A bounded operator client, not an HTTP listener/IdP relay. The canonical issuer
// retains normal CA/SNI; only its verified owned public NIC supplies DNS lookup.
import * as https from 'node:https'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {hash,write,fail} from './core.mjs'

export async function operatorIdPRequest(resources,issuer,path,options={}){
 let issuerURL
 try{issuerURL=new URL(issuer)}catch{fail('owned issuer origin required')}
 const origin=issuerURL.origin,u=new URL(path,origin),realm=issuerURL.pathname.slice('/realms/'.length),admin='/admin/realms/'+realm
 if(issuerURL.protocol!=='https:'||!issuerURL.hostname||!issuerURL.pathname.startsWith('/realms/')||!realm||realm.includes('/')||u.origin!==origin||![issuerURL.pathname+'/.well-known/openid-configuration','/realms/master/protocol/openid-connect/token',admin].includes(u.pathname)&&!u.pathname.startsWith(admin+'/'))fail('unreviewed IdP operator request')
 if(Object.keys(options.headers||{}).some(key=>/^(host|forwarded|x-forwarded-.*)$/i.test(key)))fail('untrusted operator authority header')
 const d=resources.d,ref=d.tunnel.containers.find(c=>c.key==='idp'),network=d.tunnel.networks.find(n=>n.key==='public')
 const actual=await resources.inspectContainer(ref);if(!actual.State.Running)fail('owned IdP is stopped')
 const endpoints=await resources.endpoints(ref),endpoint=endpoints.find(e=>e.networkId===network.id)
 if(!endpoint)fail('owned public IdP interface missing')
 const ca=await fs.readFile(join(d.root,'private/tunnel/operator/certificates/idp/ca.crt'))
 const lookup=(hostname,settings,callback)=>{if(hostname!==u.hostname)return callback(new Error('issuer hostname mismatch'));callback(null,settings.all?[{address:endpoint.ipv4,family:4}]:endpoint.ipv4,settings.all?undefined:4)}
 const agent=new https.Agent({ca,lookup,keepAlive:false,rejectUnauthorized:true}),started=Date.now(),entry={method:options.method||'GET',path:u.pathname,query:u.search,containerId:ref.id,ipv4:endpoint.ipv4,status:null}
 const journal=join(d.root,'private/tunnel/idp-operator-commands.json');let entries=[];try{entries=JSON.parse(await fs.readFile(journal,'utf8'))}catch(e){if(e.code!=='ENOENT')throw e};entries.push(entry)
 try{
  return await new Promise((yes,no)=>{
   const request=https.request(u,{method:entry.method,headers:options.headers,agent,lookup,servername:u.hostname,signal:AbortSignal.timeout(5000)},response=>{
    if(!response.socket.authorized||response.socket.remoteAddress!==endpoint.ipv4){request.destroy();no(new Error('operator TLS/owned peer mismatch'));return}
    const parts=[];let size=0
    response.on('data',part=>{size+=part.length;if(size>2*1024**2){request.destroy();no(new Error('IdP response limit'))}else parts.push(part)})
    response.on('end',()=>{try{const raw=Buffer.concat(parts);entry.status=response.statusCode;entry.responseSHA256=hash(raw);yes({status:response.statusCode,body:raw.length?JSON.parse(raw):null})}catch{no(new Error('invalid IdP JSON response'))}})
    response.on('error',()=>no(new Error('IdP operator response failed')))
   })
   request.on('error',()=>no(new Error('IdP operator request unavailable')));request.end(options.body)
  })
 }finally{agent.destroy();entry.milliseconds=Date.now()-started;await write(journal,entries)}
}
