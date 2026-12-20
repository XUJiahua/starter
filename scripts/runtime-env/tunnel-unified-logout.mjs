// Real three-RP Keycloak 26.8.3 unified logout journey on a disposable owned
// tunnel fixture. No host/fixture-CA bypass; no P4/restricted path.
import assert from 'node:assert/strict'
import {realmOperator} from './tunnel-keycloak-actions.mjs'
import {acceptJITPersona} from './tunnel-personas.mjs'
import {waitForTunnelControlCallback} from './tunnel-login.mjs'
import {humanRequest} from './tunnel-local.mjs'
import {operatorRPRequest} from './tunnel-rp-operator.mjs'

const projects = '/api/starter/tenants/alpha/projects'

export function createLogoutObserver(context, issuer, origins = {}) {
  const issuerOrigin = new URL(issuer).origin
  const originKeys = Object.fromEntries(Object.entries(origins).map(([key, value]) => [key, new URL(value).origin]))
  const expectedCallbacks = new Set(Object.entries(originKeys).filter(([key]) => key !== 'idp').map(([, origin]) => origin + '/api/starter/auth/logout/callback'))
  const originKey = origin => Object.entries(originKeys).find(([, value]) => value === origin)?.[0] || 'other'
  let passwordPosts = 0, otpPosts = 0
  const logoutNavigations = [], callbacks = []
  function listener(r) {
    const u = new URL(r.url())
    if (u.href.startsWith(issuer + '/login-actions/') && r.method() === 'POST') {
      const form = new URLSearchParams(r.postData() || '')
      if (form.has('password')) passwordPosts++
      if (form.has('otp')) otpPosts++
    }
    if (r.isNavigationRequest() && u.origin === issuerOrigin && u.pathname.endsWith('/protocol/openid-connect/logout')) {
      const q = u.searchParams
      logoutNavigations.push({
        origin: originKey(u.origin),
        path: 'protocol/openid-connect/logout',
        hasClientId: q.has('client_id'),
        hasState: q.has('state'),
        stateLength: (q.get('state') || '').length,
        hasIdTokenHint: q.has('id_token_hint'),
        hasPostLogoutRedirectUri: q.has('post_logout_redirect_uri'),
        postLogoutRedirectUriMatches: expectedCallbacks.has(q.get('post_logout_redirect_uri') || ''),
        queryParamCount: [...q.keys()].length,
        unknownParamCount: [...q.keys()].filter(k => !['client_id', 'post_logout_redirect_uri', 'state'].includes(k)).length
      })
    }
    if (r.isNavigationRequest() && u.pathname === '/api/starter/auth/logout/callback') {
      const q = u.searchParams
      const unknown = [...q.keys()].filter(k => k !== 'state')
      callbacks.push({
        origin: originKey(u.origin),
        path: 'logout-callback',
        hasState: q.has('state'),
        stateLength: (q.get('state') || '').length,
        hasIdTokenHint: q.has('id_token_hint'),
        queryKeys: [...q.keys()].filter(k => k === 'state'),
        queryParamCount: [...q.keys()].length,
        unknownQueryCount: unknown.length
      })
    }
  }
  context.on('request', listener)
  return {
    summary() {
      return {
        passwordPosts,
        otpPosts,
        logoutNavigations: logoutNavigations.map(v => ({ ...v })),
        callbacks: callbacks.map(v => ({ ...v, queryKeys: [...v.queryKeys] }))
      }
    },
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

export function remainingMs(me) {
  const expiry = me?.body?.data?.externalSession?.expiresAt
  if (typeof expiry !== 'string' || !expiry) return null
  const at = Date.parse(expiry)
  if (!Number.isFinite(at)) return null
  const remaining = at - Date.now()
  return Number.isFinite(remaining) ? Math.max(0, remaining) : null
}

// Called by the real three-RP case after saving finite observations. Unknown,
// transport, no-cookie, invalid-body, unexpected-status and invalid-expiry
// outcomes must fail this gate instead of producing a green full case.
export function assertResidualComplete(residual) {
  const b = residual?.bDirect
  assert.equal(residual?.residualUnobserved, false, 'direct B RP seam must be observed')
  assert.equal(b?.requestPath, 'owned-rp-direct-tls-ca-sni-host')
  assert.equal(b?.reachedRp, true, 'direct B RP must reach the owned RP')
  assert.equal(b?.ownedTlsPeer, true, 'direct B RP must verify the owned TLS peer')
  assert.ok(b?.status === 200 || b?.status === 401, 'direct B RP status must be observed 200 or 401')
  if (b.status === 200) {
    assert.equal(b.error, null, 'direct B RP 200 must not report an error')
    assert.ok(typeof b.remainingMs === 'number' && Number.isFinite(b.remainingMs) && b.remainingMs >= 0, 'direct B RP 200 requires finite nonnegative remaining expiry')
  } else {
    assert.equal(b.error, 'rp-unauthenticated', 'direct B RP 401 must be the owned RP unauthenticated result')
    assert.equal(b.remainingMs, null, 'direct B RP 401 must not invent remaining validity')
  }
  for (const [name, gateway] of [['aGateway', residual?.aGateway], ['bGateway', residual?.bGateway]]) {
    assert.equal(gateway?.requestPath, 'control-gateway', name + ' path')
    assert.ok(gateway?.status === 200 || gateway?.status === 401, name + ' status must be observed 200 or 401')
    if (gateway.gatewayRejected) {
      assert.equal(gateway.status, 401, name + ' gateway rejection must be 401')
      assert.equal(gateway.reachedRp, false, name + ' gateway rejection reachedRp false')
      assert.equal(gateway.error, 'gateway-rejected', name + ' gateway rejection error')
      assert.equal(gateway.remainingMs, null, name + ' gateway rejection has no RP remaining')
    } else {
      assert.notEqual(gateway.reachedRp, false, name + ' gateway-forwarded 200 cannot be marked reachedRp false')
      if (gateway.status === 200) {
        assert.ok(typeof gateway.remainingMs === 'number' && Number.isFinite(gateway.remainingMs) && gateway.remainingMs >= 0, name + ' gateway-forwarded 200 requires finite nonnegative remaining')
      } else {
        assert.equal(gateway.remainingMs, null, name + ' gateway 401 cannot invent remaining')
      }
    }
  }
  const c = residual?.control
  assert.equal(c?.requestPath, 'console-rp-direct')
  assert.equal(c?.reachedRp, true, 'control RP direct request must reach the console RP')
  assert.ok(c?.status === 200 || c?.status === 401, 'control RP direct status must be 200 or 401')
  if (c.status === 200) {
    assert.equal(c.error, null, 'control RP 200 must not report an error')
    assert.ok(typeof c.remainingMs === 'number' && Number.isFinite(c.remainingMs) && c.remainingMs >= 0, 'control RP 200 requires finite nonnegative remaining expiry')
  } else {
    assert.equal(c.error, 'rp-unauthenticated', 'control RP 401 must be direct RP unauthenticated')
    assert.equal(c.remainingMs, null, 'control RP 401 must not invent remaining validity')
  }
}

async function openUnifiedLogout(page, key, expectedClientId, origins) {
  await page.locator('.account-trigger').click()
  const unified = page.getByRole('button', { name: '统一退出（退出身份提供方）', exact: true })
  await unified.waitFor()
  try { await unified.click() } catch { throw new Error('unified logout initiation did not navigate') }
  try {
    await page.waitForURL(u => u.origin === new URL(origins.idp).origin && u.pathname.endsWith('/protocol/openid-connect/logout'))
  } catch {
    throw new Error('unified logout did not reach native IdP confirmation')
  }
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
  return { state: q.get('state') }
}

export async function unifiedLogoutThreeRP(h) {
  const origins = h.c.origins
  const log = createLogoutObserver(h.context, h.c.issuer, origins)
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
    assert.equal(first.state === second.state, false, 'reinitiated logout state differs')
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
      throw new Error('unified logout did not return; callbacks=' + JSON.stringify(log.summary().callbacks))
    }
    const state = await step.jsonValue()
    if (state === 'continue') {
      // Keycloak's native post-logout info page may require its explicit continue link.
      for (const p of [pages.a]) await p.locator('a[href*="/api/starter/auth/logout/callback"]').first().click()
      try {
        await pages.a.waitForURL(u => u.origin === new URL(origins.a).origin && u.hash.startsWith('#/login') && (u.hash.includes('loggedOut=1') || u.hash.includes('logout=failed')), { timeout: 30000 })
      } catch {
        throw new Error('unified logout callback did not return fixed login route')
      }
    }
    const finalUrl = new URL(pages.a.url())
    if (!finalUrl.hash.includes('loggedOut=1')) {
      throw new Error('unified logout returned failure; callbacks=' + JSON.stringify(log.summary().callbacks))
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
      throw new Error('unified logout landing unrecognized; callbacks=' + JSON.stringify(log.summary().callbacks))
    }
    const returnKind = await returnLanding.jsonValue()
    if (returnKind === 'app-login-notice') {
      const notice = await pages.a.locator('main p[role="status"]').allTextContents()
      assert.ok(notice.some(text => text.includes('统一退出') || text.includes('本地会话')), 'fixed unified logout return notice')
    }
    const aAfter = await humanRequest(pages.a, '/api/starter/me')
    assert.equal(aAfter.status, 401)
    const sessionsAfter = await request(subjectPath + '/sessions')
    assert.equal(sessionsAfter.status, 200)
    assert.equal(sessionsAfter.body.length, 0, 'Keycloak user sessions after unified logout')

    // Residual observation before h.login clears cookies. The edge B request
    // through the control gateway can be rejected before B RP; record that
    // separately from the direct owned-RP TLS request (CA/SNI/Host/real service)
    // and from the console RP direct request. Raw B cookie stays in memory only.
    const bGatewayAfter = await humanRequest(pages.b, '/api/starter/me')
    const controlAfter = await humanRequest(h.page, '/api/starter/me')
    const bCookies = await h.context.cookies(origins.b)
    const bSession = bCookies.find(cookie => cookie.name === '__Host-starter_oidc')
    let bDirect
    if (!bSession) {
      bDirect = { reachedRp: false, ownedTlsPeer: false, status: null, remainingMs: null, error: 'rp-cookie-absent' }
    } else {
      const direct = await operatorRPRequest(h.resources, { key: 'b', path: '/api/starter/me', cookie: '__Host-starter_oidc=' + bSession.value, origins })
      const directRemaining = direct.reachedRp && direct.ownedTlsPeer && direct.status === 200 ? remainingMs({ body: direct.body }) : null
      bDirect = {
        reachedRp: direct.reachedRp === true,
        ownedTlsPeer: direct.ownedTlsPeer === true,
        status: direct.reachedRp ? direct.status : null,
        remainingMs: directRemaining,
        error: direct.reachedRp ? (direct.status === 200 ? null : direct.status === 401 ? 'rp-unauthenticated' : 'rp-unexpected-status') : (direct.error || 'rp-unobserved'),
        ...(direct.reachedRp && direct.status === 200 ? { unifiedLogoutAvailable: Boolean(direct.body?.data?.externalSession?.unifiedLogoutAvailable) } : {})
      }
    }
    const gatewayObservation = body => {
      const rejected = body.status === 401 && typeof body.body?.text === 'string' && body.body.text.includes('sign in through the control console')
      return { requestPath: 'control-gateway', reachedRp: rejected ? false : null, gatewayRejected: rejected, status: body.status, remainingMs: body.status === 200 ? remainingMs(body) : null, error: rejected ? 'gateway-rejected' : body.status === 200 ? 'gateway-forwarded-200' : 'gateway-status-unclassified' }
    }
    const residual = {
      aGateway: gatewayObservation(aAfter),
      bGateway: gatewayObservation(bGatewayAfter),
      bDirect: { requestPath: 'owned-rp-direct-tls-ca-sni-host', ...bDirect },
      control: { requestPath: 'console-rp-direct', reachedRp: [200, 401].includes(controlAfter.status), status: controlAfter.status, remainingMs: controlAfter.status === 200 ? remainingMs(controlAfter) : null, error: controlAfter.status === 200 ? null : 'rp-unauthenticated' },
      residualUnobserved: bDirect.reachedRp !== true || bDirect.ownedTlsPeer !== true
    }
    assert.ok([401, 200].includes(aAfter.status) && [401, 200].includes(bGatewayAfter.status) && [401, 200].includes(controlAfter.status))
    h.steps.push({
      step: 'three-RP unified logout finite residual observation (partial, pre-assertion)',
      passed: false,
      partial: true,
      beforeRemainingMs: beforeRemaining,
      afterNextRequest: residual,
      residualUnobserved: residual.residualUnobserved,
      keycloakSessionsBefore: sessionsBefore.body.length,
      keycloakSessionsAfter: sessionsAfter.body.length
    })
    assertResidualComplete(residual)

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
    assert.ok(observer.logoutNavigations.every(v => v.unknownParamCount === 0 && !v.hasIdTokenHint && v.hasState && v.hasClientId && v.postLogoutRedirectUriMatches))
    assert.ok(observer.callbacks.length >= 1 && observer.callbacks.every(v => v.hasState && v.stateLength === 43 && v.queryKeys.length === 1 && v.queryKeys[0] === 'state' && v.unknownQueryCount === 0))
    assert.ok(observer.passwordPosts >= 2)
    h.steps.push({
      step: 'three-RP RP-initiated unified logout: native KC confirm, abandoned start keeps local session, reinitiated old state superseded, KC user sessions 0, other RP residual observed directly/gateway-separately or marked unobserved, fresh native control auth then realm SSO A/B and permissions preserved',
      passed: true,
      beforeRemainingMs: beforeRemaining,
      afterNextRequest: residual,
      residualUnobserved: residual.residualUnobserved,
      keycloakSessionsBefore: sessionsBefore.body.length,
      keycloakSessionsAfter: sessionsAfter.body.length,
      unifiedLogoutReturnLanding: returnKind,
      log: observer
    })
  } finally {
    log.close()
  }
}
