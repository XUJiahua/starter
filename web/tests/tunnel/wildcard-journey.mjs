import { strict as assert } from 'node:assert'
import { readFileSync } from 'node:fs'
import { chromium } from '@playwright/test'

const { urls, suffix, address, pin } = JSON.parse(readFileSync(0, 'utf8'))
let browser, stage = 'start'
try {
  const origins = urls.map(value => new URL(value).origin)
  assert.notEqual(origins[0], origins[1])
  for (const origin of origins) assert(origin.endsWith('.' + suffix))
  browser = await chromium.launch({
    executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE || undefined,
    args: ['--no-proxy-server', '--host-resolver-rules=MAP *.' + suffix + ' ' + address, '--ignore-certificate-errors-spki-list=' + pin]
  })
  const context = await browser.newContext()
  context.setDefaultTimeout(5000)
  for (const [index, name] of ['A', 'B'].entries()) {
    stage = 'entry-' + name
    const page = await context.newPage()
    const response = await page.goto(urls[index])
    assert.equal(response.status(), 200)
    assert.equal(page.url(), origins[index] + '/')
    assert.equal(await page.title(), name)
    stage = 'cookie-' + name
    const cookies = await context.cookies(origins[index])
    const gateway = cookies.filter(c => c.name === '__Host-starter_gateway')
    assert.equal(gateway.length, 1)
    assert(gateway[0].secure && gateway[0].httpOnly && gateway[0].path === '/')
    assert.equal(gateway[0].domain, new URL(page.url()).hostname)
    assert.equal(cookies.some(c => c.name === 'x'), name === 'A')
    assert.equal(await page.evaluate(() => fetch('/cookies').then(r => r.text())), name === 'A' ? 'x=1' : '')
    stage = 'sse-' + name
    const event = await page.evaluate(() => new Promise((resolve, reject) => {
      const source = new EventSource('/events')
      source.onmessage = e => { source.close(); resolve(e.data) }
      source.onerror = () => { source.close(); reject(new Error('SSE')) }
    }))
    assert.equal(event, name)
    stage = 'websocket-' + name
    const echo = await page.evaluate(() => new Promise((resolve, reject) => {
      const socket = new WebSocket('wss://' + window.location.host + '/socket')
      socket.onopen = () => socket.send('ping')
      socket.onmessage = e => { socket.close(); resolve(e.data) }
      socket.onerror = () => reject(new Error('WebSocket'))
    }))
    assert.equal(echo, name + ':ping')
  }
  stage = 'host-only'
  const saved = (await context.cookies()).filter(c => c.name === 'x')
  assert.equal(saved.length, 1)
  assert.equal(saved[0].domain, new URL(urls[0]).hostname)
  assert(saved[0].secure && saved[0].httpOnly)
} catch {
  // Playwright exceptions may include a single-use entry URL or cookies.
  process.stderr.write('Wildcard browser failed at ' + stage + '\n')
  process.exitCode = 1
} finally {
  await browser?.close()
}
