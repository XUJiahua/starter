// Real native browser + actual SFC, synthetic component state only. No API/SSO.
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
import { identity, alive } from '../../scripts/runtime-env/core.mjs'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')
test('actual material component clears owned state and native DOM before dismissal', { timeout: 60000 }, async t => {
  const output = await fs.mkdtemp(join(tmpdir(), 'starter-material-component-')); await fs.chmod(output, 0o700)
  const report = { classification: 'real native component; synthetic state/material; no API/SSO/isolation claim', sourceCommit: execFileSync('git', ['rev-parse', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim(), sfcSHA256: createHash('sha256').update(await fs.readFile(join(root, 'src/view/starter/tunnel/EnrollmentDialog.vue'))).digest('hex'), checks: [], cleanup: {} }
  let vite, server, browser, browserIdentity
  t.after(async () => {
    try { await browser?.close() } finally {
      try { await server?.close(); report.cleanup.browser = browserIdentity ? await alive(browserIdentity) ? 'survived' : 'exited' : 'not-created' } finally {
        await vite?.close(); report.cleanup.fixtureServer = vite?.httpServer?.listening ? 'survived' : 'closed'
        await fs.writeFile(join(output, 'summary.json'), JSON.stringify(report, null, 2), { mode: 0o600 })
      }
    }
    assert.notEqual(report.cleanup.browser, 'survived'); assert.equal(report.cleanup.fixtureServer, 'closed')
    console.log(JSON.stringify({ classification: report.classification, sourceCommit: report.sourceCommit, browserVersion: report.browserVersion, checks: report.checks, cleanup: report.cleanup, privateSummary: join(output, 'summary.json') }))
  })
  vite = await createServer({ root, configFile: false, envFile: false, cacheDir: join(output, 'vite-cache'), plugins: [vue()], resolve: { alias: { '@': join(root, 'src') } }, server: { host: '127.0.0.1', port: 0, strictPort: true, hmr: false }, logLevel: 'silent' })
  await vite.listen(); const address = vite.httpServer.address(); assert.equal(address.address, '127.0.0.1')
  server = await chromium.launchServer({ headless: true, host: '127.0.0.1', timeout: 10000, ...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE } : {}) })
  browserIdentity = await identity(server.process().pid); assert.ok(browserIdentity)
  browser = await chromium.connect(server.wsEndpoint(), { timeout: 10000 }); report.browserVersion = browser.version()
  for (const mode of ['button', 'exposed', 'cancel', 'escape', 'unmount', 'tenant', 'unavailable', 'session', 'permissions', 'reopen', 'command', 'late-copy', 'rotated', 'site-off', 'agent-off', 'checked', 'registered', 'expired', 'read-error', 'manual', 'english', 'narrow']) {
    await t.test(mode, async () => {
      const context = await browser.newContext(); const page = await context.newPage(); page.setDefaultTimeout(5000)
      const check = { mode, status: 'running' }; report.checks.push(check)
      try {
        if (mode === 'expired') await page.clock.install()
        await page.route('**/agents/*/registration', route => mode === 'read-error'
          ? route.fulfill({ status: 502, json: { code: 502 } })
          : route.fulfill({ json: {
          code: 0, data: { siteEnabled: mode !== 'site-off', agentEnabled: mode !== 'agent-off', generation: mode === 'rotated' ? 3 : 2, state: mode === 'registered' ? 'registered' : 'issued', controlOrigin: 'https://console.example.test' }
        } }))
        await page.goto(`http://127.0.0.1:${address.port}/tests/fixtures/tunnel-material.html`)
        await page.getByRole('button', { name: '打开合成材料', exact: true }).click()
        await page.waitForFunction(() => window.tunnelMaterialFixture?.snapshot().open && !window.tunnelMaterialFixture.snapshot().blank)
        await page.evaluate(() => window.tunnelMaterialFixture.retain())
        let result
        if (['expired', 'read-error', 'manual'].includes(mode)) {
          if (mode === 'expired') {
            await page.clock.fastForward(121000)
            await page.getByRole('status').filter({ hasText: '已过期' }).waitFor()
          } else {
            if (mode === 'manual') await page.evaluate(() => {
              Object.defineProperty(navigator, 'clipboard', { value: {
                writeText: async () => { throw new DOMException('Denied', 'NotAllowedError') }
              }, configurable: true })
            })
            await page.getByRole('button', { name: '复制注册码', exact: true }).click()
            if (mode === 'manual') {
              await page.getByRole('status').filter({ hasText: '手动复制' }).waitFor()
              assert.ok(await page.locator('dialog input').evaluate(input => document.activeElement === input &&
                input.selectionStart === 0 && input.selectionEnd === input.value.length && input.value.length > 0))
            } else await page.getByRole('status').filter({ hasText: '无法核对' }).waitFor()
          }
          const snapshot = await page.evaluate(() => window.tunnelMaterialFixture.snapshot())
          assert.equal(snapshot.copies, 0)
          assert.equal(snapshot.blank, mode === 'expired')
          await page.getByRole('button', { name: '关闭并清除' }).click()
          result = await page.evaluate(() => window.tunnelMaterialFixture.snapshot())
        } else if (['english', 'narrow'].includes(mode)) {
          const english = mode === 'english'
          await page.setViewportSize(english ? { width: 360, height: 640 } : { width: 320, height: 568 })
          if (english) await page.evaluate(async () => (await import('/src/starter/locale.js')).setLocale('en-US'))
          await page.getByRole('heading', { name: english ? 'Register Agent' : '注册 Agent', exact: true }).waitFor()
          const dialog = page.locator('dialog')
          assert.ok(await dialog.evaluate(element => element.scrollWidth <= element.clientWidth))
          assert.ok(await dialog.locator('textarea').evaluate(el => el.scrollHeight <= el.clientHeight + 1))
          for (const [name, text] of english
            ? [['Copy command', 'Command copied'], ['Copy code', 'Code copied'], ['Check registration', 'still valid']]
            : [['复制命令', '已复制命令'], ['复制注册码', '已复制注册码'], ['核对注册记录', '仍然有效']]) {
            const button = dialog.getByRole('button', { name, exact: true })
            await button.press('Enter')
            if (name !== 'Check registration' && name !== '核对注册记录') {
              await page.waitForFunction(n => window.tunnelMaterialFixture.snapshot().copies === n,
                ['Copy command', '复制命令'].includes(name) ? 1 : 2)
              await page.evaluate(() => window.tunnelMaterialFixture.resolveCopy())
            }
            const feedback = dialog.getByRole('status').filter({ hasText: text })
            await feedback.waitFor()
            assert.ok(await feedback.evaluate(element => {
              const rect = element.getBoundingClientRect(), modal = element.closest('dialog').getBoundingClientRect()
              return rect.top >= modal.top && rect.bottom <= modal.bottom + 1
            }))
            assert.ok(await button.evaluate(el => document.activeElement === el))
          }
          await page.keyboard.press('Escape')
          result = await page.evaluate(() => window.tunnelMaterialFixture.snapshot())
        } else if (['rotated', 'site-off', 'agent-off', 'checked', 'registered', 'late-copy'].includes(mode)) {
          await page.getByRole('button', { name: mode === 'checked' ? '核对注册记录' : '复制注册码' }).click()
          if (mode === 'late-copy') {
            await page.waitForFunction(() => window.tunnelMaterialFixture.snapshot().copies === 1)
            await page.evaluate(async () => { const f = window.tunnelMaterialFixture; f.close(); await f.resolveCopy() })
          } else {
            await page.getByRole('status').filter({ hasText: /已失效|仍然有效|已登记|站点已停用|设备已停用/ }).waitFor()
            const snapshot = await page.evaluate(() => window.tunnelMaterialFixture.snapshot())
            assert.equal(snapshot.copies, 0)
            assert.equal(snapshot.blank, mode !== 'checked')
            await page.getByRole('button', { name: '关闭并清除' }).click()
          }
          result = await page.evaluate(() => window.tunnelMaterialFixture.snapshot())
        } else if (mode === 'escape') {
          await page.keyboard.press('Escape'); result = await page.evaluate(() => window.tunnelMaterialFixture.snapshot())
        } else result = await page.evaluate(async mode => {
          const f = window.tunnelMaterialFixture
          if (mode === 'button') f.button('关闭并清除')
          if (mode === 'exposed') f.close()
          if (mode === 'cancel') f.cancel()
          if (mode === 'unmount') await f.unmount()
          if (['tenant', 'unavailable', 'session', 'permissions'].includes(mode)) f.transition(mode)
          if (mode === 'reopen') await f.reopen()
          if (mode === 'command') { f.button('复制命令'); f.close(); await f.resolveCopy() }
          const state = f.snapshot()
          if (mode !== 'unmount' && mode !== 'reopen') { const before = state.copies; f.exerciseHiddenActions(); state.hiddenActionsIgnored = f.snapshot().copies === before && f.snapshot().liveBlobs === 0 }
          return state
        }, mode)
        check.observed = result // Only booleans/counters, never material/DOM/text.
        if (mode === 'escape') assert.equal(result.cancelCleared, true)
        if (mode === 'reopen') { assert.equal(result.open, true); assert.equal(result.blank, false); assert.equal(result.modalPaused, true) }
        else { assert.equal(result.open, false); assert.equal(result.blank, true); assert.ok(result.clearEvents >= 1); assert.equal(result.modalPaused, false); assert.equal(result.liveBlobs, 0); if (['button', 'exposed', 'cancel', 'command', 'tenant', 'unavailable', 'session', 'permissions'].includes(mode)) assert.equal(result.hiddenActionsIgnored, true); if (['button', 'exposed', 'cancel', 'escape'].includes(mode)) assert.equal(result.invokerFocused, true) }
        check.status = 'passed'
      } catch (error) { check.status = 'failed'; throw error } finally { await context.close() }
    })
  }
})
