// The owner imports an empty, single-client realm before any application runs.
// No user credentials, administrator endpoint or published port.
import {join} from 'node:path'
import * as fs from 'node:fs/promises'
import {X509Certificate} from 'node:crypto'
import {setTimeout as wait} from 'node:timers/promises'
import {fail,hash,run,write} from './core.mjs'
import {fixtureContainerUser} from './tunnel-identity.mjs'
import {fixtureImageSource,verifyFixtureImage} from './tunnel-images.mjs'

export async function isolatedKeycloak(resources,network,operator){
 const hostname='idp.example.test',dir=join(operator,'keycloak')
 await fs.mkdir(dir,{mode:0o700})
 const image=await verifyFixtureImage(fixtureImageSource,'keycloak')
 resources.d.tunnel.images.keycloak=image
 const openssl=(...args)=>run('openssl',args,{cwd:operator,signal:AbortSignal.timeout(10000)})
 await openssl('req','-x509','-newkey','ec','-pkeyopt','ec_paramgen_curve:P-256','-nodes','-subj','/CN=Isolated Realm Root','-days','1','-addext','basicConstraints=critical,CA:TRUE','-keyout','ca.key','-out','ca.crt')
 await openssl('req','-new','-newkey','ec','-pkeyopt','ec_paramgen_curve:P-256','-nodes','-subj','/CN='+hostname,'-addext','subjectAltName=DNS:'+hostname,'-keyout','keycloak/server.key','-out','server.csr')
 await openssl('x509','-req','-in','server.csr','-CA','ca.crt','-CAkey','ca.key','-set_serial','2','-days','1','-copy_extensions','copy','-out','keycloak/server.crt')
 const root=new X509Certificate(await fs.readFile(join(operator,'ca.crt'))).raw.toString('base64')
 const {Secret}=JSON.parse(await fs.readFile(join(operator,'idp')))
 const origin='https://control.example.test'
 const [client]=JSON.parse(await fs.readFile(join(fixtureImageSource,'server/internal/starter/e2e/keycloak/clients.json')))
 Object.assign(client,{clientId:'isolation-control',secret:Secret,implicitFlowEnabled:false,serviceAccountsEnabled:false,webOrigins:[origin],redirectUris:[origin+'/api/starter/auth/oidc/ab912d33-5c4a-4e49-a481-aea57085820b/callback'],attributes:{...(client.attributes||{}),'post.logout.redirect.uris':origin+'/api/starter/auth/logout/callback'}})
 client.protocolMappers[0].config['included.client.audience']=client.clientId
 await write(join(dir,'business-realm.json'),{realm:'business',enabled:true,sslRequired:'all',loginTheme:'keycloak.v2',registrationAllowed:false,clients:[client]})
 const files=['server.key','server.crt','business-realm.json'],dest=['/fixture/server.key','/fixture/server.crt','/opt/keycloak/data/import/business-realm.json']
 const paths=files.map(f=>join(dir,f))
 const digests=await Promise.all(paths.map(async path=>hash(await fs.readFile(path))))
 const bindings=paths.map((path,i)=>({type:'bind',source:path,target:dest[i],rw:false}))
 const original=resources.materials
 resources.materials={...original,
  plan:async()=>({plan:{component:'idp',bindings},args:paths.flatMap((path,i)=>['--mount','type=bind,source='+path+',target='+dest[i]+',readonly'])}),
  boundary:{async assert(key,c){
   if(key!=='idp'||c.State.Running||c.HostConfig.PublishAllPorts||Object.keys(c.HostConfig.PortBindings||{}).length||c.Mounts.length!==3||c.Config.Env.some(e=>/^(http|https|all)_proxy=.+/i.test(e)))fail('unexpected KC boundary')
   for(const [i,path] of paths.entries()){
    const mount=c.Mounts.find(m=>m.Destination===dest[i])
    if(mount?.Type!=='bind'||mount.RW||mount.Source!==path||await fs.realpath(path)!==path||hash(await fs.readFile(path))!==digests[i])fail('unexpected KC material')
   }
   return {key,status:'verified'}
  }}
 }
 let ref
 try{
  ref=await resources.container('idp',{network,offset:2,image:image.reference,
   args:['--user',fixtureContainerUser('idp',resources.owner),'--cap-drop=ALL','--security-opt=no-new-privileges','--pids-limit=512','--memory=1g','--cpus=2'],
   command:['start','--import-realm','--hostname=https://'+hostname+':8443','--http-enabled=false','--http-host=0.0.0.0','--https-port=8443','--https-certificate-file=/fixture/server.crt','--https-certificate-key-file=/fixture/server.key']})
 }finally{resources.materials=original}
 // This is only readiness. The separate Agent socket and discovery checks
 // must both verify the current peer with the allocation-specific root.
 const deadline=Date.now()+90000
 while(Date.now()<deadline){
  if(!(await resources.inspectContainer(ref)).State.Running)fail('KC exited')
  const log=await run('docker',['logs','--tail','80',ref.id],{combined:true})
  if(log.includes('Listening on: https://')&&log.includes('Keycloak 26.8.3'))return {ref,root}
  await wait(500)
 }
 fail('KC readiness')
}
