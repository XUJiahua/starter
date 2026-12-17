import {test} from 'node:test'
import assert from 'node:assert/strict'
import {parseTunnelPublicOrigins,mergeTunnelPublicOrigins,publicOriginsFormat} from './runtime-env/tunnel-origins.mjs'
import {tunnelRoutes} from './runtime-env/tunnel-lifecycle.mjs'
import {hash} from './runtime-env/core.mjs'

const valid={format:publicOriginsFormat,origins:{control:'https://oidc-control.cubbber.dev:8443',a:'https://oidc-a.cubbber.dev:8443',b:'https://oidc-b.cubbber.dev:8443',idp:'https://oidc-idp.cubbber.dev:8443'}}
const raw=Buffer.from(JSON.stringify(valid))
const base={onboarding:'https://onboarding.tunnel.test:8443',control:'https://control.tunnel.test:8443',a:'https://edge-a.tunnel.test:8443',b:'https://edge-b.tunnel.test:8443',streamA:'https://stream-a.tunnel.test:8443',streamB:'https://stream-b.tunnel.test:8443',idp:'https://idp.tunnel.test:8443'}

test('explicit public origins are finite exact HTTPS origins and preserve default internal origins',()=>{
 const parsed=parseTunnelPublicOrigins(raw,{authentication:'oidc'})
 assert.equal(parsed.sha256,hash(raw));assert.deepEqual(parsed.origins,valid.origins)
 const merged=mergeTunnelPublicOrigins(base,parsed.origins)
 assert.deepEqual(merged,{...base,...valid.origins})
})
test('origin parser fails closed on unknown fields, incomplete set, path/userinfo/port/IP/internal names and duplicates',()=>{
 const bads=[
  ['format',{...valid,format:'other'}],
  ['extra',{...valid,extra:true}],
  ['unknown key',{...valid,origins:{...valid.origins,admin:'https://oidc-admin.cubbber.dev:8443'}}],
  ['missing idp',{...valid,origins:{control:valid.origins.control,a:valid.origins.a,b:valid.origins.b}}],
  ['local idp',{format:publicOriginsFormat,origins:{control:valid.origins.control,a:valid.origins.a,b:valid.origins.b,idp:valid.origins.idp}}],
  ['http',{...valid,origins:{...valid.origins,control:'http://oidc-control.cubbber.dev:8443'}}],
  ['path',{...valid,origins:{...valid.origins,control:'https://oidc-control.cubbber.dev:8443/x'}}],
  ['userinfo',{...valid,origins:{...valid.origins,control:'https://u@oidc-control.cubbber.dev:8443'}}],
  ['port',{...valid,origins:{...valid.origins,control:'https://oidc-control.cubbber.dev'}}],
  ['IP',{...valid,origins:{...valid.origins,control:'https://192.0.2.1:8443'}}],
  ['internal',{...valid,origins:{...valid.origins,control:'https://oidc-control.tunnel.test:8443'}}],
  ['wildcard',{...valid,origins:{...valid.origins,control:'https://*.cubbber.dev:8443'}}],
  ['duplicate host',{...valid,origins:{...valid.origins,a:valid.origins.control}}]
 ]
 for(const [name,value] of bads){
  if(name==='local idp')assert.throws(()=>parseTunnelPublicOrigins(Buffer.from(JSON.stringify(value)),{authentication:'local'}),/local tunnel profile|required|unknown/)
  else assert.throws(()=>parseTunnelPublicOrigins(Buffer.from(JSON.stringify(value)),{authentication:'oidc'}),Error,name)
 }
 assert.throws(()=>mergeTunnelPublicOrigins(base,{control:base.streamA}),/key mismatch|unique/)
})
test('explicit configured origins expose configured public URL; default private origins stay not-configured',()=>{
 const baseD={targetKind:'tunnel-topology',instanceId:'11111111-1111-4111-8111-111111111111',allocationId:'22222222-2222-4222-8222-222222222222',root:'/owned',slot:40001,source:{sourceHash:hash('A')},build:{buildId:'33333333-3333-4333-8333-333333333333'},state:'ready',tunnel:{origins:base,readiness:{url:'configured',processes:'ready',static:'ready',smoke:'not-run'},componentBuilds:{}}}
 const privateRoutes=tunnelRoutes({...baseD,origins:{local:base.control,public:null}})
 assert.deepEqual(privateRoutes.public,{status:'not-configured',url:null})
 assert.match(privateRoutes.local.classification,/private TLS origin/)
 const publicD={...baseD,tunnel:{...baseD.tunnel,origins:{...base,...valid.origins},originsSource:{format:publicOriginsFormat,sha256:hash(raw),keys:Object.keys(valid.origins).sort()}},origins:{local:valid.origins.control,public:valid.origins.control}}
 const publicRoutes=tunnelRoutes(publicD)
 assert.deepEqual(publicRoutes.public,{status:'configured',url:valid.origins.control})
 assert.match(publicRoutes.local.classification,/explicit operator-provided origins/)
})
