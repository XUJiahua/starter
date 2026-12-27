import assert from 'node:assert/strict'

const canonical = value => typeof value === 'string' && /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/.test(value)

export function registrationCommand(id, origin) {
  if (!canonical(id) || !origin?.startsWith('https://') || new URL(origin).origin !== origin) throw Error('approved control and instance required')
  return ['/release/starteredge', 'register', '-config', '/fixture/edge.json', '-instance', id, '-control-origin', origin, '-code-stdin']
}

// The startup gate is on a fresh per-start tmpfs. Publish its nonsecret,
// explicitly chosen UUID only after the stopped Agent has a valid credential.
export function startCommand(id) {
  if (!canonical(id)) throw Error('registered instance required')
  return ['sh', '-ec', 'set -C; printf %s "$1" > /tmp/start-agent.new; mv /tmp/start-agent.new /tmp/start-agent', 'start-agent', id]
}

// Only fixtures without the portal use the authenticated API response directly.
export function apiCode(material) {
  return 'se1.' + Buffer.from(JSON.stringify(material)).toString('base64url')
}

export async function registerAgent(h, ref, id, code) {
  const result = await h.resources.exec(ref, registrationCommand(id, h.c.origins.control), { input: code })
  assert.equal(JSON.parse(result).status, 'registered')
}

// Exercise both real copy actions. Never put the code in an assertion message,
// artifact, command line, browser screenshot or registration material file.
export async function copyRegistration(h, id, siteId, locale = 'zh-CN', registerBeforeClosing) {
  const english = locale === 'en-US'
  const {page, context} = h, origin = h.c.origins.control
  const dialog = page.locator('dialog.tunnel-material[open]')
  await dialog.getByRole('heading', {name: english ? 'Register Agent' : '注册 Agent', exact: true}).waitFor()
  await dialog.getByRole('combobox').selectOption('foreground')
  await context.grantPermissions(['clipboard-read','clipboard-write'], {origin})
  try {
    const command = dialog.getByRole('button', { name: english ? 'Copy command' : '复制命令', exact: true })
    await command.press('Enter')
    await dialog.getByRole('status').filter({hasText:english ? 'Command copied' : '已复制命令'}).waitFor()
    const valid = await page.evaluate(async expected => await navigator.clipboard.readText() === expected,
      './starteredge register -instance ' + id + " -control-origin '" + origin + "'")
    assert.ok(valid, 'registration command must contain only the expected identity and control origin')
    const copy = dialog.getByRole('button', { name: english ? 'Copy code' : '复制注册码', exact: true })
    await copy.press('Enter')
    await dialog.getByRole('status').filter({hasText:english ? 'Code copied' : '已复制注册码'}).waitFor()
    const code = await page.evaluate(() => navigator.clipboard.readText())
    let material
    try {
      if (code.length <= 2048 && /^se1\.[A-Za-z0-9_-]+$/.test(code)) material = JSON.parse(Buffer.from(code.slice(4),'base64url').toString())
    } catch { throw Error('invalid private registration code') }
    assert.ok(material?.controlOrigin === origin && material?.tenantId === 'alpha' &&
      material?.siteId === siteId && material?.agentId === id && Number.isSafeInteger(material?.generation),
      'unexpected registration binding')
    if (registerBeforeClosing) {
      await registerBeforeClosing(code)
      await dialog.getByRole('button', {name: '核对注册记录', exact: true}).press('Enter')
      await dialog.getByRole('status').filter({hasText: '中控已登记'}).waitFor()
      await page.locator('.tunnel-page').getByText(/注册记录：服务器注册已完成/).first().waitFor()
      assert.ok(await dialog.locator('input').evaluate(input => input.value === ''))
      return {generation:material.generation}
    }
    return {code, generation:material.generation}
  } finally {
    await page.evaluate(() => navigator.clipboard.writeText(''))
    await dialog.getByRole('button', {name:english ? 'Close and clear' : '关闭并清除',exact:true}).click()
    await dialog.waitFor({state:'hidden'})
    assert.ok(await page.locator('dialog.tunnel-material input').evaluate(el => el.value === ''))
  }
}
