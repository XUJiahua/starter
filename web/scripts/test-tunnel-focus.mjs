// Actual RecordEditor/ElementPlus/module CSS, native keyboard and computed styles.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import { join, dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { tmpdir } from 'node:os'
import { createHash } from 'node:crypto'
import { execFileSync } from 'node:child_process'
import { createServer } from 'vite'
import vue from '@vitejs/plugin-vue'
import { chromium } from '@playwright/test'
import { identity } from '../../scripts/runtime-env/core.mjs'
import { nativeBrowserProcessGone } from './native-browser-process.mjs'
const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')
test('actual editor keeps one immediate keyboard focus ring across owned animation frames', { timeout: 60000 }, async t => {
  const output = await fs.mkdtemp(join(tmpdir(), 'starter-tunnel-focus-')); await fs.chmod(output, 0o700)
  const sha = async file => createHash('sha256').update(await fs.readFile(join(root, file))).digest('hex')
  const report = { classification: 'real editor/component/native keyboard; synthetic fields; no API/SSO', sourceCommit: execFileSync('git', ['rev-parse', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim(), editorSHA256: await sha('src/view/starter/tunnel/RecordEditor.vue'), moduleCSSSHA256: await sha('src/view/starter/tunnel/tunnel.css'), sharedCSSSHA256: await sha('src/style/starter-application.scss'), checks: [], cleanup: {} }
  let vite, server, browser, pid, launchAttempted = false
  t.after(async () => {
    try { await browser?.close(); await server?.close(); report.cleanup.browser = pid ? await nativeBrowserProcessGone(pid) ? 'exited' : 'survived' : launchAttempted ? 'unknown' : 'not-created' }
    finally { await vite?.close(); report.cleanup.fixtureServer = vite?.httpServer?.listening ? 'survived' : 'closed'; await fs.writeFile(join(output, 'summary.json'), JSON.stringify(report, null, 2), { mode: 0o600 }) }
    assert.equal(report.cleanup.browser, 'exited'); assert.equal(report.cleanup.fixtureServer, 'closed')
    console.log(JSON.stringify({ ...report, privateSummary: join(output, 'summary.json') }))
  })
  vite = await createServer({ root, configFile: false, envFile: false, cacheDir: join(output, 'vite-cache'), plugins: [vue()], resolve: { alias: { '@': join(root, 'src') } }, server: { host: '127.0.0.1', port: 0, strictPort: true, hmr: false }, logLevel: 'silent' })
  await vite.listen(); const address = vite.httpServer.address(); assert.equal(address.address, '127.0.0.1')
  launchAttempted = true
  server = await chromium.launchServer({ headless: true, host: '127.0.0.1', timeout: 10000, ...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE } : {}) })
  pid = server.process().pid; assert.ok(await identity(pid))
  browser = await chromium.connect(server.wsEndpoint(), { timeout: 10000 }); report.browserVersion = browser.version()
  for (const mode of ['normal', 'without-shadow-transition', 'forced-colors']) await t.test(mode, async () => {
    const context = await browser.newContext({ locale: 'zh-CN', forcedColors: mode === 'forced-colors' ? 'active' : 'none', viewport: { width: 1440, height: 1000 } }), page = await context.newPage()
    page.setDefaultTimeout(5000)
    const check = { mode, status: 'running', cycles: [] }; report.checks.push(check)
    try {
      await page.goto(`http://127.0.0.1:${address.port}/tests/fixtures/tunnel-focus.html`)
      await page.getByRole('textbox', { name: '站点名称', exact: true }).waitFor()
      check.forcedColorsActive = await page.evaluate(() => matchMedia('(forced-colors: active)').matches)
      assert.equal(check.forcedColorsActive, mode === 'forced-colors')
      if (mode === 'without-shadow-transition') check.singleVariableControl = await page.evaluate(() => window.tunnelFocusFixture.disableShadowTransition())
      for (let cycle = 0; cycle < 3; cycle++) {
        await page.getByRole('button', { name: '离开输入框', exact: true }).click()
        const baseline = await page.evaluate(() => window.tunnelFocusFixture.arm())
        await page.keyboard.press('Tab')
        const points = await page.evaluate(() => window.tunnelFocusFixture.result())
        check.cycles.push({ baseline, points })
      }
      for (const { points } of check.cycles) for (const point of points) {
        assert.equal(point.forcedColorsActive, mode === 'forced-colors')
        assert.equal(point.active, true); assert.equal(point.focusVisible, true)
        assert.equal(point.wrapperOutlineStyle, 'solid'); assert.ok(parseFloat(point.wrapperOutlineWidth) >= 2)
        assert.ok(point.innerOutlineStyle === 'none' || parseFloat(point.innerOutlineWidth) === 0)
        assert.ok(point.minHeight >= 44)
        assert.equal(point.wrapperShadow, 'none', 'focused wrapper retains a second shadow at an observed frame')
      }
      check.status = 'passed'
    } catch (error) { check.status = 'failed'; throw error } finally { await context.close() }
  })
})
