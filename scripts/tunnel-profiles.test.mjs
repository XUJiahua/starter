import test from 'node:test'
import assert from 'node:assert/strict'
import {requiredImages} from './preview-setup.mjs'
import {selectSuites} from './runtime-env/suites.mjs'
import {fixtureImageReference} from './runtime-env/tunnel-images.mjs'

test('core tunnel requires only PG and browser, with no external identity image',()=>{
 assert.deepEqual(requiredImages('tunnel'),['postgres','browser'].map(fixtureImageReference))
})
test('real OIDC tunnel remains an explicit independent suite with its IdP',()=>{
 assert.deepEqual(selectSuites('tunnel,tunnel-oidc'),['tunnel','tunnel-oidc'])
 assert.deepEqual(requiredImages('tunnel-oidc'),['postgres','keycloak','browser'].map(fixtureImageReference))
})

import {tunnelProfile,tunnelFixtureProfile,isTunnelSuite} from './runtime-env/tunnel-profile.mjs'
import {componentFilePolicy,requiredComponentFiles} from './runtime-env/tunnel-mounts.mjs'
test('finite profiles resolve and historical OIDC allocation keeps its shape',()=>{
 assert.equal(tunnelProfile('tunnel').fixture,'tunnel-local/v1')
 assert.equal(tunnelFixtureProfile('tunnel/v1').authentication,'oidc')
 assert.equal(tunnelFixtureProfile('tunnel-local/v1').components.length,14)
 assert.equal(tunnelFixtureProfile('tunnel/v1').components.length,15)
 for(const name of ['local','oidc','tunnel-other',undefined,'__proto__']){
  assert.equal(isTunnelSuite(name),false)
  assert.throws(()=>tunnelProfile(name),/explicit/)
  assert.throws(()=>tunnelFixtureProfile(name),/unknown/)
 }
})
test('shared native OIDC has a separate finite fixture and private per-RP material',()=>{
 const p=tunnelProfile('tunnel-shared-oidc')
 assert.equal(p.fixture,'tunnel-shared-oidc/v1');assert.equal(p.authentication,'oidc');assert.equal(p.nativeOIDC,true);assert.equal(p.shared,true)
 assert.equal(p.components.length,17);assert.equal(tunnelProfile('tunnel-shared').components.length,16)
 assert.deepEqual(requiredImages('tunnel-shared-oidc'),['postgres','keycloak','browser'].map(fixtureImageReference))
 for(const key of ['a','b']){
  assert.equal(componentFilePolicy('issues-'+key,'native-oidc.json','oidc'),'secret:issues-native-'+key)
  assert.equal(componentFilePolicy('issues-'+key,'native-oidc.json','local'),null)
  assert.equal(componentFilePolicy('issues-'+key,'idp-ca.crt','local'),null)
  assert.deepEqual(requiredComponentFiles('issues-'+key,'local'),[])
  assert.equal(componentFilePolicy('starter-'+key,'native-oidc.json','oidc'),null)
 }
})
test('core compartment policy requires its TLS and code while refusing all IdP files',()=>{
 for(const component of ['browser','starter-control','starter-a','starter-b']){
  assert.ok(requiredComponentFiles(component,'local').includes('tls/ca.crt'))
  for(const name of ['oidc.json','idp-ca.crt','tls/idp-ca.crt'])assert.equal(componentFilePolicy(component,name,'local'),null)
 }
 assert.deepEqual(requiredComponentFiles('idp','local'),[])
 assert.ok(requiredComponentFiles('starter-a','oidc').includes('oidc.json'))
 assert.ok(requiredComponentFiles('idp','oidc').includes('realm.json'))
})

test('control trust is one OS-trust bundle file; Starter configs carry no CA file',()=>{
 for(const authentication of ['local','oidc']){
  // Starter has no CA option: the control process trusts upstreams/IdP via SSL_CERT_FILE=/fixture/trust.crt.
  assert.equal(componentFilePolicy('starter-control','trust.crt',authentication),'bundle:control')
  assert.ok(requiredComponentFiles('starter-control',authentication).includes('trust.crt'))
  for(const name of ['upstream-ca.crt','idp-ca.crt'])assert.equal(componentFilePolicy('starter-control',name,authentication),null)
  for(const key of ['a','b']){assert.equal(componentFilePolicy('agent-'+key,'tls/ca.crt',authentication),'ca:front');assert.equal(componentFilePolicy('starter-'+key,'trust.crt',authentication),null)}
 }
 assert.equal(componentFilePolicy('starter-a','idp-ca.crt','oidc'),'ca:idp')
})

test('offline onboarding catalogue is confined to the control database fixture',()=>{
 for(const authentication of ['local','oidc']){
  assert.equal(componentFilePolicy('pg-control','entry-catalog.json',authentication),'seed:pg-control:entry-catalog.json')
  for(const component of ['browser','starter-control','starter-a','pg-a','agent-a'])assert.equal(componentFilePolicy(component,'entry-catalog.json',authentication),null)
  for(const name of ['../entry-catalog.json','other-catalog.json'])assert.equal(componentFilePolicy('pg-control',name,authentication),null)
 }
})

import {TunnelBrowser} from './runtime-env/tunnel-browser.mjs'
import {Environment} from './runtime-env/environment.mjs'
test('actual browser connector accepts only matching finite test Dataset profiles',async()=>{
 const original=Environment.prototype.select,sentinel=Error('owned select boundary'),calls=[]
 Environment.prototype.select=async function(id){calls.push(id);throw sentinel}
 try{
  for(const suite of ['tunnel','tunnel-shared','tunnel-oidc','tunnel-shared-oidc']){
   const fixture=tunnelProfile(suite).fixture
   const target={mode:'test',state:'ready',targetKind:'tunnel-topology',fixture,dataset:{fixtureVersion:fixture},instanceId:'owned-test-instance'}
   await assert.rejects(TunnelBrowser.connect(target,{},'/unused'),e=>e===sentinel)
   const before=calls.length
   for(const altered of [{mode:'preview'},{fixture:'tunnel/v1-other'},{dataset:{fixtureVersion:'unknown/v1'}}]){
    await assert.rejects(TunnelBrowser.connect({...target,...altered},{},'/unused'),e=>e!==sentinel)
    assert.equal(calls.length,before)
   }
  }
 }finally{Environment.prototype.select=original}
})
