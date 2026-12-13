import {test,expect} from '@playwright/test'
import {readFileSync} from 'node:fs'
import {dirname} from 'node:path'
import {onboarding} from '../../scripts/runtime-env/tunnel-onboarding.mjs'
import {TunnelBrowser} from '../../scripts/runtime-env/tunnel-browser.mjs'
const target=JSON.parse(readFileSync(process.env.STARTER_E2E_TARGET,'utf8'))

test('tunnel readonly independent connect and no membership or platform bypass',async({playwright})=>{
 const harness=await TunnelBrowser.connect(target,playwright.chromium,dirname(process.env.STARTER_E2E_TARGET))
 harness.caseKey='permissions'
 let status='failed'
 try{await harness.login();await harness.seedEdges();await harness.isolation();await harness.permissions();status='passed'}
 finally{await harness.report(status);await harness.close()}
})


test('fault-injected-live tunnel keyboard focus canonical navigation and lost registration response',async({playwright})=>{
 const harness=await TunnelBrowser.connect(target,playwright.chromium,dirname(process.env.STARTER_E2E_TARGET))
 let status='failed'
 // ui() ends by expiring the real source session. Start onboarding only after
 // an explicit new password login; its expiry/no-fallback assertions stay intact.
 try{await harness.login();await harness.seedEdges();await harness.ui();await harness.login();await onboarding(harness,expect);status='passed'}
 finally{await harness.report(status);await harness.close()}
})

test('tunnel bounded canceled requests preserve independent live authorization and both edge streams',async({playwright})=>{
 const harness=await TunnelBrowser.connect(target,playwright.chromium,dirname(process.env.STARTER_E2E_TARGET))
 let status='failed'
 try{await harness.login();await harness.seedEdges();await harness.cancellation();status='passed'}
 finally{await harness.report(status);await harness.close()}
})

// Core is independent of OIDC; the separate OIDC suite retains its seven modes.
for(const mode of ['role','membership','account','logout','expiry','database']){
 test('tunnel live '+mode+' revocation ends both edge WS SSE within10s',async({playwright})=>{
  const harness=await TunnelBrowser.connect(target,playwright.chromium,dirname(process.env.STARTER_E2E_TARGET))
  const {liveRevocation}=await import('../../scripts/runtime-env/tunnel-revocation.mjs')
  let status='failed'
  try{await harness.login();await harness.seedEdges();await liveRevocation(harness,mode);status='passed'}
  finally{await harness.report(status);await harness.close()}
 })
}

test('tunnel bounded two-edge capacity latency slow TCP reader and Drain',async({playwright})=>{
 const harness=await TunnelBrowser.connect(target,playwright.chromium,dirname(process.env.STARTER_E2E_TARGET))
 const {capacity}=await import('../../scripts/runtime-env/tunnel-capacity.mjs')
 let status='failed'
 try{await harness.login();await harness.seedEdges();await capacity(harness);status='passed'}
 finally{await harness.report(status);await harness.close()}
})

test('tunnel real network agent controller recovery credential generations and no write replay',async({playwright})=>{
 const harness=await TunnelBrowser.connect(target,playwright.chromium,dirname(process.env.STARTER_E2E_TARGET))
 const {reconnect}=await import('../../scripts/runtime-env/tunnel-reconnect.mjs')
 let status='failed'
 try{await harness.login();await harness.seedEdges();await reconnect(harness);status='passed'}
 finally{await harness.report(status);await harness.close()}
})
