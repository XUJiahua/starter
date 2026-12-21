import {test} from 'node:test'
import assert from 'node:assert/strict'
import {randomUUID,createHash} from 'node:crypto'
import {compileDemo,parseDemoJSON} from './runtime-env/tunnel-http-demo.mjs'
import {compileSharedDemo,validateSharedBinding,prepareSharedDemo} from './runtime-env/tunnel-http-demo-shared.mjs'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {tmpdir} from 'node:os'
import {execFileSync} from 'node:child_process'

const sha=x=>createHash('sha256').update(x).digest('hex')
const deployment='/tmp/owned-http-demo',output=deployment+'/shared'
const source={commit:'a'.repeat(40),sourceHash:'b'.repeat(64)}
const artifact={source,buildId:randomUUID(),artifactSHA256:'c'.repeat(64),manifest:{files:{'tunnel-issues':'d'.repeat(64)}}}
const config={format:'starter-http-demo/v1',project:'starter-demo-shared',origins:{control:'https://control.demo.example',a:'https://a.demo.example',b:'https://b.demo.example',idp:'https://idp.demo.example'},ports:{control:38001,idp:38002},tunnelId:randomUUID(),credentialsFile:'/tmp/private-tunnel.json',oidcEgressProxy:'http://192.168.1.18:7890',agentTunnelProxy:'http://192.168.1.18:7890'}
const binding=()=>({format:'starter-http-demo-shared/v1',mode:'native',sites:{a:{siteId:randomUUID(),tenant:'alpha',subjects:{'real-sub-a':true}},b:{siteId:randomUUID(),tenant:'beta',subjects:{'real-sub-a':false}}},allowedIdpIPs:['104.18.1.1']})
const compile=(input=binding())=>{const p=compileDemo(config,{artifact,uid:1000,gid:1000,output:deployment,releaseDirectory:deployment+'/release'});return {base:p,...compileSharedDemo({input,baseOwner:p.owner,baseFiles:p.files,artifact,scriptSHA256:'e'.repeat(64),output})}}

test('binding uses real site identifiers and a closed explicit subject/role contract',()=>{
 const input=binding();assert.equal(validateSharedBinding(input),input)
 const dual=structuredClone(input);dual.allowedIdpIPs.push('2606:4700::1111');assert.doesNotThrow(()=>validateSharedBinding(dual))
 for(const mutate of [v=>v.seed=true,v=>v.sites.a.siteId='invent-a',v=>v.sites.b.siteId=v.sites.a.siteId,v=>v.sites.b.tenant=v.sites.a.tenant,v=>v.sites.a.subjects={},v=>v.sites.a.subjects.sub='admin',v=>v.sites.a.email='demo@example.com',v=>v.allowedIdpIPs=['127.0.0.1'],v=>v.allowedIdpIPs=['10.0.0.1'],v=>v.allowedIdpIPs=['169.254.169.254'],v=>v.allowedIdpIPs=['100.64.0.1'],v=>v.allowedIdpIPs=['224.0.0.1'],v=>v.allowedIdpIPs=['public.example'],v=>v.allowedIdpIPs=['::1'],v=>v.allowedIdpIPs=['fc00::1'],v=>v.allowedIdpIPs=['2001:db8::1'],v=>v.allowedIdpIPs.push(v.allowedIdpIPs[0])]){
  const bad=structuredClone(input);mutate(bad);assert.throws(()=>validateSharedBinding(bad))
 }
 assert.throws(()=>parseDemoJSON('{"sites":{"a":{},"\\u0061":{}}}'))
})

test('formal shared deployment is seven services, no target PG, and exact origin/client/catalog/ACL binding',()=>{
 const input=binding(),{compose,files,owner,base}=compile(input),s=compose.services
 const active=Object.entries(s).filter(([,v])=>!v.profiles).map(([k])=>k).sort()
 assert.deepEqual(active,['app-control','idp','issues-a','issues-b','pg-control'])
 assert.deepEqual(Object.keys(s).filter(k=>k.startsWith('agent-')),['agent-a','agent-b'])
 for(const name of ['app-a','pg-a','app-b','pg-b','ctl-a','install-b'])assert(!s[name])
 assert.equal(compose.name,config.project);assert.equal(owner.sharedOrigin,config.origins.a)
 const entry=JSON.parse(files['entry-catalog.json']).entries[0],tunnel=JSON.parse(files['tunnel.json'])
 assert.equal(tunnel.sharedEntryDigests[entry.publicHost],sha(JSON.stringify(entry)))
 assert.equal(entry.shared.build,artifact.manifest.files['tunnel-issues']);assert.equal(entry.shared.adapter,'example-shared-v1')
 for(const k of ['a','b']){
  const app=s['issues-'+k],oidc=JSON.parse(files['oidc-'+k+'.json']),client=JSON.parse(files['client-'+k+'.json']),route=entry.shared.routes.find(r=>r.siteId===input.sites[k].siteId)
  assert.deepEqual(app.entrypoint,['/release/tunnel-issues']);assert(!app.ports);assert(!app.depends_on)
  assert.equal(app.user,'1000:1000');assert.deepEqual(app.cap_drop,['ALL']);assert.equal(app.read_only,true)
  assert(!app.volumes.some(v=>/socket|pg-|credentials|state/.test(v.target)))
  assert.equal(app.environment.ISSUES_ORIGIN,config.origins.a);assert.equal(app.environment.SSL_CERT_FILE,'/release/ca-certificates.crt')
  assert.equal(oidc.callbackURL,config.origins.a+'/_starter/oidc/callback/'+input.sites[k].siteId)
  assert.equal(oidc.issuer,config.origins.idp+'/realms/'+base.owner.realm);assert(!oidc.caFile)
  assert.equal(oidc.egressProxy,config.oidcEgressProxy);assert.deepEqual(oidc.subjects,input.sites[k].subjects)
  assert.deepEqual(client.redirectUris,[oidc.callbackURL]);assert.equal(client.publicClient,false);assert.equal(client.directAccessGrantsEnabled,false)
  assert.equal(client.attributes['pkce.code.challenge.method'],'S256');assert.equal(client.clientId,route.oidcClientId)
  const edge=JSON.parse(files['edge-'+k+'.json']);assert.equal(edge.tunnelProxy,config.agentTunnelProxy)
  assert.deepEqual(edge.rules,[{cidr:compose.networks['site-'+k].ipam.config[0].subnet,host:'issues-'+k+'.internal',ports:[8082]}])
  assert.equal(route.targetURL,'http://issues-'+k+'.internal:8082')
 }
 assert.notEqual(JSON.parse(files['oidc-a.json']).clientSecret,JSON.parse(files['oidc-b.json']).clientSecret)
 for(const service of Object.values(s))for(const v of service.volumes||[])assert(v.source.startsWith('/'))
 // The prepared base remains an immutable bootstrap/rollback description.
 assert(!base.files['compose.json'].includes('/release/tunnel-issues'));assert(!base.files['config/tunnel.json'].includes('sharedEntryDigests'))
 assert(!Object.keys(files).some(k=>/\.crt|\.key|\.pem/.test(k)))
})

test('real Compose consumer accepts binding without starting services or leaking secrets',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'demo-shared-compose-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const {files}=compile(),path=join(root,'compose.json');await fs.writeFile(path,files['compose.json'],{mode:0o600})
 // --no-env-resolution checks the actual Compose schema while leaving private
 // env files unexpanded. No Docker connection or runtime mutation is performed.
 execFileSync('docker',['compose','-f',path,'config','--no-env-resolution','--quiet'],{stdio:['ignore','pipe','pipe']})
})

test('binding refuses an unowned base before creating output',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'demo-shared-owner-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 await fs.chmod(root,0o700);await fs.writeFile(join(root,'owner.json'),'{}',{mode:0o600})
 await assert.rejects(prepareSharedDemo({deployment:root,inputFile:join(root,'input.json'),output:join(root,'shared')}))
 await assert.rejects(fs.stat(join(root,'shared')),{code:'ENOENT'})
})

 test('local mode is explicit and never mixes native credentials or callbacks',()=>{
 const input=binding();input.mode='local';delete input.allowedIdpIPs
 for(const s of Object.values(input.sites))delete s.subjects
 const {compose,files,owner}=compile(input)
 assert.equal(owner.mode,'local');assert(!files['oidc-a.json']);assert(!files['client-a.json'])
 const app=compose.services['issues-a'];assert(!app.environment.ISSUES_OIDC_CONFIG)
 assert(app.environment.ISSUES_WRITER.length>=20);assert.notEqual(app.environment.ISSUES_WRITER,app.environment.ISSUES_READER)
 const profile=JSON.parse(files['entry-catalog.json']).entries[0].shared
 assert(!profile.oidcIssuer);assert(profile.routes.every(r=>!r.oidcClientId))
 input.sites.a.subjects={person:true};assert.throws(()=>validateSharedBinding(input))
 })
