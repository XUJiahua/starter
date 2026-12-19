// Real three-RP Keycloak 26.8.3 unified logout journey on a disposable owned
// tunnel fixture. No host/fixture-CA bypass; no P4/restricted path.
import assert from 'node:assert/strict'
import {realmOperator} from './tunnel-keycloak-actions.mjs'
import {acceptJITPersona} from './tunnel-personas.mjs'
import {waitForTunnelControlCallback} from './tunnel-login.mjs'
import {humanRequest} from './tunnel-local.mjs'

const projects = '/api/starter/tenants/alpha/projects'

function observe(context, issuer) {
  let passwordPosts = 0, otpPosts = 0
  const logoutNavigations = [], callbacks = []
  function listener(r) {
    const u = new URL(r.url())
    if (u.href.startsWith(issuer + '/login-actions/') && r.method() === 'POST') {
      const form = new URLSearchParams(r.postData() || '')
      if (form.has('password')) passwordPosts++
      if (form.has('otp')) otpPosts++
    }
    if (r.isNavigationRequest() && u.origin === new URL(issuer).origin && u.pathname.endsWith('/protocol/openid-connect/logout')) {
      logoutNavigations.push({ url: u.href, params: Object.fromEntries(u.searchParams.entries()) })
    }
    if (r.isNavigationRequest() && u.pathname === '/api/starter/auth/logout/callback') {
      callbacks.push({ origin: u.origin, state: u.searchParams.get('state') || '', query: [...u.searchParams.keys()] })
    }
  }
  context.on('request', listener)
  return {
    summary() { return { passwordPosts, otpPosts, logoutNavigations: logoutNavigations.map(v => ({ host: new URL(v.url).host, path: new URL(v.url).pathname, clientId: v.params.client_id || null, hasState: Boolean(v.params.state), hasIdTokenHint: Object.hasOwn(v.params, 'id_token_hint'), postLogoutRedirectUri: v.params.post_logout_redirect_uri || null, unknownParams: Object.keys(v.params).filter(k => !['client_id', 'post_logout_redirect_uri', 'state'].includes(k)) })), callbacks } },
    close() { context.off('request', listener) }
  }
}

async function freshSignIn(h, key, page) {
  await h.checkpoint('fresh-' + key + '-goto')
  await page.goto(h.c.origins[key] + '/')
  await h.checkpoint('fresh-' + key + '-button')
  const button = page.getByRole('button', { name: '使用 本任务 Keycloak 登录', exact: true })
  await button.waitFor()
  await button.click()
  // Fresh control login already established a new realm SSO session, so A/B use
  // that native SSO session and return directly. If the OP presents its native
  // credential form instead, fill it explicitly (no fabricated credential).
  const loginForm = page.locator('#username')
  const appReady = page.waitForURL(u => u.origin === h.c.origins[key] && !u.pathname.includes('/callback') && !u.hash.startsWith('#/login'), { timeout: 10000 })
  await Promise.race([loginForm.waitFor({ state: 'visible', timeout: 10000 }), appReady])
  await h.checkpoint('fresh-' + key + '-callback')
  if (await loginForm.isVisible().catch(() => false)) {
    await loginForm.fill(h.c.people.alice.username)
    await page.locator('#password').fill(h.c.people.alice.password)
    await page.locator('#kc-login').click()
  }
  await waitForTunnelControlCallback(page, h.c.origins[key])
  await h.checkpoint('fresh-' + key + '-accept')
  page.markAuthenticated?.()
  return acceptJITPersona(h, key, 'alice', page, { readOnly: key === 'b' })
}

function remainingMs(me) {
  const expiry = me?.body?.data?.externalSession?.expiresAt
  return expiry ? Math.max(0, Date.parse(expiry) - Date.now()) : null
}

async function openUnifiedLogout(page, key, expectedClientId, origins) {
  await page.locator('.account-trigger').click()
  const unified = page.getByRole('button', { name: '统一退出（退出身份提供方）', exact: true })
  await unified.waitFor()
  await unified.click()
  await page.waitForURL(u => u.origin === new URL(origins.idp).origin && u.pathname.endsWith('/protocol/openid-connect/logout'))
  const url = new URL(page.url())
  const q = url.searchParams
  assert.equal(q.get('client_id'), expectedClientId)
  assert.equal(q.get('post_logout_redirect_uri'), origins[key] + '/api/starter/auth/logout/callback')
  assert.ok(q.get('state') && q.get('state').length === 43)
  assert.ok(!q.has('id_token_hint'))
  assert.equal(q.size, 3)
  // The OP must serve its native logout confirmation page, not a Starter relay.
  const confirm = page.locator('form[action*="logout-confirm"] button[type="submit"], #kc-logout, form[action*="/logout"] button[type="submit"]').first()
  await confirm.waitFor()
  return { url: url.href, state: q.get('state') }
}

export async function unifiedLogoutThreeRP(h) {
  const origins = h.c.origins
  const log = observe(h.context, h.c.issuer)
  const pages = {}
  try {
    await h.login()
    await h.seedEdges()
    for (const key of ['a', 'b']) {
      await h.checkpoint('unified-login-' + key)
      pages[key] = await h.launch(key, false)
      await pages[key].getByRole('button', { name: '使用 本任务 Keycloak 登录', exact: true }).click()
      await waitForTunnelControlCallback(pages[key], origins[key])
      pages[key].markAuthenticated()
      await acceptJITPersona(h, key, 'alice', pages[key], { readOnly: key === 'b' })
    }
    const meA = await humanRequest(pages.a, '/api/starter/me')
    const meB = await humanRequest(pages.b, '/api/starter/me')
    const meControl = await humanRequest(h.page, '/api/starter/me')
    for (const [key, me] of [['a', meA], ['b', meB], ['control', meControl]]) {
      assert.equal(me.status, 200, key + ' me')
      assert.equal(me.body.data.externalSession.unifiedLogoutAvailable, true, key + ' unified availability')
    }
    assert.equal((await humanRequest(pages.a, projects, 'POST', { title: 'Unified A' })).status, 200)
    assert.equal((await humanRequest(pages.b, projects, 'POST', { title: 'Unified B rejected' })).status, 403)
    const beforeRemaining = { a: remainingMs(meA), b: remainingMs(meB), control: remainingMs(meControl) }
    const request = await realmOperator(h)
    const subjectPath = '/users/' + h.c.people.alice.sub
    const sessionsBefore = await request(subjectPath + '/sessions')
    assert.equal(sessionsBefore.status, 200)
    assert.ok(sessionsBefore.body.length >= 1, 'Keycloak SSO session before unified logout')

    // Start unified logout, then abandon at the native IdP confirmation page:
    // local Starter session must remain intact and no success logout occurs.
    await h.checkpoint('unified-logout-start-abandon')
    const first = await openUnifiedLogout(pages.a, 'a', h.c.clients.a.clientId, origins)
    await pages.a.goto(origins.a + '/')
    assert.equal((await humanRequest(pages.a, '/api/starter/me')).status, 200)
    // Restart unified logout: new state supersedes old; confirm native KC logout.
    await h.checkpoint('unified-logout-start-confirm')
    const second = await openUnifiedLogout(pages.a, 'a', h.c.clients.a.clientId, origins)
    assert.notEqual(first.state, second.state)
    await pages.a.locator('form[action*="logout-confirm"] button[type="submit"], #kc-logout, form[action*="/logout"] button[type="submit"]').first().click()
    await h.checkpoint('unified-logout-return')
    let step
    try {
      step = await pages.a.waitForFunction(() => {
        const u = new URL(location.href)
        if (u.hash.startsWith('#/login') && u.hash.includes('loggedOut=1')) return 'done'
        if (u.hash.startsWith('#/login') && u.hash.includes('logout=failed')) return 'failed'
        const link = [...document.querySelectorAll('a[href]')].find(a => a.href.includes('/api/starter/auth/logout/callback'))
        if (link) return 'continue'
        return false
      }, null, { timeout: 30000 })
    } catch (error) {
      const u = new URL(pages.a.url())
      throw new Error('unified logout did not return: origin=' + u.origin + ' path=' + u.pathname + ' queryKeys=' + [...u.searchParams.keys()].join(',') + ' hash=' + u.hash + ' callbacks=' + JSON.stringify(log.summary().callbacks))
    }
    const state = await step.jsonValue()
    if (state === 'continue') {
      // Keycloak's native post-logout info page may require its explicit continue link.
      for (const p of [pages.a]) await p.locator('a[href*="/api/starter/auth/logout/callback"]').first().click()
      await pages.a.waitForURL(u => u.origin === new URL(origins.a).origin && u.hash.startsWith('#/login') && (u.hash.includes('loggedOut=1') || u.hash.includes('logout=failed')), { timeout: 30000 })
    }
    const finalUrl = new URL(pages.a.url())
    if (!finalUrl.hash.includes('loggedOut=1')) {
      throw new Error('unified logout returned failure: hash=' + finalUrl.hash + ' callbacks=' + JSON.stringify(log.summary().callbacks))
    }
    // The fixed callback 302 landed at /#/login?loggedOut=1. When the RP is
    // reachable directly, the SPA renders the fixed unified-logout notice; when
    // the edge origin is behind the control gateway, ending IdP SSO makes the
    // gateway deny the subsequent app shell/static request with its fixed 401
    // sign-in message. Record which actual landing occurred without faking an
    // app login page behind an inactive SSO.
    let returnLanding
    try {
      returnLanding = await pages.a.waitForFunction(() => {
        const notice = [...document.querySelectorAll('main p[role="status"]')].some(p => /统一退出|本地会话/.test(p.textContent || ''))
        if (notice) return 'app-login-notice'
        const body = document.body?.innerText || ''
        if (body.includes('sign in through the control console')) return 'gateway-401'
        if (body.includes('application unavailable')) return 'gateway-unavailable'
        return false
      }, null, { timeout: 10000 })
    } catch (error) {
      const body = await pages.a.locator('body').innerText().catch(() => '')
      throw new Error('unified logout landing unrecognized: url=' + pages.a.url() + ' body=' + JSON.stringify(body.slice(0, 300)))
    }
    const returnKind = await returnLanding.jsonValue()
    if (returnKind === 'app-login-notice') {
      const notice = await pages.a.locator('main p[role="status"]').allTextContents()
      assert.ok(notice.some(text => text.includes('统一退出') || text.includes('本地会话')), 'fixed unified logout return notice')
    }
    assert.equal((await humanRequest(pages.a, '/api/starter/me')).status, 401)
    const sessionsAfter = await request(subjectPath + '/sessions')
    assert.equal(sessionsAfter.status, 200)
    assert.equal(sessionsAfter.body.length, 0, 'Keycloak user sessions after unified logout')

    // Other RP existing sessions: record actual next-request result/remaining
    // validity (no backchannel push exists; local logout is a separate action).
    const bAfter = await humanRequest(pages.b, '/api/starter/me')
    const controlAfter = await humanRequest(h.page, '/api/starter/me')
    const residual = {
      b: { status: bAfter.status, remainingMs: bAfter.status === 200 ? remainingMs(bAfter) : 0 },
      control: { status: controlAfter.status, remainingMs: controlAfter.status === 200 ? remainingMs(controlAfter) : 0 }
    }
    assert.ok([401, 200].includes(bAfter.status) && [401, 200].includes(controlAfter.status))
    // Explicit local logout of any still-live other RP sessions is a separate action.
    if (bAfter.status === 200) assert.equal((await humanRequest(pages.b, '/api/starter/auth/logout', 'POST')).status, 200)
    if (controlAfter.status === 200) assert.equal((await humanRequest(h.page, '/api/starter/auth/logout', 'POST')).status, 200)

    // Re-entry requires fresh native Keycloak authentication for all three RPs.
    // Edge origins are reached through the control gateway, so obtain fresh
    // control login and explicit new entry tickets before each native login.
    await h.checkpoint('unified-relogin-control')
    await h.login()
    await h.checkpoint('unified-relogin-control-ready')
    for (const key of ['a', 'b']) {
      await h.checkpoint('unified-relogin-' + key + '-launch')
      pages[key] = await h.launch(key, false)
      await h.checkpoint('unified-relogin-' + key + '-signin')
      await freshSignIn(h, key, pages[key])
      await h.checkpoint('unified-relogin-' + key + '-ready')
    }
    assert.equal((await humanRequest(pages.a, projects, 'POST', { title: 'Unified A after relogin' })).status, 200)
    assert.equal((await humanRequest(pages.b, projects, 'POST', { title: 'Unified B rejected after relogin' })).status, 403)
    for (const [key, page] of [['a', pages.a], ['b', pages.b], ['control', h.page]]) {
      assert.equal((await humanRequest(page, '/api/starter/me')).status, 200, key + ' reauth me')
    }
    const observer = log.summary()
    assert.ok(observer.logoutNavigations.length >= 2)
    assert.ok(observer.logoutNavigations.every(v => v.unknownParams.length === 0 && !v.hasIdTokenHint && v.hasState))
    assert.ok(observer.callbacks.length >= 1 && observer.callbacks.every(v => v.query.length === 1 && v.query[0] === 'state'))
    assert.ok(observer.passwordPosts >= 2)
    h.steps.push({
      step: 'three-RP RP-initiated unified logout: native KC confirm, abandoned start keeps local session, reinitiated old state superseded, KC user sessions 0, other RP residual validity observed, fresh native control auth then realm SSO A/B and permissions preserved',
      passed: true,
      beforeRemainingMs: beforeRemaining,
      afterNextRequest: residual,
      keycloakSessionsBefore: sessionsBefore.body.length,
      keycloakSessionsAfter: sessionsAfter.body.length,
      unifiedLogoutReturnLanding: returnKind,
      log: observer
    })
  } finally {
    log.close()
  }
}
