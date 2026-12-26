import {platform,fixtureBytes} from './tests/release-fixture.mjs'
import {test} from 'node:test'
import assert from 'node:assert/strict'
import {randomUUID,createHash} from 'node:crypto'
import {compileDemo,parseDemoJSON,prepareDemo} from './runtime-env/tunnel-http-demo.mjs'
import {compileSharedDemo,validateSharedBinding,prepareSharedDemo} from './runtime-env/tunnel-http-demo-shared.mjs'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {tmpdir} from 'node:os'
import {execFileSync} from 'node:child_process'

const sha=x=>createHash('sha256').update(x).digest('hex')
const deployment='/tmp/owned-http-demo',output=deployment+'/shared'
const source={commit:'a'.repeat(40),sourceHash:'b'.repeat(64)}
const artifact={source,buildId:randomUUID(),artifactSHA256:'c'.repeat(64),manifest:{target:platform.target,files:{'tunnel-issues':'d'.repeat(64)}}}
const config={format:'starter-http-demo/v1',project:'starter-demo-shared',origins:{control:'https://control.demo.example',a:'https://a.demo.example',b:'https://b.demo.example',idp:'https://idp.demo.example'},ports:{control:38001,idp:38002},tunnelId:randomUUID(),credentialsFile:'/tmp/private-tunnel.json',oidcEgressProxy:'http://192.168.1.18:7890',agentTunnelProxy:'http://192.168.1.18:7890'}
const binding=()=>({format:'starter-http-demo-shared/v1',mode:'native',sites:{a:{siteId:randomUUID(),tenant:'alpha',subjects:{'real-sub-a':true}},b:{siteId:randomUUID(),tenant:'beta',subjects:{'real-sub-a':false}}},allowedIdpIPs:['104.18.1.1']})
const compile=(input=binding(),root=deployment)=>{
 const p=compileDemo(config,{artifact,uid:1000,gid:1000,output:root,releaseDirectory:join(root,'release')})
 return {base:p,...compileSharedDemo({input,baseOwner:p.owner,baseFiles:p.files,artifact,scriptSHA256:'e'.repeat(64),output:join(root,'shared')})}
}

test('binding uses real site identifiers and a closed explicit subject/role contract',()=>{
 const input=binding();assert.equal(validateSharedBinding(input),input)
 const dual=structuredClone(input);dual.allowedIdpIPs.push('2606:4700::1111');assert.doesNotThrow(()=>validateSharedBinding(dual))
 for(const mutate of [v=>v.seed=true,v=>v.sites.a.siteId='invent-a',v=>v.sites.b.siteId=v.sites.a.siteId,v=>v.sites.b.tenant=v.sites.a.tenant,v=>v.sites.a.subjects={},v=>v.sites.a.subjects.sub='admin',v=>v.sites.a.subjects={['中'.repeat(100)]:true},v=>v.sites.a.email='demo@example.com',v=>v.allowedIdpIPs=['127.0.0.1'],v=>v.allowedIdpIPs=['10.0.0.1'],v=>v.allowedIdpIPs=['169.254.169.254'],v=>v.allowedIdpIPs=['100.64.0.1'],v=>v.allowedIdpIPs=['224.0.0.1'],v=>v.allowedIdpIPs=['public.example'],v=>v.allowedIdpIPs=['::1'],v=>v.allowedIdpIPs=['fc00::1'],v=>v.allowedIdpIPs=['2001:db8::1'],v=>v.allowedIdpIPs.push(v.allowedIdpIPs[0])]){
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
 const entry=JSON.parse(files['entry-catalog.json']).entries[0],pins=JSON.parse(s['app-control'].environment.STARTER_SHARED_ENTRY_DIGESTS)
 const bootstrap=JSON.parse(base.files['config/site-bootstrap.json'])
 assert.deepEqual(bootstrap.entries.map(e=>e.publicHost),[new URL(config.origins.b).host])
 assert(!bootstrap.entries.some(e=>e.publicHost===entry.publicHost||e.id===entry.id))
 assert(s['ctl-control'].volumes.some(v=>v.target==='/config/site-bootstrap.json'&&v.read_only))
 assert.deepEqual(pins,{[entry.publicHost]:sha(JSON.stringify(entry))})
 assert.equal(entry.shared.build,artifact.manifest.files['tunnel-issues']);assert.equal(entry.shared.adapter,'example-shared-v1')
 for(const k of ['a','b']){
  const app=s['issues-'+k],oidc=JSON.parse(files['oidc-'+k+'.json']),client=JSON.parse(files['client-'+k+'.json']),route=entry.shared.routes.find(r=>r.siteId===input.sites[k].siteId)
  assert.deepEqual(app.entrypoint,['/release/tunnel-issues']);assert(!app.ports);assert(!app.depends_on)
  assert.equal(app.user,'1000:1000');assert.deepEqual(app.cap_drop,['ALL']);assert.equal(app.read_only,true)
  assert(!app.volumes.some(v=>/socket|pg-|credentials|state/.test(v.target)))
  assert.equal(app.environment.ISSUES_ORIGIN,config.origins.a);assert.equal(app.environment.SSL_CERT_FILE,'/release/ca-certificates.crt')
  assert.equal(oidc.callbackURL,config.origins.a+'/_starter/oidc/callback/'+input.sites[k].siteId)
  assert.equal(oidc.issuer,config.origins.idp+'/realms/'+base.owner.realm);assert.deepEqual(Object.keys(oidc).filter(key=>key!=='egressProxy').sort(),['allowedIPs','callbackURL','clientId','clientSecret','issuer','subjects'])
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
 assert(!base.files['compose.json'].includes('/release/tunnel-issues'));assert(!base.files['compose.json'].includes('STARTER_SHARED_ENTRY_DIGESTS'))
 assert(!Object.keys(files).some(k=>/\.crt|\.key|\.pem/.test(k)))
})

test('shared child retains the exact explicit operator admission envelope',()=>{
 const base=compileDemo({...config,gatewayAdmissionMilliseconds:5000},{artifact,uid:1000,gid:1000,output:deployment,releaseDirectory:deployment+'/release'})
 const child=compileSharedDemo({input:binding(),baseOwner:base.owner,baseFiles:base.files,artifact,scriptSHA256:'e'.repeat(64),output})
 assert.deepEqual(child.compose.services['app-control'].env_file,[join(deployment,'env/app-control.env')])
 assert(base.files['env/app-control.env'].includes('STARTER_GATEWAY_ADMISSION_MS=5000\n'))
})

test('real Compose consumer accepts binding without starting services or leaking secrets',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'demo-shared-compose-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const {files,base,compose}=compile(binding(),root),path=join(root,'shared','compose.json')
 await fs.mkdir(join(root,'shared'),{mode:0o700})
 await fs.mkdir(join(root,'env'),{mode:0o700})
 // Compose 2.38 checks env_file existence even with --no-env-resolution.
 const envFiles=new Set()
 for(const [file,bytes] of Object.entries(base.files)){
  if(!/^env\/[a-z0-9-]+\.env$/.test(file))continue
  const dest=join(root,file)
  await fs.writeFile(dest,bytes,{mode:0o600,flag:'wx'})
  envFiles.add(dest)
 }
 for(const service of Object.values(compose.services)){
  for(const file of service.env_file||[])assert.ok(envFiles.has(file),'Compose must use a generated private env file')
 }
 await fs.writeFile(path,files['compose.json'],{mode:0o600,flag:'wx'})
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

test('large native output is refused at its actual consumer byte limit',()=>{
 const input=binding();input.sites.a.subjects=Object.fromEntries(Array.from({length:64},(_,i)=>['s'.repeat(250)+i,true]))
 assert.doesNotThrow(()=>validateSharedBinding(input));assert.throws(()=>compile(input))
})

test('next binding keeps the reviewed entry and base state without overwriting the old child',()=>{
 const input=binding();input.entryId=randomUUID()
 const base=compileDemo(config,{artifact,uid:1000,gid:1000,output:deployment,releaseDirectory:deployment+'/release'})
 const options={input,baseOwner:base.owner,baseFiles:base.files,artifact,scriptSHA256:'e'.repeat(64)}
 const first=compileSharedDemo({...options,output}),next=compileSharedDemo({...options,output:deployment+'/shared-next'})
 assert.equal(first.owner.entryId,input.entryId);assert.equal(next.owner.entryId,input.entryId)
 assert.equal(first.files['entry-catalog.json'],next.files['entry-catalog.json'])
 assert.equal(first.compose.services['pg-control'].volumes[1].source,next.compose.services['pg-control'].volumes[1].source)
 for(const child of ['/shared/../other','/other','/shared/.','/shared/sub','/shared-$bad'])assert.throws(()=>compileSharedDemo({...options,output:deployment+child}))
})

async function syntheticRelease(root){
 const dir=join(root,'release');await fs.mkdir(dir)
 const paths=['server/cmd/starterd/config.go','scripts/runtime-env/tunnel-http-demo-shared.mjs','examples/tunnel-issues/oidc_transport.go','examples/tunnel-issues/oidc_proxy.go']
 const files=await Promise.all(paths.map(async path=>{const raw=await fs.readFile(path);return {path,sha256:sha(raw),mode:0o644,size:raw.length}}))
 const source={format:'starter-source/v1',commit:'a'.repeat(40),dirty:false,sourceDateEpoch:1,files,sourceHash:sha(JSON.stringify(files))}
 const raw={'source.json':JSON.stringify(source),'starterd':'synthetic binary','starterctl':'synthetic binary','starteredge':'synthetic binary','tunnel-issues':'synthetic binary','assets.json':'{}','runtime-grants.sql':'sql','ca-certificates.crt':'synthetic public roots','starteredge-artifact.json':'{}','e2e-fixture.py':'fixture','starter_fixture.py':'fixture'}
 for(const name of Object.keys(raw))raw[name]=fixtureBytes(name,raw[name])
 const manifest={format:'starter-release/v1',...platform,revision:source.commit,buildId:randomUUID(),sourceHash:source.sourceHash,sourceDateEpoch:1,files:{},sharedExample:{scriptSHA256:sha(await fs.readFile('server/internal/starter/tunnel/issues.js'))}}
 for(const [name,value]of Object.entries(raw)){await fs.writeFile(join(dir,name),value);manifest.files[name]=sha(value)}
 await fs.writeFile(join(dir,'manifest.json'),JSON.stringify(manifest));return join(dir,'manifest.json')
}

test('actual preparer and CLI preserve base bytes, private output and fail before writes on owner drift',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'shared-private-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const artifactFile=await syntheticRelease(root),base=join(root,'demo'),configFile=join(root,'input.json')
 const input={...config,oidcEgressProxy:'',agentTunnelProxy:''}
 await fs.writeFile(configFile,JSON.stringify(input),{mode:0o600});await prepareDemo({configFile,artifactFile,output:base})
 const owner=JSON.parse(await fs.readFile(join(base,'owner.json'),'utf8')),before=await fs.readFile(join(base,'owner.json'))
 const bindingFile=join(root,'binding.json');await fs.writeFile(bindingFile,JSON.stringify(binding()),{mode:0o600})
 const result=await prepareSharedDemo({deployment:base,inputFile:bindingFile,output:join(base,'shared')})
 assert.equal(result.status,'prepared-not-started');assert.equal(result.publicCutover,false)
 const shared=JSON.parse(await fs.readFile(join(base,'shared/owner.json'),'utf8'))
 assert.equal(shared.baseOwnerSHA256,sha(before))
 for(const [name,pin]of Object.entries(shared.files)){const path=join(base,'shared',name);assert.equal(sha(await fs.readFile(path)),pin);assert.equal((await fs.stat(path)).mode&0o777,0o600)}
 for(const [name,pin]of Object.entries(owner.files))assert.equal(sha(await fs.readFile(join(base,name))),pin)
 assert.deepEqual(await fs.readFile(join(base,'owner.json')),before)
 await assert.rejects(prepareSharedDemo({deployment:base,inputFile:bindingFile,output:join(base,'shared')}))
 const cli=JSON.parse(execFileSync(process.execPath,[join(process.cwd(),'scripts/prepare-tunnel-http-demo.mjs'),'--deployment',base,'--shared',bindingFile,'--out',join(base,'shared-next')]).toString())
 assert.equal(cli.status,'prepared-not-started');assert.equal(cli.buildId,result.buildId)
 const large=binding();large.sites.a.subjects=Object.fromEntries(Array.from({length:64},(_,i)=>['s'.repeat(250)+i,true]))
 await fs.writeFile(bindingFile,JSON.stringify(large),{mode:0o600})
 await assert.rejects(prepareSharedDemo({deployment:base,inputFile:bindingFile,output:join(base,'shared-large')}))
 await assert.rejects(fs.stat(join(base,'shared-large')),{code:'ENOENT'})
 await fs.writeFile(bindingFile,JSON.stringify(binding()),{mode:0o600})
 await fs.symlink(bindingFile,join(root,'input-link.json'))
 await assert.rejects(prepareSharedDemo({deployment:base,inputFile:join(root,'input-link.json'),output:join(base,'shared-link')}))
 await assert.rejects(fs.stat(join(base,'shared-link')),{code:'ENOENT'})
 await fs.appendFile(join(base,'config/entry-catalog.json'),' ')
 await assert.rejects(prepareSharedDemo({deployment:base,inputFile:bindingFile,output:join(base,'shared-drift')}))
 await assert.rejects(fs.stat(join(base,'shared-drift')),{code:'ENOENT'})
})

test('shared demo refuses an edited or foreign image before inheriting the base services',()=>{
 const {base,compose}=compile()
 for(const service of Object.values(compose.services))assert.equal(service.platform,platform.target)
 for(const edit of [s=>{delete s.platform},s=>{s.platform='linux/386'},s=>{s.image='postgres:latest'}]){
  const altered=structuredClone(base.compose)
  edit(altered.services['agent-a'])
  const baseFiles={...base.files,'compose.json':JSON.stringify(altered)}
  assert.throws(()=>compileSharedDemo({input:binding(),baseOwner:base.owner,baseFiles,artifact,scriptSHA256:'e'.repeat(64),output}),/native pinned service image/)
 }
})
