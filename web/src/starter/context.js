import { reactive } from 'vue'
import request, { clientEvents } from '@/api/starter/client'
import { session } from './session'
import { nextView } from './modules/registry'
export const application = reactive({ context: null, tenant: '', status: 'initial', error: '', location: '', view: '', dirty: false, tabs: [] })
let pending = null
let sequence = 0
export function tenantRange(context = application.context) {
  if (!context) return []
  return context.capabilities.namespaces.filter((n) => n.namespace.kind === 'tenant' && n.membership?.enabled && Object.values(n.actions).some((actions) => Object.keys(actions).length)).map((n) => n.namespace.tenantId)
}
function validate(me, capabilities) {
  const subject = me?.principal?.subject
  const validTenant = (value) => typeof value === 'string' && value.length > 0 && value.length <= 100
  if (typeof subject !== 'string' || !subject.trim() || !Array.isArray(me.memberships) ||
    capabilities?.format !== 'starter-capabilities/v3' || typeof capabilities.fingerprint !== 'string' || !Array.isArray(capabilities.namespaces) || !Array.isArray(capabilities.enabledModules) || !capabilities.enabledModules.every((id) => typeof id === 'string' && /^[a-z][a-z0-9]*$/.test(id)) ||
    !Array.isArray(capabilities.managedTenants) || !capabilities.managedTenants.every(validTenant) ||
    !['memberManagement', 'attachments', 'customers'].every((key) => typeof capabilities[key] === 'boolean')) throw Error('应用上下文版本不兼容')
  if (me.memberships.some((m) => !validTenant(m.tenantId) || !['none', 'own', 'tenant'].includes(m.readScope) || !['none', 'own', 'tenant'].includes(m.writeScope))) throw Error('应用上下文版本不兼容')
  if (capabilities.namespaces.some((n) => !n?.namespace || !['platform', 'tenant'].includes(n.namespace.kind) || typeof n.actions !== 'object' || !n.actions || !Array.isArray(n.profiles) || typeof n.permissions !== 'object' || (n.namespace.kind === 'tenant' && (!validTenant(n.namespace.tenantId) || typeof n.membership?.enabled !== 'boolean')))) throw Error('应用上下文版本不兼容')
  return { ...me, capabilities }
}
export function clearContext() {
  sequence++; pending = null
  Object.assign(application, { context: null, tenant: '', status: 'initial', error: '', location: '', view: '', dirty: false, tabs: [] })
}
export function refreshContext() {
  if (session.reconcile()) clearContext()
  if (pending) return pending
  const stamp = session.capture(); const seq = ++sequence
  application.status = application.context ? 'refreshing' : 'loading'
  const promise = Promise.all([
    request({ url: '/starter/me', method: 'get', sessionOnly: true }),
    request({ url: '/starter/capabilities', method: 'get', sessionOnly: true })
  ]).then(([me, caps]) => {
    if (!session.sameSession(stamp) || seq !== sequence) return
    const context = validate(me.data, caps.data)
    const previous = application.context
    if (previous && previous.principal.subject !== context.principal.subject) {
      session.invalidate(stamp); clearContext(); throw Error('账号已变化，请重新确认登录')
    }
    // Confirmed permission changes remove protected state; network errors do not.
    const reduced = previous && (previous.capabilities.fingerprint !== context.capabilities.fingerprint || previous.capabilities.enabledModules.join(',') !== context.capabilities.enabledModules.join(','))
    if (reduced) {
      session.changeView(); application.dirty = false
    }
    application.context = context; application.status = 'ready'; application.error = ''; session.confirm()
    return context
  }).catch((err) => {
    if (session.sameSession(stamp) && seq === sequence) { application.status = 'unavailable'; application.error = err.message === '应用上下文版本不兼容' ? { key: 'shell.incompatible' } : err.message === '账号已变化，请重新确认登录' ? { key: 'shell.accountChanged' } : { key: 'shell.contextUnavailable' } }
    throw err
  }).finally(() => { if (pending === promise) pending = null })
  pending = promise
  return promise
}
export function chooseTenant(route) {
  const range = tenantRange(); const subject = application.context?.principal.subject
  const hint = route.query.tenant
  const saved = subject && sessionStorage.getItem(`starter.tenant.${subject}`)
  return range.includes(hint) ? hint : range.includes(application.tenant) ? application.tenant : range.includes(saved) ? saved : range[0] || ''
}
export function commitNavigation(route, tenant) {
  const { view, changed } = nextView(application, route, tenant)
  if (changed) {
    session.changeView(); application.dirty = false
  }
  application.location = route.fullPath; application.view = view; application.tenant = tenant
  if (route.name !== 'StarterHome') {
    const key = `${route.path}:${tenant}`
    const tab = application.tabs.find(item => item.key === key)
    if (tab) { tab.fullPath = route.fullPath; tab.title = route.meta.title }
    else application.tabs.push({ key, fullPath: route.fullPath, title: route.meta.title })
  }
  if (application.context) sessionStorage.setItem(`starter.tenant.${application.context.principal.subject}`, tenant)
}

clientEvents.addEventListener('forbidden', () => { refreshContext().catch(() => {}) })
clientEvents.addEventListener('unavailable', () => {
  application.status = 'unavailable'
  application.error = { key: 'shell.permissionUnavailable' }
})
