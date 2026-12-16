import { provisioningObservationType, safeProvisioningObservation } from '../../../scripts/runtime-env/results.mjs'

// A bounded, read-only observer of one already-authorized synthetic test phase.
// No production imports/hooks, credentials, request bodies, or raw error text.
export function observeProvisioningNavigation(page) {
  const started = performance.now(), requests = [], snapshots = [], pending = [], seen = new WeakMap()
  let stopped = false, truncated = false, captureFailed = false, origin = ''
  const time = () => Math.min(90000, Math.max(0, Math.floor(performance.now() - started)))
  try { origin = new URL(page.url()).origin } catch { captureFailed = true }
  const onRequest = request => {
    try {
      const url = new URL(request.url())
      if (stopped || request.method() !== 'GET' || url.origin !== origin || url.pathname !== '/api/starter/tenants/alpha/projects') return
      if (requests.length === 8) { truncated = true; return }
      const row = { atMs: time(), endMs: null, status: null, outcome: 'pending' }
      requests.push(row); seen.set(request, row)
    } catch { captureFailed = true }
  }
  const onResponse = response => {
    try { const row = seen.get(response.request()); if (row && !stopped) { row.status = response.status(); row.outcome = 'response' } } catch { captureFailed = true }
  }
  const complete = (request, outcome) => { const row = seen.get(request); if (row && !stopped) { row.endMs = time(); row.outcome = outcome } }
  const onFinished = request => complete(request, 'finished'), onFailed = request => complete(request, 'transport-failed')
  const listeners = { request: onRequest, response: onResponse, requestfinished: onFinished, requestfailed: onFailed }
  for (const [event, listener] of Object.entries(listeners)) page.on(event, listener)

  function sample(point) {
    if (stopped || pending.length === 2) { truncated = true; return Promise.resolve() }
    const unknown = state => ({ point, atMs: time(), state, pathCategory: 'unknown', expectedTenant: null, documentReady: null, crudMounted: null, projectsHeading: null, contentInert: null, readBranchMounted: null, listBusy: null, emptyVisible: null, expectedSpaceSelected: null, visibleAlerts: null, alertsCapped: null, contextReady: null, viewCurrent: null, hasTenant: null, canRead: null, listReady: null })
    let timer
    const read = Promise.resolve().then(() => page.evaluate(() => {
      const visible = el => !!el && el.getClientRects().length > 0 && getComputedStyle(el).visibility !== 'hidden'
      const hash = location.hash.slice(1), split = hash.indexOf('?'), path = split < 0 ? hash : hash.slice(0, split)
      const categories = { '/starter/projects': 'projects', '/starter/account': 'account', '/login': 'login', '/change-password': 'first-password', '/starter': 'home' }
      const tenant = new URLSearchParams(split < 0 ? '' : hash.slice(split + 1)).getAll('tenant')
      const crud = document.querySelector('.starter-crud'), data = crud?.querySelector('.starter-data'), alerts = [...document.querySelectorAll('[role="alert"]')].filter(visible)
      return {
        pathCategory: Object.hasOwn(categories, path) ? categories[path] : 'other', expectedTenant: tenant.length === 1 && tenant[0] === 'alpha', documentReady: document.readyState === 'complete',
        crudMounted: visible(crud), projectsHeading: visible(crud) && crud.querySelector('.starter-page-header h1')?.textContent?.trim() === '项目管理', contentInert: crud ? !!crud.closest('[inert]') : null,
        readBranchMounted: visible(crud?.querySelector('.starter-crud-list')), listBusy: data ? data.getAttribute('aria-busy') === 'true' : null,
        emptyVisible: visible(crud?.querySelector('.starter-empty[data-state="empty"]')), expectedSpaceSelected: document.querySelector('.tenant-select')?.value === 'alpha', visibleAlerts: Math.min(alerts.length, 8), alertsCapped: alerts.length > 8,
        contextReady: null, viewCurrent: null, hasTenant: null, canRead: null, listReady: null
      }
    })).then(value => ({ point, atMs: time(), state: 'observed', ...value }), () => unknown('unavailable'))
    // Start concurrently with the original assertion; no readiness wait, sleep,
    // navigation, refresh or write is inserted before its unchanged5s window.
    const task = Promise.race([read, new Promise(resolve => { timer = setTimeout(() => resolve(unknown('timeout')), 250) })])
      .then(value => { snapshots.push(value) }).finally(() => clearTimeout(timer))
    pending.push(task)
    return task
  }
  async function finish(testInfo) {
    if (stopped) return
    stopped = true
    let cleanup = 'detached'
    for (const [event, listener] of Object.entries(listeners)) { try { page.off(event, listener) } catch { cleanup = 'incomplete' } }
    try {
      await Promise.all(pending)
      const value = safeProvisioningObservation({ format: provisioningObservationType, phase: 'post-grant', snapshots, requests, truncated, captureFailed, cleanup }) || { format: provisioningObservationType, phase: 'post-grant', snapshots: [], requests: [], truncated: true, captureFailed: true, cleanup }
      testInfo.annotations.push({ type: provisioningObservationType, description: JSON.stringify(value) })
    } catch { /* Observation can never replace an original test error. */ }
  }
  return { sample, finish }
}
