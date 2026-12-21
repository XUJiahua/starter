import {fixtureOwner} from './runtime-env/tunnel-identity.mjs'
import {test} from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {tmpdir} from 'node:os'
import {execFileSync} from 'node:child_process'
import {generateKeyPairSync} from 'node:crypto'
import {TunnelMounts} from './runtime-env/tunnel-mounts.mjs'
import {hash} from './runtime-env/core.mjs'

async function fixture(t){
 const root=await fs.mkdtemp(join(tmpdir(),'starter-tunnel-mounts-'));await fs.chmod(root,0o700);t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const operator=join(root,'operator'),components=join(root,'components'),release=join(root,'release');for(const dir of [operator,components,release])await fs.mkdir(dir,{mode:0o700})
 await fs.writeFile(join(release,'tunnel-fixture'),'public-test-executable',{mode:0o755})
 const d={root,tunnel:{runtimeOwner:fixtureOwner()},worktree:join(root,'pinned-source'),instanceId:'test-instance',allocationId:'test-allocation',build:{releaseDirectory:release,directory:root,manifest:{files:{'tunnel-fixture':hash('public-test-executable')}},source:{files:[]}}},materials=new TunnelMounts(d,operator,components)
 for(const name of ['front','idp']){
  const key=join(operator,name+'.key'),cert=join(operator,name+'.crt')
  execFileSync('openssl',['req','-x509','-newkey','ec','-pkeyopt','ec_paramgen_curve:prime256v1','-nodes','-days','1','-subj','/CN=task-test-'+name,'-keyout',key,'-out',cert],{stdio:'ignore'})
  await materials.origin('operator:ca-'+name,'operator','operator',key)
  await materials.origin('ca:'+name,'public','public',cert)
 }
 const bundle=join(operator,'bundle.crt');await fs.writeFile(bundle,Buffer.concat(await Promise.all(['front','idp'].map(name=>fs.readFile(join(operator,name+'.crt'))))),{mode:0o644});await materials.origin('bundle:browser','public','public',bundle)
 const code=join(d.worktree,'scripts/runtime-env');await fs.mkdir(code,{recursive:true,mode:0o700});await fs.writeFile(join(code,'fetch-trusted.mjs'),'/* immutable test helper */',{mode:0o644});await fs.chmod(join(code,'fetch-trusted.mjs'),0o644);d.build.source.files.push({path:'scripts/runtime-env/fetch-trusted.mjs',mode:0o644,sha256:hash('/* immutable test helper */')});await materials.origin('source:fetch-trusted','public','source',join(code,'fetch-trusted.mjs'))
 const aptCode='/* source-owned finite public package verifier */';await fs.writeFile(join(code,'browser-apt-verify.cjs'),aptCode,{mode:0o644});await fs.chmod(join(code,'browser-apt-verify.cjs'),0o644);d.build.source.files.push({path:'scripts/runtime-env/browser-apt-verify.cjs',mode:0o644,sha256:hash(aptCode)});await materials.origin('source:browser-apt-verify','public','source',join(code,'browser-apt-verify.cjs'));await materials.stage('browser','browser-apt-verify.cjs','source:browser-apt-verify')
 const config=join(operator,'cdp.json');await fs.writeFile(config,JSON.stringify({mode:'cdp',listen:'0.0.0.0:9223',hosts:['127.0.0.1:32160']}),{mode:0o600});await materials.origin('config:browser-cdp','browser','config',config)
 for(const [name,id]of [['tls/front-ca.crt','ca:front'],['tls/idp-ca.crt','ca:idp'],['tls/ca.crt','bundle:browser'],['fetch-trusted.mjs','source:fetch-trusted'],['cdp.json','config:browser-cdp']])await materials.stage('browser',name,id)
 const environment=materials.environment('browser',{NO_PROXY:'*'}),bindings=[{type:'bind',source:materials.directory('browser'),target:'/fixture',rw:false},{type:'bind',source:join(release,'tunnel-fixture'),target:'/release/tunnel-fixture',rw:false}]
 materials.plan('browser',bindings,environment)
 const actual={Id:'test-container',State:{Running:false},Config:{User:'0:0',Env:['NO_PROXY=*']},Mounts:bindings.map(b=>({Type:b.type,Source:b.source,Destination:b.target,RW:b.rw}))}
 return {root,operator,materials,actual,d}
}
test('mount compartment preflight accepts exact public browser sources before start',async t=>{const f=await fixture(t);const p=await f.materials.assert('browser',f.actual);assert.equal(p.status,'passed-before-start');assert.equal(p.files.length,6);assert.deepEqual(p.runtimeIdentity.hostOwner,fixtureOwner());assert.equal(p.runtimeIdentity.dockerUser,'0:0');assert.ok(p.files.every(file=>file.uid===process.getuid()&&Number.isInteger(file.gid)&&Number.isInteger(file.mode)))})
test('actual Docker user cannot override the fixed task profile before start',async t=>{const f=await fixture(t);f.actual.Config.User='1000:1000';await assert.rejects(f.materials.assert('browser',f.actual),/trusted owner profile/)})
test('readonly whole-private ancestor bind is rejected',async t=>{const f=await fixture(t);f.actual.Mounts[0].Source=f.root;await assert.rejects(f.materials.assert('browser',f.actual),/mount differs/)})
test('correct readonly directory with a copied foreign private key is rejected by fingerprint',async t=>{
 const f=await fixture(t),privateKey=generateKeyPairSync('ec',{namedCurve:'prime256v1',privateKeyEncoding:{type:'pkcs8',format:'pem'},publicKeyEncoding:{type:'spki',format:'pem'}}).privateKey,path=join(f.operator,'edge.key');await fs.writeFile(path,privateKey,{mode:0o600});await f.materials.origin('leaf-key:edge-a','edge-tls-a','leaf-key',path)
 await fs.writeFile(join(f.materials.directory('browser'),'tls/ca.crt'),privateKey);await fs.chmod(join(f.materials.directory('browser'),'tls/ca.crt'),0o600);await assert.rejects(f.materials.assert('browser',f.actual),/foreign private material fingerprint/)
})
test('CA signing key cannot be renamed into a public trust resource',async t=>{const f=await fixture(t);await assert.rejects(f.materials.origin('ca:malicious','public','public',join(f.operator,'front.key')),/non-certificate/)})
test('foreign environment resource is rejected despite matching variable name',async t=>{const f=await fixture(t);f.materials.secret('db-app:a','starter-a','unique-app-dsn-for-edge-a');assert.throws(()=>f.materials.environment('starter-control',{STARTER_DATABASE_DSN:'unique-app-dsn-for-edge-a'},{STARTER_DATABASE_DSN:'db-app:a'}),/foreign environment/)})
test('actual unexpected secret, symlink, byte drift and anonymous volume independently reject',async t=>{
 for(const kind of ['foreign-env','symlink','bytes','volume','started','missing'])await t.test(kind,async t=>{
  const f=await fixture(t)
  if(kind==='foreign-env'){f.materials.secret('db-owner:control','operator','unique-operator-dsn-value');f.actual.Config.Env.push('HINT=unique-operator-dsn-value')}
  if(kind==='symlink'){const p=join(f.materials.directory('browser'),'cdp.json');await fs.unlink(p);await fs.symlink(join(f.operator,'cdp.json'),p)}
  if(kind==='bytes')await fs.appendFile(join(f.materials.directory('browser'),'cdp.json'),' ')
  if(kind==='volume')f.actual.Mounts.push({Type:'volume',Source:'/unrelated',Destination:'/extra',RW:true})
  if(kind==='started')f.actual.State.Running=true
  if(kind==='missing')await fs.unlink(join(f.materials.directory('browser'),'cdp.json'))
  await assert.rejects(f.materials.assert('browser',f.actual))
 })
})

test('flat release uses only pinned checkout helpers and refuses identical bytes outside it',async t=>{
 const f=await fixture(t),source=join(f.d.worktree,'scripts/runtime-env/fetch-trusted.mjs'),foreign=join(f.root,'copied-helper.mjs')
 await fs.copyFile(source,foreign)
 const boundary=new TunnelMounts(f.d,f.operator,join(f.root,'other-components'))
 await assert.rejects(boundary.origin('source:fetch-trusted','public','source',foreign),/not pinned source/)
 await fs.appendFile(source,'/* changed */')
 await assert.rejects(boundary.origin('source:fetch-trusted','public','source',source),/not pinned source/)
 assert.equal(await fs.stat(join(f.d.build.directory,'source')).then(()=>true,()=>false),false)
})

test('control download bundle has only two fixed readonly Build-bound files',async t=>{
 const f=await fixture(t),release=f.d.build.releaseDirectory
 for(const name of ['starteredge','starteredge-artifact.json']){
  const bytes='public approved '+name;await fs.writeFile(join(release,name),bytes,{mode:0o644});f.d.build.manifest.files[name]=hash(bytes)
  const binding={type:'bind',source:join(release,name),target:'/release/'+name,rw:false}
  await f.materials.binding('starter-control',binding)
  await assert.rejects(f.materials.binding('starter-a',binding),/unreviewed/)
  await assert.rejects(f.materials.binding('starter-control',{...binding,rw:true}),/unreviewed/)
  await fs.appendFile(join(release,name),' changed')
  await assert.rejects(f.materials.binding('starter-control',binding),/bytes differ from Build/)
 }
})

// A provider must import each exact approved RP secret. This exception is
// confined to the owned realm, never another component or arbitrary resource.
test('native RP client secrets are accepted only in the exact owned IdP realm',async t=>{
 const f=await fixture(t)
 for(const key of ['a','b'])f.materials.secret('oidc-client:issues-'+key,'issues-'+key,'private-native-client-'+key+'-canary')
 const realm=join(f.operator,'realm.json'),data={clients:[{secret:'private-native-client-a-canary'},{secret:'private-native-client-b-canary'}]}
 await fs.writeFile(realm,JSON.stringify(data),{mode:0o600})
 await f.materials.origin('realm:idp','idp','realm',realm)
 await f.materials.stage('idp','realm.json','realm:idp')
 // Isolate the existing real directory checker: a missing TLS file proves the
 // realm passed the foreign-secret check without fabricating a TLS identity.
 await assert.rejects(f.materials.checkDirectory('idp'),/required component material missing/)
 const forbidden='private-unapproved-client-canary';f.materials.secret('oidc-client:issues-c','issues-c',forbidden)
 const path=join(f.materials.directory('idp'),'realm.json');await fs.appendFile(path,forbidden)
 await assert.rejects(f.materials.checkDirectory('idp'),/foreign secret embedded/)
 const browser=join(f.materials.directory('browser'),'cdp.json');await fs.appendFile(browser,'private-native-client-a-canary')
 await assert.rejects(f.materials.checkDirectory('browser'),/foreign secret embedded/)
})
