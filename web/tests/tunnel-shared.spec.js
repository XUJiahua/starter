import { test, expect } from '@playwright/test'
import { strict as assert } from 'node:assert'
import { readFileSync } from 'node:fs'
import { writeFile, unlink } from 'node:fs/promises'
import { dirname, join } from 'node:path'
import { TunnelBrowser } from '../../scripts/runtime-env/tunnel-browser.mjs'
import { humanRequest } from '../../scripts/runtime-env/tunnel-local.mjs'
import { sharedJourney } from './tunnel/shared-journey.mjs'

const target = JSON.parse(readFileSync(process.env.STARTER_E2E_TARGET, 'utf8'))

async function deploy(h, key, route) {
  const { tenant, siteId, targetURL } = route
  const root = '/api/starter/tenants/' + tenant + '/tunnel/'
  const page = h.page
  await h.checkpoint('reviewed shared site ' + key)
  await page.getByRole('combobox', { name: '当前空间', exact: true }).selectOption(tenant)
  await page.goto(h.c.origins.control + '/#/starter/tunnel/onboarding?tenant=' + tenant)
  await page.getByLabel('应用名称（必填）', { exact: true }).fill(h.c.issues[key].caption)
  await page.getByLabel('内网应用地址（必填）', { exact: true }).fill(targetURL)
  await page.getByLabel('已批准业务入口（必填）', { exact: true }).selectOption(h.c.sharedEntry.id)
  const save = page.getByRole('button', { name: '保存接入配置', exact: true })
  await expect(save).toBeDisabled()
  await page.getByLabel('接入位置', { exact: true }).selectOption(siteId)
  await expect(save).toBeEnabled()
  if (key === 'a') await page.screenshot({path: join(h.evidence, 'shared-setup.png')})
  const [saved] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === root + 'setups' && r.request().method() === 'POST'),
    save.click()
  ])
  assert.equal(saved.status(), 200)
  const view = (await saved.json()).data
  assert.equal(view.application.shared, true)
  assert.equal(view.site.id, siteId)
  assert.equal(view.application.tenantId, tenant)
  assert.equal(view.application.ownerId, h.c.subjects.control.alice)
  h.sites[key] = view
  await h.checkpoint('shared Agent registration ' + key)
  const agentPath = root + 'agents/' + view.agent.id
  const material = await humanRequest(page, agentPath + '/rotate', 'POST', { version: view.agent.version })
  assert.equal(material.status, 200)
  assert.equal(material.body.data.siteId, siteId)
  assert.equal(material.body.data.tenantId, tenant)
  const ref = h.d.tunnel.containers.find(r => r.key === 'agent-' + key)
  const path = join(h.d.root, 'private/tunnel-data', ref.key, 'enrollment.json')
  await writeFile(path, JSON.stringify(material.body.data), { flag: 'wx', mode: 0o600 })
  try {
    const result = JSON.parse(await h.resources.exec(ref, ['/release/starteredge', 'register', '-config', '/fixture/edge.json', '-enrollment-file', '/agent-state/enrollment.json']))
    assert.equal(result.status, 'registered')
  } finally {
    await unlink(path)
  }
  await h.resources.exec(ref, ['touch', '/tmp/start-agent'])
  let status
  await expect.poll(async () => {
    const response = await humanRequest(page, agentPath + '/status')
    assert.equal(response.status, 200)
    status = response.body.data
    return status.online
  }, { timeout: 10000 }).toBe(true)
  assert.equal(status.approvalVersion, 0)
  return { tenant, site: siteId, agent: view.agent.id, version: status.agentVersion, application: view.application.id, applicationVersion: view.application.version }
}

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
