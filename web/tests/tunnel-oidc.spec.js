import {test} from '@playwright/test'
import {readFileSync} from 'node:fs'
import {dirname} from 'node:path'
import {TunnelBrowser} from '../../scripts/runtime-env/tunnel-browser.mjs'
const target=JSON.parse(readFileSync(process.env.STARTER_E2E_TARGET,'utf8'))

test('tunnel isolated dual Keycloak cold bootstrap with existing WS SSE and32MiB upload',async({playwright},testInfo)=>{
 const harness=await TunnelBrowser.connect(target,playwright.chromium,dirname(process.env.STARTER_E2E_TARGET))
 harness.caseKey='cold'
 await harness.runReportedCase(async()=>{await harness.login();await harness.seedEdges();await harness.isolation();await harness.coldBootstrap()})
 testInfo.annotations.push({type:'classification',description:'real isolated bridge/independent Keycloak/embedded UI; remaining tunnel acceptance cases separate'})
})


// Only the provider outage is OIDC-specific. Role, membership, account, logout,
// expiry and database revocation are tunnel lease checks shared by every login
// mode: tunnel.spec.js runs them with local sessions, and the OIDC session part
// (account, logout, outage) is covered by Go tests against oidcfixture.
for(const mode of ['provider']){
 test('tunnel live '+mode+' revocation ends both edge WS SSE within10s',async({playwright})=>{
  const harness=await TunnelBrowser.connect(target,playwright.chromium,dirname(process.env.STARTER_E2E_TARGET))
  const {liveRevocation}=await import('../../scripts/runtime-env/tunnel-revocation.mjs')
  harness.caseKey='live-revocation-'+mode
  await harness.runReportedCase(async()=>{
   await harness.checkpoint('controller-login');await harness.login()
   await harness.checkpoint('seed-edges');await harness.seedEdges()
   await liveRevocation(harness,mode)
  })
 })
}


test('tunnel OIDC independent edge identity after control connect has no business permissions',async({playwright})=>{
 const harness=await TunnelBrowser.connect(target,playwright.chromium,dirname(process.env.STARTER_E2E_TARGET))
 harness.caseKey='independent-edge-identity'
 let status='failed'
 try{await harness.login();await harness.seedEdges();await harness.independentEdgeIdentity();status='passed'}
 finally{await harness.report(status);await harness.close()}
})

test('standard HTTPS OIDC separate clients and local permissions',async({playwright})=>{
 const {standardOIDC}=await import('../../scripts/runtime-env/tunnel-standard-oidc.mjs')
 const harness=await TunnelBrowser.connect(target,playwright.chromium,dirname(process.env.STARTER_E2E_TARGET))
 harness.caseKey='standard-https'
 let status='failed'
 try{await standardOIDC(harness);status='passed'}
 finally{try{await harness.report(status)}finally{await harness.close()}}
})

test('standard HTTPS OIDC client and signing key rotation and logout boundaries',async({playwright})=>{
 const {oidcLifecycle}=await import('../../scripts/runtime-env/tunnel-oidc-lifecycle.mjs')
 const harness=await TunnelBrowser.connect(target,playwright.chromium,dirname(process.env.STARTER_E2E_TARGET))
 harness.caseKey='standard-lifecycle'
 let status='failed'
 try{await oidcLifecycle(harness);status='passed'}
 finally{try{await harness.report(status)}finally{await harness.close()}}
})


test('standard HTTPS OIDC RP-initiated unified logout three RP native KC journey',async({playwright})=>{
 const {unifiedLogoutThreeRP}=await import('../../scripts/runtime-env/tunnel-unified-logout.mjs')
 const harness=await TunnelBrowser.connect(target,playwright.chromium,dirname(process.env.STARTER_E2E_TARGET))
 harness.caseKey='unified-logout'
 let status='failed'
 try{await unifiedLogoutThreeRP(harness);status='passed'}
 finally{try{await harness.report(status)}finally{await harness.close()}}
})
