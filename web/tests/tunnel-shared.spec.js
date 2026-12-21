import { test } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { dirname } from 'node:path'
import { TunnelBrowser } from '../../scripts/runtime-env/tunnel-browser.mjs'
import {deploySharedSite as deploy} from './tunnel/shared-sites.mjs'
import { sharedJourney } from './tunnel/shared-journey.mjs'

const target = JSON.parse(readFileSync(process.env.STARTER_E2E_TARGET, 'utf8'))


test('shared HTTPS two isolated deployments, canonical tabs and live WSS revocation', async ({ playwright }) => {
  const evidence = dirname(process.env.STARTER_E2E_TARGET)
  const h = await TunnelBrowser.connect(target, playwright.chromium, evidence)
  h.caseKey = 'shared'
  await h.runReportedCase(async () => {
    await h.login()
    const deployments = []
    const keys = ['a', 'b']
    const routes = h.c.sharedEntry.shared.routes
    for (const [i, key] of keys.entries()) deployments.push(await deploy(h, key, routes[i]))
    await h.checkpoint('shared HTTPS business tabs')
    await sharedJourney({
      evidence, deployments, origin: h.c.origins.shared, console: h.c.origins.control,
      names: keys.map(k => h.c.issues[k].caption),
      readers: keys.map(k => h.c.issues[k].reader), passwords: keys.map(k => h.c.issues[k].writer),
      ...h.c.people.alice
    }, h)
    h.steps.push({ step: 'independent release issues processes via two WSS Agents, shared origin, private jars, CRUD, callbacks, files, streams, logout and reversal', passed: true })
  })
})
