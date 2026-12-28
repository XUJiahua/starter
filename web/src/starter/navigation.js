import { watch } from 'vue'
import { t } from './locale'
import { session } from './session'
import { ElMessageBox } from 'element-plus'
import { application, chooseTenant, commitNavigation, refreshContext } from './context'
import { pages } from './modules'
import { allowedTabs, canEnter } from './modules/registry'
import { discardOptions, pauseForModal } from './presentation'
let navigationSeq = 0
let pendingNotice = ''
let confirmation = null
let cancelConfirmation = null
const proposals = new WeakMap()
export const requestNavigation = (router, location) => router.push(location)
function confirmNavigation() {
  if (confirmation) return confirmation
  const release = pauseForModal()
  const pending = Promise.race([
    ElMessageBox.confirm(t('nav.unsaved'), t('nav.leaveTitle'), discardOptions({ confirmButtonText: t('nav.leave'), cancelButtonText: t('nav.continue'), closeOnHashChange: false })),
    new Promise((_, reject) => { cancelConfirmation = () => reject(new Error('视图已失效')) })
  ]).finally(() => { release(); if (confirmation === pending) { confirmation = null; cancelConfirmation = null } })
  confirmation = pending
  return pending
}
export function cancelNavigationConfirmation() {
  if (cancelConfirmation) { navigationSeq++; cancelConfirmation() }
  confirmation = null; cancelConfirmation = null
  ElMessageBox.close()
}
// Remove open-page tabs whose page the confirmed context no longer allows (permission or tenant loss).
export function pruneApplicationTabs(router, context = application.context) {
  application.tabs = allowedTabs(application.tabs, pages, context, (path) => router.resolve(path).name)
}
// A tab is a reusable destination. Saving, selecting and closing it must all
// use the same address without the one-shot account link callback.
export function applicationTabPath(router, route) {
  if (route.name !== 'StarterAccount' || route.query.link !== 'ready') return route.fullPath
  return router.resolve({ path: route.path, query: { ...route.query, link: undefined } }).fullPath
}
export function installApplicationNavigation(router) {
  watch([
    () => application.context?.capabilities.fingerprint,
    () => application.context?.capabilities.enabledModules.join(',')
  ], ([now], [before]) => { if (before && now) pruneApplicationTabs(router) })
  router.beforeEach(async (to) => {
    // A notice belongs only to the redirect it announced; every other navigation starts clean.
    if (!to.redirectedFrom) pendingNotice = ''
    if (to.name === 'ChangePassword' && !session.firstPasswordCondition()) {
      return { name: application.context && session.credentialsCurrent() ? 'StarterAccount' : 'Login', replace: true }
    }
    if (!to.meta.starterBusiness && !application.location) return true
    const seq = ++navigationSeq
    if (to.meta.starterBusiness && (!application.context || session.state.status !== 'ready')) {
      try { await refreshContext() }
      catch {
        if (session.state.status === 'expired') return { name: 'Login', query: { redirect: to.fullPath } }
        // On first entry mount just the recovery shell. Keep an existing page
        // at its last confirmed location if a later navigation cannot be checked.
        return !application.context
      }
    }
    const tenant = to.meta.starterBusiness ? chooseTenant(to) : ''
    if (to.meta.starterBusiness && to.query.tenant !== undefined && to.query.tenant !== tenant) {
      // Say so instead of silently switching; the redirect happens before any page request.
      if (typeof to.query.tenant === 'string' && to.query.tenant) {
        const requested = to.query.tenant.slice(0, 100)
        const actual = application.context?.capabilities.spaces.find(space => tenant ? space.tenantId === tenant : space.kind === 'platform')?.displayName
        // With no fallback space the page stays without a tenant; say so rather than naming a page.
        pendingNotice = actual ? t('nav.tenantSwitched', { requested, actual }) : t('nav.tenantUnavailable', { requested })
      }
      return { path: to.path, query: { ...to.query, tenant: tenant || undefined }, replace: true }
    }
    const page = pages.find((p) => p.name === to.name)
    if (page && application.location && tenant !== application.tenant && !canEnter(page, application.context, tenant)) {
      return { path: '/starter', query: { tenant } }
    }
    if (application.dirty && to.fullPath !== application.location) {
      try { await confirmNavigation() }
      catch { return false }
    }
    if (seq !== navigationSeq) return false
    if (!to.meta.starterBusiness) return true
    proposals.set(to, tenant)
    return true
  })
  router.afterEach((to, from, failure) => {
    if (!failure && proposals.has(to)) {
      commitNavigation(to, proposals.get(to), applicationTabPath(router, to))
    }
    // Set only on success; a cancelled or superseded navigation never leaves a pending notice behind.
    if (!failure) application.notice = pendingNotice
    pendingNotice = ''
  })
}
export function pageStatus(route) {
  const page = pages.find((p) => p.name === route.name)
  if (!page) return route.name === 'StarterHome' ? '' : t('nav.notFound')
  if (!application.context?.capabilities.enabledModules.includes(page.module)) return t('nav.disabled')
  return canEnter(page, application.context, application.tenant) ? '' : t('nav.forbidden')
}

export async function closeApplicationTab(router, tab) {
  if (tab.fullPath === applicationTabPath(router, router.currentRoute.value)) {
    const next = application.tabs.find((item) => item.fullPath !== tab.fullPath)
    const location = next?.fullPath || { path: '/starter', query: { tenant: application.tenant } }
    const failure = await requestNavigation(router, location)
    if (failure) return
  }
  application.tabs = application.tabs.filter((item) => item.fullPath !== tab.fullPath)
}
