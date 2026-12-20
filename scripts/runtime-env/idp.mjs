import {fixtureImageReference} from './tunnel-images.mjs'
import {saveState} from './state.mjs'
import * as fs from 'node:fs/promises'
import { createServer } from 'node:net'
import {fileURLToPath} from 'node:url'
import { join,dirname } from 'node:path'
import { randomBytes } from 'node:crypto'
import { json,write,uuid,run,fail,withCleanup } from './core.mjs'
import { startOwned,inspectOwned,removeOwned } from './containers.mjs'
const random=()=>randomBytes(32).toString('hex')
const freePort=()=>new Promise((yes,no)=>{const s=createServer();s.once('error',no);s.listen(0,'127.0.0.1',()=>{const p=s.address().port;s.close(()=>yes(p))})})
export async function createDevIdP(instance,templates,{tls}={}){
 const path=join(instance.root,'private','idp',instance.dataset.datasetId);await fs.mkdir(path,{recursive:true,mode:0o700})
 const port=tls?.port||await freePort(),template=async name=>json(join(templates,tls?'keycloak-'+name+'.json':name+'.json')),realm=await template('realm');realm.realm='starter-'+instance.dataset.datasetId;realm.id=uuid();realm.sslRequired=tls?'all':'none'
 realm.clients=await template('clients');realm.users=await template('users')
 const d={format:'starter-idp/v1',path,datasetId:instance.dataset.datasetId,logPath:join(instance.root,'runtime','keycloak-'+instance.dataset.datasetId),realm:realm.realm,realmId:realm.id,issuer:`${tls?'https://localhost':'http://127.0.0.1'}:${port}/realms/${realm.realm}`,origin:`${tls?'https://localhost':'http://127.0.0.1'}:${port}`,clientId:'starter-web',clientUUID:uuid(),clientSecret:random(),password:random(),adminUsername:'starter-test-admin',adminPassword:random()}
 await fs.mkdir(dirname(d.logPath),{recursive:true,mode:0o700})
 if(tls)d.caPath=join(tls.directory,'ca.crt')
 for(const client of realm.clients){client.id=d.clientUUID;client.secret=d.clientSecret;client.redirectUris=[instance.origins.local+'/api/starter/auth/oidc/keycloak/callback'];client.webOrigins=[instance.origins.local];client.attributes={...(client.attributes||{}),'post.logout.redirect.uris':instance.origins.local+'/api/starter/auth/logout/callback'}}
 for(const user of realm.users)for(const credential of user.credentials||[])if(credential.type==='password')credential.value=d.password
 const imports=join(path,'import');await fs.mkdir(imports,{mode:0o700});await write(join(imports,'realm.json'),realm)
 const record=async resource=>{d.resource=resource;instance.idp=d;await write(join(path,'idp.json'),d);await saveState(instance)}
 const env={...process.env,KC_BOOTSTRAP_ADMIN_USERNAME:d.adminUsername,KC_BOOTSTRAP_ADMIN_PASSWORD:d.adminPassword}
 const args=['--user','0:0','--cap-drop=ALL','--cap-add=DAC_OVERRIDE','--security-opt=no-new-privileges','--memory=1g','--cpus=2','--pids-limit=512','--label','starter.dataset='+instance.dataset.datasetId,'--label','starter.realm='+realm.id,'--label','starter.client='+d.clientUUID,'-e','KC_BOOTSTRAP_ADMIN_USERNAME','-e','KC_BOOTSTRAP_ADMIN_PASSWORD','-v',imports+':/opt/keycloak/data/import:ro']
 if(tls)args.push('--network','host','-v',join(tls.directory,'server.crt')+':/tls/server.crt:ro','-v',join(tls.directory,'server.key')+':/tls/server.key:ro')
 else args.push('-p',`127.0.0.1:${port}:8080`)
 args.push(fixtureImageReference('keycloak'),tls?'start':'start-dev','--import-realm','--hostname='+d.origin)
 if(tls)args.push('--https-port='+port,'--https-certificate-file=/tls/server.crt','--https-certificate-key-file=/tls/server.key','--http-enabled=false')
 await startOwned({name:'starter-idp-'+instance.dataset.datasetId,allocationId:instance.allocationId,managerId:instance.managerId,task:instance.task,args,env,record})
 for(let n=0;n<180;n++){
  const c=await inspectOwned(d.resource);if(!c.State.Running)fail('owned Keycloak exited before discovery')
  try{const response=await idpRequest(d,d.issuer+'/.well-known/openid-configuration');if(response.status===200&&response.body.issuer===d.issuer)break;if(n===179)fail('IdP discovery mismatch')}catch(e){if(n===179)throw e}
  await new Promise(r=>setTimeout(r,500))
 }
 await verifyDevRealm(d);d.ready=true;await write(join(path,'idp.json'),d);await saveState(instance)
 return d
}
export async function idpRequest(d,url,options={},responseContract={}){
 if(!url.startsWith(d.origin+'/'))fail('IdP request origin mismatch')
 const raw=await run(process.execPath,[fileURLToPath(new URL('./fetch-trusted.mjs',import.meta.url))],{input:JSON.stringify({url,options,...responseContract}),env:{...process.env,...(d.caPath?{NODE_EXTRA_CA_CERTS:d.caPath}:{})}})
 return JSON.parse(raw)
}
// Ordinary governance HTTP, after the app is ready. Fixtures never prebind sub.
export async function configureOwnedProvider(instance,{username,password}){
 const d=instance.idp;await verifyDevRealm(d)
 const request=async(path,options={})=>{
  const raw=await run(process.execPath,[fileURLToPath(new URL('./fetch-trusted.mjs',import.meta.url))],{input:JSON.stringify({url:instance.origins.local+'/api'+path,options}),env:{...process.env,...(d.caPath?{NODE_EXTRA_CA_CERTS:d.caPath}:{})}})
  const result=JSON.parse(raw);if(result.status!==200)fail('owned provider governance request failed: '+path)
  return result.body.data
 }
 const login=await request('/base/login',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({username,password})})
 const headers={'Content-Type':'application/json','x-token':login.token,Origin:instance.origins.local}
 const rows=await request('/starter/platform/providers',{headers})
 let provider=rows.find(row=>row.issuer===d.issuer)
 if(!provider){
  const checked=await request('/starter/platform/providers/test',{method:'POST',headers,body:JSON.stringify({issuer:d.issuer,clientId:d.clientId,clientSecret:d.clientSecret})})
  provider=await request('/starter/platform/providers',{method:'POST',headers,body:JSON.stringify({id:checked.providerId,checkId:checked.checkId,name:'Keycloak',allowJit:true,displayNameClaim:'name',emailClaim:'email',emailVerifiedClaim:'email_verified',reason:'owned disposable online provider setup'})})
 }
 const auth=await idpRequest(d,d.origin+'/realms/master/protocol/openid-connect/token',{method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:new URLSearchParams({grant_type:'password',client_id:'admin-cli',username:d.adminUsername,password:d.adminPassword}).toString()})
 if(auth.status!==200)fail('owned client configuration authentication failed')
 const adminHeaders={Authorization:'Bearer '+auth.body.access_token,'Content-Type':'application/json'},path=d.origin+'/admin/realms/'+d.realm+'/clients/'+d.clientUUID
 const client=await idpRequest(d,path,{headers:adminHeaders});if(client.status!==200||client.body.id!==d.clientUUID)fail('owned client configuration identity changed')
 const changed=await idpRequest(d,path,{method:'PUT',headers:adminHeaders,body:JSON.stringify({...client.body,redirectUris:[instance.origins.local+'/api/starter/auth/oidc/'+provider.id+'/callback'],webOrigins:[instance.origins.local],attributes:{...(client.body.attributes||{}),'post.logout.redirect.uris':instance.origins.local+'/api/starter/auth/logout/callback'}})},{expectedStatus:204,expectEmpty:true})
 if(changed.status!==204)fail('owned client redirect registration failed')
 await request('/starter/auth/logout',{method:'POST',headers})
 instance.idp.providerId=provider.id
 await saveState(instance)
}
export async function verifyDevRealm(d){
 await inspectOwned(d.resource)
 const auth=await idpRequest(d,d.origin+'/realms/master/protocol/openid-connect/token',{method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:new URLSearchParams({grant_type:'password',client_id:'admin-cli',username:d.adminUsername,password:d.adminPassword}).toString()})
 if(auth.status!==200)fail('owned IdP administrative identity unavailable')
 const headers={Authorization:'Bearer '+auth.body.access_token}
 const response=await idpRequest(d,d.origin+'/admin/realms/'+d.realm,{headers})
 if(response.status!==200||response.body.id!==d.realmId)fail('realm identity mismatch; cleanup refused')
 const clients=await idpRequest(d,d.origin+'/admin/realms/'+d.realm+'/clients?clientId='+d.clientId,{headers}),list=clients.body
 if(clients.status!==200||list.length!==1||list[0].id!==d.clientUUID)fail('client identity mismatch; cleanup refused')
}
export async function resumeIdP(d){
 const container=await inspectOwned(d.resource)
 if(!container.State.Running)await run('docker',['start',d.resource.id])
 for(let n=0;n<180;n++){try{await verifyDevRealm(d);return}catch(e){if(n===179)throw e;await new Promise(r=>setTimeout(r,500))}}
}
export async function stopIdP(d){
 const before=await inspectOwned(d.resource,{allowAbsent:!d.ready});if(!before)return
 if(d.ready)await verifyDevRealm(d)
 if(before.State.Running)await run('docker',['stop','--time','10',d.resource.id])
 const after=await inspectOwned(d.resource)
 if(d.ready)d.stopProof={containerId:after.Id,startedAt:after.State.StartedAt,finishedAt:after.State.FinishedAt,realmId:d.realmId,clientUUID:d.clientUUID,verifiedAt:new Date().toISOString()}
}
function verifiedStopped(d,c){
 const proof=d.stopProof
 return !c.State.Running&&proof&&proof.containerId===c.Id&&proof.startedAt===c.State.StartedAt&&proof.finishedAt===c.State.FinishedAt&&proof.realmId===d.realmId&&proof.clientUUID===d.clientUUID&&c.Config.Labels['starter.realm']===d.realmId&&c.Config.Labels['starter.client']===d.clientUUID&&c.Config.Labels['starter.dataset']===d.datasetId
}
export async function destroyDevIdP(d){return withCleanup(async()=>{
 const c=await inspectOwned(d.resource,{allowAbsent:true});if(!c)return
 if(d.ready&&!verifiedStopped(d,c)){if(c.State.Running)await verifyDevRealm(d);else await resumeIdP(d)}
 // Before discovery ever succeeded, the exact allocated exclusive container is the resource to retire.
 const log=await run('docker',['logs',d.resource.id],{combined:true});const file=d.logPath+'-'+uuid()+'.log';await fs.writeFile(file,log,{mode:0o600,flag:'wx'});(d.logEvidence||=[]).push({path:file,sha256:(await import('./core.mjs')).hash(log)})
 await removeOwned(d.resource)
})}
