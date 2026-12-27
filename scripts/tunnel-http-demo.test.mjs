import {platform,fixtureBytes} from './tests/release-fixture.mjs'
import {test} from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {tmpdir} from 'node:os'
import {join,resolve} from 'node:path'
import {createHash,randomUUID} from 'node:crypto'
import {execFileSync,spawn} from 'node:child_process'
import {createServer} from 'node:http'
import {demoFormat,demoSocket,validateDemoConfig,parseDemoConfig,compileDemo,prepareDemo,demoDSN} from './runtime-env/tunnel-http-demo.mjs'

const hash=b=>createHash('sha256').update(b).digest('hex')
const configuration=()=>({format:demoFormat,project:'starter-demo-test',origins:{control:'https://control.demo.example',a:'https://a.demo.example',b:'https://b.demo.example',idp:'https://idp.demo.example'},ports:{control:38901,idp:38902},tunnelId:'11111111-2222-4333-8444-555555555555',credentialsFile:'/private/dedicated.json'})
const artifact={manifest:{target:platform.target},source:{commit:'a'.repeat(40),sourceHash:'b'.repeat(64)},buildId:randomUUID(),artifactSHA256:'c'.repeat(64)}
const options={uid:1000,gid:1000,output:'/tmp/new-owned-demo',releaseDirectory:'/tmp/verified-release',artifact}
const getPlan=(c=configuration())=>compileDemo(c,options)

test('Agent WSS proxy is explicit and separate from OIDC and local target policy',()=>{
 const c={...configuration(),agentTunnelProxy:'http://192.168.1.18:7890'}
 const plan=getPlan(c)
 for(const k of ['a','b']){
  const edge=JSON.parse(plan.files['config/edge-'+k+'.json'])
  assert.equal(edge.tunnelProxy,c.agentTunnelProxy)
  assert.deepEqual(edge.rules,JSON.parse(getPlan().files['config/edge-'+k+'.json']).rules)
 }
 assert(!('egressProxy' in JSON.parse(plan.files['config/oidc.json']).ssrf))
 assert(!('tunnelProxy' in JSON.parse(getPlan().files['config/edge-a.json'])))
 for(const value of ['http://public.example:7890','http://8.8.8.8:7890','http://u:secret@127.0.0.1:7890','http://127.0.0.1:7890/','http://127.0.0.1:07890',null,7])assert.throws(()=>getPlan({...c,agentTunnelProxy:value}))
})

test('demo config has a closed canonical HTTPS and loopback contract',()=>{
 const c=configuration(),v=validateDemoConfig(c)
 assert.equal(v.idpGateway,'10.245.248.1');assert.equal(v.idpAddress,'10.245.248.2')
 const standard=JSON.parse(getPlan(c).files['config/oidc.json'])
 assert.deepEqual(standard.ssrf,{allowedHttpsPorts:[443]})
 const alternate=structuredClone(c);alternate.origins.idp+=':8443'
 assert.deepEqual(JSON.parse(getPlan(alternate).files['config/oidc.json']).ssrf,{allowedHttpsPorts:[8443]})
 for(const mutate of [
  v=>v.format='other',v=>v.project='shared',v=>v.project='starter-demo-$(id)',v=>v.noTLSVerify=true,
  v=>v.origins.a=v.origins.control,v=>v.origins.a='http://a.demo.example',v=>v.origins.a='https://a.demo.example/',
  v=>v.origins.a='https://a.demo.example/path',v=>v.origins.a='https://a.demo.example?state=secret',v=>v.origins.a='https://user:secret@a.demo.example',
  v=>v.origins.a='https://127.0.0.1',v=>v.origins.a='https://a.internal',v=>v.origins.idp='https://idp.demo.example:8080',
  v=>delete v.origins.b,v=>v.origins.extra='https://x.example',v=>v.ports.control=80,v=>v.ports.control='38901',
  v=>v.ports.idp=v.ports.control,v=>v.ports.bind='0.0.0.0',v=>v.tunnelId='other',v=>v.credentialsFile='relative.json',
  v=>v.credentialsFile='/private/../other.json',v=>v.credentialsFile='/private/${SECRET}.json',
  v=>v.idpIngressSubnet='0.0.0.0/0',v=>v.idpIngressSubnet='10.245.248.8/29',v=>v.idpIngressSubnet='10.245.248.00/29'
 ]){const bad=structuredClone(c);mutate(bad);assert.throws(()=>validateDemoConfig(bad))}
 assert.doesNotThrow(()=>getPlan({...c,idpIngressSubnet:'10.240.210.224/29'}))
})

test('JSON rejects duplicated escaped/nested fields and oversized input',()=>{
 const raw=JSON.stringify(configuration())
 assert.deepEqual(parseDemoConfig(raw),configuration())
 for(const r of [raw.replace('"format":','"format":"other","format":'),raw.replace('"control":','"contr\\u006fl":"https://bad.example","control":'),raw.replace('"ports":','"ports":{},"ports":'),raw+'{}',raw.slice(0,-1),JSON.stringify({oversized:'x'.repeat(65536)})])assert.throws(()=>parseDemoConfig(r))
})

test('private operator curl recipe keeps credential canaries off environment proxies',async t=>{
 let proxyCalls=0,targetCalls=0
 const target=createServer((req,res)=>{targetCalls++;req.resume();req.on('end',()=>res.end('target'))})
 const proxy=createServer((req,res)=>{proxyCalls++;req.resume();req.on('end',()=>res.end('proxy'))})
 await Promise.all([target,proxy].map(s=>new Promise(r=>s.listen(0,'127.0.0.1',r))))
 t.after(()=>Promise.all([target,proxy].map(s=>new Promise(r=>s.close(r)))))
 const proxyURL='http://127.0.0.1:'+proxy.address().port,url='http://127.0.0.1:'+target.address().port
 const execute=noProxy=>new Promise((yes,no)=>{
  const child=spawn('curl',['-q','--noproxy',noProxy,'--silent','--show-error','--fail-with-body','--data-binary','@-',url],{env:{...process.env,http_proxy:proxyURL,HTTP_PROXY:proxyURL,ALL_PROXY:proxyURL,all_proxy:proxyURL,NO_PROXY:'',no_proxy:''},stdio:['pipe','pipe','pipe']})
  child.on('error',no);child.stdout.resume();child.stderr.resume();child.on('close',code=>code===0?yes():no(new Error('local curl consumer failed')))
  child.stdin.end('SYNTHETIC_OPERATOR_SECRET_CANARY')
 })
 await execute('');assert.equal(proxyCalls,1);assert.equal(targetCalls,0)
 await execute('*');assert.equal(proxyCalls,1);assert.equal(targetCalls,1)
 const guide=await fs.readFile('docs/starter/tunnel-http-demo.md','utf8')
 for(const line of guide.split('\n').filter(s=>s.startsWith('curl ')))assert(line.startsWith("curl -q --noproxy '*'"))
})

test('runtime transports are local sockets, system-root WSS and exact HTTP target ACLs',()=>{
 const {compose,files,owner}=getPlan(),s=compose.services
 for(const service of Object.values(s))assert.equal(service.platform,platform.target)
 assert.throws(()=>compileDemo(configuration(),{...options,artifact:{...artifact,manifest:{target:'linux/386'}}}),/native demo release/)
 assert.equal(owner.transport,'cloudflare-edge-http-origin');assert.equal(owner.runtimeState,'not-started')
 for(const k of ['control','a','b']){
  const pg=s['pg-'+k],app=s['app-'+k],e=files['env/app-'+k+'.env']
  assert.equal(pg.network_mode,'none');assert(!pg.ports);assert(pg.command.includes('listen_addresses='))
  assert(pg.command.includes('unix_socket_permissions=0770'))
  assert.match(files['env/pg-'+k+'.env'],/auth-local=scram-sha-256/)
  const dsn=e.split('\n').find(v=>v.startsWith('STARTER_DATABASE_DSN=')).slice('STARTER_DATABASE_DSN='.length),u=new URL(dsn.replace('@/','@parse-only.invalid/'))
  assert.match(dsn,/@\/business\?/);assert.equal(u.searchParams.get('host'),demoSocket);assert.equal(u.searchParams.get('sslmode'),'disable')
  assert.equal(u.username,'app');assert.equal(app.user,'1000:1000')
  assert(!e.includes('LOOPBACK_TEST'));assert(!e.includes('SSL_CERT_FILE=/fixture/'))
  assert(!app.volumes.some(v=>/install|roles|keycloak|enrollments/.test(v.source)))
  const ownSocket=app.volumes.filter(v=>v.target===demoSocket)
  assert.equal(ownSocket.length,1);assert.equal(ownSocket[0].source,'./state/socket-'+k)
  for(const type of ['app','ctl','install'])assert(s[type+'-'+k].tmpfs.some(v=>v.startsWith('/var/lib/postgresql/data:')))
  assert(!app.entrypoint.join(' ').includes('starterctl'));assert.equal(app.depends_on['pg-'+k].condition,'service_healthy')
 }
 for(const k of ['a','b']){
  const edge=JSON.parse(files['config/edge-'+k+'.json'])
  // No Starter CA option: the Agent trusts the release CA bundle only through the OS mechanism.
  assert.deepEqual(Object.keys(edge).filter(key=>key!=='tunnelProxy').sort(),['controlURL','credentialFile','rules']);assert.equal(edge.controlURL,configuration().origins.control)
  for(const name of ['agent-'+k,'register-'+k]){
   assert.equal(s[name].environment.SSL_CERT_FILE,'/release/ca-certificates.crt')
   assert(s[name].volumes.some(v=>v.target==='/release'&&v.read_only===true))
  }
  assert.equal(edge.rules[0].cidr,compose.networks['site-'+k].ipam.config[0].subnet)
  assert.deepEqual(edge.rules[0].ports,[8080]);assert.equal(edge.rules[0].host,'app-'+k+'.internal')
  assert(!s['agent-'+k].ports);assert.deepEqual(s['agent-'+k].profiles,['agents'])
  assert(!s['agent-'+k].volumes.some(v=>/socket|pg-|idp|credentials/.test(v.source)))
  assert.equal(s['register-'+k].tty,true)
  assert.equal(s['register-'+k].stdin_open,true)
  assert.equal(s['register-'+k].command.at(-2),'-control-origin')
  assert.equal(s['register-'+k].command.at(-3),s['agent-'+k].command.at(-1))
  assert(!s['register-'+k].volumes.some(v=>v.target==='/enrollments'))
 }
 assert(!Object.keys(files).some(v=>/\.(?:crt|key|pem)$/.test(v)))
 assert(!Object.keys(s).some(v=>v.includes('edge-tls')||v==='front'))
 assert.deepEqual(s['app-control'].entrypoint,['/starterd'])
 assert(s['app-control'].volumes.some(v=>v.read_only&&v.target==='/starterd'))
 assert.deepEqual(s['app-control'].volumes.filter(v=>v.target.startsWith('/usr/share/starter/agent')).map(v=>({target:v.target,readonly:v.read_only})),[{target:'/usr/share/starter/agent/starteredge',readonly:true},{target:'/usr/share/starter/agent/starteredge-artifact.json',readonly:true}])
 for(const value of Object.values(s))for(const port of value.ports||[])assert.equal(port.host_ip,'127.0.0.1')
})

test('Keycloak uses exact public issuer and isolated gateway trust; ingress exposes only realm/resources',()=>{
 const {compose,files}=getPlan(),idp=compose.services.idp,realm=JSON.parse(files['keycloak-import/realm.json']),cf=JSON.parse(files['cloudflared.json'])
 assert(idp.command.includes('--hostname='+configuration().origins.idp))
 assert.equal(idp.user,'1000:0');assert.deepEqual(idp.cap_drop,['ALL']);assert(idp.security_opt.includes('no-new-privileges:true'))
 const otherUID=compileDemo(configuration(),{...options,uid:1001,gid:1001}).compose.services
 assert.equal(otherUID.idp.user,'1001:0');assert.equal(otherUID['app-control'].user,'1001:1001')
 assert(idp.command.includes('--proxy-trusted-addresses=10.245.248.1/32'))
 assert.equal(compose.networks['idp-ingress'].internal,false)
 assert.equal(idp.ports[0].host_ip,'127.0.0.1')
 for(const [name,s]of Object.entries(compose.services))if(name!=='idp')assert(!Object.keys(s.networks||{}).includes('idp-ingress'))
 assert(!Object.keys(compose.services['app-a'].networks).includes('idp-ingress'))
 for(const c of realm.clients){
  assert.deepEqual(c.redirectUris,[]);assert.equal(c.attributes['pkce.code.challenge.method'],'S256')
  assert.equal(c.attributes['post.logout.redirect.uris'],'');assert.equal(c.directAccessGrantsEnabled,false)
  assert.equal(c.serviceAccountsEnabled,false);assert.equal(c.protocolMappers[0].config['introspection.token.claim'],'true')
 }
 const rules=cf.ingress.filter(r=>r.hostname==='idp.demo.example'),route=path=>rules.find(r=>!r.path||new RegExp(r.path).test(path))
 for(const path of ['/admin','/admin/x','/realms/master','/realms/other/.well-known/openid-configuration','/metrics','/health','/',
  '/resources/../admin','/resources/%2e%2e/admin','/resources/%252e%252e/admin','/realms/'+realm.realm+'/../../admin','/realms/'+realm.realm+'/%2e%2e/master'])assert.equal(route(path).service,'http_status:403')
 for(const path of ['/realms/'+realm.realm+'/.well-known/openid-configuration','/realms/'+realm.realm+'/protocol/openid-connect/token','/resources/style.css'])assert.equal(route(path).service,'http://127.0.0.1:38902')
 assert.equal(cf.ingress.at(-1).service,'http_status:404')
 assert(!JSON.stringify(cf).includes('noTLSVerify'))
})

test('private credentials have separate per-owner resources and finite stdout can exclude them',()=>{
 const {files}=getPlan(),c=JSON.parse(files['credentials.json']),secrets=[]
 for(const value of Object.values(c.applications))secrets.push(value.temporaryPassword)
 for(const value of Object.values(c.clients))secrets.push(value.secret)
 secrets.push(c.idp.password,c.idp.adminPassword)
 assert.equal(new Set(secrets).size,secrets.length)
 for(const [k,v]of Object.entries(c.clients))for(const other of ['control','a','b'].filter(x=>x!==k))assert(!files['env/app-'+other+'.env'].includes(v.secret))
 assert(!JSON.stringify(JSON.parse(files['owner.json'])).includes(c.idp.password))
 assert.equal(new URLSearchParams(demoDSN('app','a'.repeat(64)).split('?')[1]).get('host'),demoSocket)
 assert.throws(()=>compileDemo(configuration(),{...options,uid:0}));assert.throws(()=>compileDemo(configuration(),{...options,releaseDirectory:'/tmp/${ESCAPE}'}))
})

async function release(root){
 const dir=join(root,'release');await fs.mkdir(dir)
 const runtime='server/cmd/starterd/config.go',bytes=await fs.readFile(runtime)
 const source={format:'starter-source/v1',commit:'a'.repeat(40),dirty:false,sourceDateEpoch:1,files:[{path:runtime,sha256:hash(bytes),mode:0o644,size:bytes.length}]};source.sourceHash=hash(JSON.stringify(source.files))
 const raw={'source.json':JSON.stringify(source),'starterd':'binary','starterctl':'binary','starteredge':'binary','assets.json':'{}','runtime-grants.sql':'sql','ca-certificates.crt':'public root bundle','starteredge-artifact.json':'{}','e2e-fixture.py':'fixture','starter_fixture.py':'fixture'}
 for(const name of Object.keys(raw))raw[name]=fixtureBytes(name,raw[name])
 const manifest={format:'starter-release/v1',...platform,revision:source.commit,buildId:randomUUID(),sourceHash:source.sourceHash,sourceDateEpoch:1,files:{},modes:{}}
 for(const [name,bytes]of Object.entries(raw)){const mode=['starterd','starterctl','starteredge'].includes(name)?0o755:0o644;await fs.writeFile(join(dir,name),bytes);await fs.chmod(join(dir,name),mode);manifest.files[name]=hash(bytes);manifest.modes[name]=mode}
 await fs.writeFile(join(dir,'manifest.json'),JSON.stringify(manifest));return join(dir,'manifest.json')
}

test('fresh prepare validates actual files, writes private modes and refuses overwrite/symlink/tampered release',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'demo-consumer-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const artifactFile=await release(root),configFile=join(root,'input.json'),output=join(root,'new-demo')
 await fs.writeFile(configFile,JSON.stringify(configuration()),{mode:0o600})
 const result=await prepareDemo({configFile,artifactFile,output})
 assert.equal(result.status,'prepared-not-started');assert.equal(result.publicCutover,false)
 const owner=JSON.parse(await fs.readFile(join(output,'owner.json'),'utf8'))
 assert.equal(owner.releaseDirectory,join(output,'release'));assert.equal(owner.sourceReleaseDirectory,join(root,'release'))
 assert.deepEqual(await fs.readFile(join(output,'release/starterd')),fixtureBytes('starterd','binary'))
 assert.equal((await fs.stat(output)).mode&0o777,0o700)
 for(const [name,expected]of Object.entries(owner.files)){
  assert.equal(hash(await fs.readFile(join(output,name))),expected)
  assert.equal((await fs.stat(join(output,name))).mode&0o777,0o600)
 }
 const before=await fs.readFile(join(output,'credentials.json'));await assert.rejects(prepareDemo({configFile,artifactFile,output}));assert.deepEqual(await fs.readFile(join(output,'credentials.json')),before)
 await fs.symlink(root,join(root,'link'))
 await assert.rejects(prepareDemo({configFile,artifactFile,output:join(root,'link','refused')}))
 await fs.appendFile(join(root,'release/starterd'),'tamper')
 await assert.rejects(prepareDemo({configFile,artifactFile,output:join(root,'tampered')}))
 assert.equal(await fs.stat(join(root,'tampered')).then(()=>true,()=>false),false)
 assert.deepEqual(await fs.readFile(join(output,'release/starterd')),fixtureBytes('starterd','binary'),'source artifact mutation affected owned deployment copy')
})

test('real Compose consumer accepts generated schema and operator/Agent profiles',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'demo-compose-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const artifactFile=await release(root),configFile=join(root,'input.json'),output=join(root,'demo')
 await fs.writeFile(configFile,JSON.stringify(configuration()))
 await prepareDemo({configFile,artifactFile,output})
 const raw=execFileSync('docker',['compose','-f',join(output,'compose.json'),'--profile','operator','--profile','agents','config','--format','json'],{maxBuffer:1024**2})
 const actual=JSON.parse(raw)
 assert.equal(actual.name,'starter-demo-test');assert.equal(actual.services['pg-control'].network_mode,'none')
 assert.equal(actual.services.idp.ports[0].host_ip,'127.0.0.1')
 assert.equal(actual.services['app-control'].environment.STARTER_PUBLIC_URL,configuration().origins.control)
 assert.equal(actual.services['agent-a'].environment.SSL_CERT_FILE,'/release/ca-certificates.crt')
 assert.equal(actual.services['ctl-control'].profiles[0],'operator')
 const cli=execFileSync(process.execPath,[resolve('scripts/prepare-tunnel-http-demo.mjs'),'--config',configFile,'--artifact',artifactFile,'--out',join(root,'cli-demo')],{cwd:resolve('.')}).toString()
 assert.equal(JSON.parse(cli).status,'prepared-not-started');assert(!cli.includes('PASSWORD'))
})

test('OIDC egress proxy is explicit, local and closed; default output remains direct',()=>{
 const base=configuration()
 assert.deepEqual(JSON.parse(getPlan(base).files['config/oidc.json']).ssrf,{allowedHttpsPorts:[443]})
 for(const proxy of ['http://127.0.0.1:7890','http://10.0.0.1:80','http://172.16.0.1:7890','http://192.168.1.10:7890']){
  const plan=getPlan({...base,oidcEgressProxy:proxy})
  assert.deepEqual(JSON.parse(plan.files['config/oidc.json']).ssrf,{allowedHttpsPorts:[443],egressProxy:proxy})
 }
 for(const value of [null,1,false,'socks5://127.0.0.1:7890','https://127.0.0.1:7890','http://localhost:7890','http://8.8.8.8:7890','http://127.1:7890','http://127.0.0.1:07890','http://127.0.0.1:0','http://127.0.0.1:65536','http://user:CANARY@127.0.0.1:7890','http://127.0.0.1:7890/path','http://127.0.0.1:7890?token=CANARY','http://[::1]:7890']){
  assert.throws(()=>getPlan({...base,oidcEgressProxy:value}),error=>!error.message.includes('CANARY'))
 }
})

test('explicit proxy refuses an older otherwise-valid release before output creation',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'demo-proxy-consumer-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const artifactFile=await release(root),configFile=join(root,'input.json'),output=join(root,'new-demo')
 await fs.writeFile(configFile,JSON.stringify({...configuration(),oidcEgressProxy:'http://127.0.0.1:7890'}),{mode:0o600})
 await assert.rejects(prepareDemo({configFile,artifactFile,output}),/reviewed explicit OIDC proxy transport/)
 await assert.rejects(fs.stat(output),{code:'ENOENT'})
 await fs.writeFile(configFile,JSON.stringify({...configuration(),agentTunnelProxy:'http://127.0.0.1:7890'}),{mode:0o600})
 await assert.rejects(prepareDemo({configFile,artifactFile,output}),/reviewed explicit Agent tunnel proxy/)
 await assert.rejects(fs.stat(output),{code:'ENOENT'})
})

test('gateway budget is optional, operator-owned, finite, and release-bound before writes',async t=>{
 assert(!getPlan(configuration()).files['env/app-control.env'].includes('STARTER_GATEWAY_ADMISSION_MS='))
 for(const ms of [2000,2500,5000])assert(getPlan({...configuration(),gatewayAdmissionMilliseconds:ms}).files['env/app-control.env'].includes('STARTER_GATEWAY_ADMISSION_MS='+ms+'\n'))
 for(const ms of [null,false,'5000',0,-1,1999,5001,2500.5,Infinity])assert.throws(()=>getPlan({...configuration(),gatewayAdmissionMilliseconds:ms}))
 const root=await fs.mkdtemp(join(tmpdir(),'demo-admission-consumer-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const artifactFile=await release(root),configFile=join(root,'input.json'),output=join(root,'new-demo')
 await fs.writeFile(configFile,JSON.stringify({...configuration(),gatewayAdmissionMilliseconds:5000}),{mode:0o600})
 await assert.rejects(prepareDemo({configFile,artifactFile,output}),/reviewed bounded gateway admission configuration/)
 await assert.rejects(fs.stat(output),{code:'ENOENT'})
})

test('actual deployment CLI preserves verified release modes under private umask 077',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'demo-private-umask-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const artifactFile=await release(root),configFile=join(root,'input.json'),output=join(root,'demo')
 await fs.writeFile(configFile,JSON.stringify(configuration()),{mode:0o600})
 const raw=execFileSync('sh',['-c','umask 077; exec "$@"','private-umask',process.execPath,resolve('scripts/prepare-tunnel-http-demo.mjs'),'--config',configFile,'--artifact',artifactFile,'--out',output],{stdio:['ignore','pipe','pipe']})
 assert.equal(JSON.parse(raw.toString()).status,'prepared-not-started')
 const manifest=JSON.parse(await fs.readFile(artifactFile,'utf8'))
 for(const [name,mode]of Object.entries(manifest.modes))assert.equal((await fs.stat(join(output,'release',name))).mode&0o777,mode)
 assert.equal((await fs.stat(output)).mode&0o777,0o700)
 assert.equal((await fs.stat(join(output,'credentials.json'))).mode&0o777,0o600)
})
