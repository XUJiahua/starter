import {test} from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {tmpdir} from 'node:os'
import {TunnelMaterials,parseTunnelCertificateValidityHours,assertTunnelCertificateValidityHours,tunnelCertificateFixtureConfig,validateRetainedCertificateValidity,defaultTunnelCertificateValidityHours,maxTunnelCertificateValidityHours} from './runtime-env/tunnel-materials.mjs'
import {tunnelRoutes} from './runtime-env/tunnel-lifecycle.mjs'
import {Environment} from './runtime-env/environment.mjs'
import {fixtureOwner} from './runtime-env/tunnel-identity.mjs'
import {uuid} from './runtime-env/core.mjs'
import {previewTunnel} from './preview-tunnel.mjs'
import {hash} from './runtime-env/core.mjs'

test('certificate validity parser/defaults are strict integer hours with 7-day maximum',()=>{
 assert.equal(defaultTunnelCertificateValidityHours,12)
 assert.equal(maxTunnelCertificateValidityHours,168)
 assert.equal(parseTunnelCertificateValidityHours(undefined),undefined)
 for(const [raw,want] of [['1',1],['12',12],['168',168]])assert.equal(parseTunnelCertificateValidityHours(raw),want)
 for(const bad of ['0','-1','1.5','168.0','abc','','0168','+168',' 168','168 ','169','1e2','Infinity','NaN']){
  assert.throws(()=>parseTunnelCertificateValidityHours(bad),/certificate validity hours/,bad)
 }
 assert.equal(assertTunnelCertificateValidityHours(undefined),12)
 for(const value of [1,12,168])assert.equal(assertTunnelCertificateValidityHours(value),value)
 for(const bad of [null,0,-1,1.5,'168',true,NaN,Infinity,169]){
  assert.throws(()=>assertTunnelCertificateValidityHours(bad),/certificate validity hours/,String(bad))
 }
})

test('preview-tunnel CLI rejects invalid validity and unknown flags before manager.up',async t=>{
 const dir=await fs.mkdtemp(join(tmpdir(),'starter-cert-validity-cli-'));await fs.chmod(dir,0o700);t.after(()=>fs.rm(dir,{recursive:true,force:true}))
 const missing=join(dir,'missing-manifest.json')
 const manager={up:async()=>{throw Error('must not allocate')}}
 const base=['up','--source','a'.repeat(40),'--artifact',missing,'--suite','tunnel-oidc']
 for(const bad of ['0','-1','1.5','168.0','abc','','0168','+168',' 168','169','1e2']){
  await assert.rejects(()=>previewTunnel([...base,'--certificate-validity-hours='+bad],manager),/certificate validity hours/,bad)
 }
 await assert.rejects(()=>previewTunnel([...base,'--certificate-validity-hours','-1'],manager),Error)
 await assert.rejects(()=>previewTunnel([...base,'--unknown-certificate-key','12'],manager),Error)
 const instance='11111111-1111-4111-8111-111111111111',allocation='22222222-2222-4222-8222-222222222222'
 await assert.rejects(()=>previewTunnel(['refresh','--instance',instance,'--allocation',allocation,'--source','a'.repeat(40),'--artifact',missing,'--certificate-validity-hours','168'],manager),/option not valid/)
 await assert.rejects(()=>previewTunnel(['recover','--instance',instance,'--allocation',allocation,'--certificate-validity-hours','168'],manager),/option not valid/)
})

test('manager up/refresh reject invalid or non-creation certificate validity before allocation',async t=>{
 const dir=await fs.mkdtemp(join(tmpdir(),'starter-cert-validity-manager-'));await fs.chmod(dir,0o700);t.after(()=>fs.rm(dir,{recursive:true,force:true}))
 const root=join(dir,'never-created'),env=new Environment(root)
 const base={mode:'preview',suite:'tunnel-oidc',fixture:'tunnel/v1',targetKind:'tunnel-topology'}
 for(const bad of [null,0,-1,1.5,'168',true,169]){
  await assert.rejects(()=>env.up({...base,certificateValidityHours:bad}),/certificate validity hours/,String(bad))
 }
 await assert.rejects(()=>env.up({...base,certificateValidityHours:undefined}),/certificate validity hours/)
 await assert.rejects(()=>env.up({mode:'preview',fixture:'none',certificateValidityHours:168}),/requires a tunnel preview allocation/)
 await assert.rejects(()=>env.refresh('11111111-1111-4111-8111-111111111111',{certificateValidityHours:168}),/creation-only/)
 assert.equal(await fs.stat(root).then(()=>true,()=>false),false)
})

test('creation validity ownership/expiry is recorded in descriptor, config, seal and routes; legacy seals stay compatible',()=>{
 const notAfter='2026-12-18T08:09:34.000Z'
 const descriptor={certificateValidityHours:168,certificateNotAfter:notAfter}
 const config={certificateValidityHours:168,certificateNotAfter:notAfter}
 const seal={certificateValidityHours:168,certificateNotAfter:notAfter}
 const snapshot=structuredClone({descriptor,config,seal})
 assert.deepEqual(validateRetainedCertificateValidity({descriptor,config,seal}),{certificateValidityHours:168,certificateNotAfter:notAfter,legacy:false})
 assert.deepEqual({descriptor,config,seal},snapshot)
 assert.deepEqual(validateRetainedCertificateValidity({}),{certificateValidityHours:12,certificateNotAfter:null,legacy:true})
 for(const bad of [
  {descriptor,config,seal:{}},
  {descriptor,config:{certificateValidityHours:12,certificateNotAfter:notAfter},seal},
  {descriptor,config:{certificateValidityHours:168},seal:{certificateValidityHours:168}},
  {descriptor:{certificateValidityHours:169,certificateNotAfter:notAfter},config:{certificateValidityHours:169,certificateNotAfter:notAfter},seal:{certificateValidityHours:169,certificateNotAfter:notAfter}},
  {descriptor:{certificateValidityHours:168,certificateNotAfter:'not-a-date'},config:{certificateValidityHours:168,certificateNotAfter:'not-a-date'},seal:{certificateValidityHours:168,certificateNotAfter:'not-a-date'}},
 ]){
  assert.throws(()=>validateRetainedCertificateValidity(bad),/retained certificate validity/)
 }
 const base={targetKind:'tunnel-topology',instanceId:'11111111-1111-4111-8111-111111111111',allocationId:'22222222-2222-4222-8222-222222222222',root:'/owned',slot:40001,source:{sourceHash:hash('A')},build:{buildId:'33333333-3333-4333-8333-333333333333'},state:'ready',tunnel:{origins:{control:'https://control.tunnel.test:8443'},readiness:{url:'configured',processes:'ready',static:'ready',smoke:'not-run'},componentBuilds:{}}}
 const withValidity=tunnelRoutes({...base,tunnel:{...base.tunnel,...descriptor}})
 assert.equal(withValidity.certificateValidityHours,168);assert.equal(withValidity.certificateNotAfter,notAfter)
 const legacy=tunnelRoutes(base)
 assert.equal(Object.hasOwn(legacy,'certificateValidityHours'),false)
})

test('certificate producer config carries the same strict validity and invalid initialize rejects before producer',async t=>{
 assert.deepEqual(tunnelCertificateFixtureConfig('/owned/certs',['control.example.test'],undefined),{mode:'certificates',directory:'/owned/certs',names:['control.example.test'],validityHours:12})
 assert.deepEqual(tunnelCertificateFixtureConfig('/owned/certs',['control.example.test'],168),{mode:'certificates',directory:'/owned/certs',names:['control.example.test'],validityHours:168})
 for(const bad of [null,0,-1,1.5,'168',true,169]){
  assert.throws(()=>tunnelCertificateFixtureConfig('/owned/certs',['control.example.test'],bad),/certificate validity hours/,String(bad))
 }
 const dir=await fs.mkdtemp(join(tmpdir(),'starter-cert-validity-materials-'));await fs.chmod(dir,0o700);t.after(()=>fs.rm(dir,{recursive:true,force:true}))
 const root=join(dir,'root');await fs.mkdir(root,{mode:0o700})
 const release=join(dir,'release');await fs.mkdir(release,{mode:0o700});await fs.writeFile(join(release,'tunnel-fixture'),'unit stub',{mode:0o755})
 const d={root,instanceId:uuid(),allocationId:uuid(),worktree:dir,fixture:'tunnel/v1',tunnel:{authentication:'local',runtimeOwner:fixtureOwner()},build:{releaseDirectory:release,source:{files:[]},manifest:{files:{'tunnel-fixture':hash('unit stub')}}}}
 const m=new TunnelMaterials(d)
 for(const bad of [0,-1,1.5,'168',169]){
  await assert.rejects(()=>m.initialize({front:['control.example.test']},{certificateValidityHours:bad}),/certificate validity hours/)
 }
 assert.equal(await fs.stat(join(d.root,'private/tunnel/operator')).then(()=>true,()=>false),false)
})
