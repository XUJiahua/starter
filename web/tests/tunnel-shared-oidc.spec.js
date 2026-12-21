import {test} from '@playwright/test'
import {readFileSync} from 'node:fs'
import {dirname} from 'node:path'
import {TunnelBrowser} from '../../scripts/runtime-env/tunnel-browser.mjs'
import {sharedNativeJourney} from './tunnel/shared-native-oidc.mjs'

const target=JSON.parse(readFileSync(process.env.STARTER_E2E_TARGET,'utf8'))
for(const mode of ['standard','mfa-compatibility','interleaved']){
 test('shared native HTTPS OIDC '+mode+' with separate clients and local permissions',async({playwright})=>{
  const h=await TunnelBrowser.connect(target,playwright.chromium,dirname(process.env.STARTER_E2E_TARGET))
  h.caseKey='shared-native-'+mode
  await h.runReportedCase(()=>sharedNativeJourney(h,mode))
 })
}
