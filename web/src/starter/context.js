import { reactive } from 'vue'
import request, { clientEvents } from '@/api/starter/client'
import { session } from './session'
import { t } from './locale'
import { validRecordId } from './records'
import { nextView } from './modules/registry'
// Errors carry a stable code; the message follows the interface language.
const contextError = (code, key) => Object.assign(new Error(t(key)), { code })
const initialState = () => ({ context: null, tenant: '', status: 'initial', error: '', location: '', view: '', module: '', dirty: false, tabs: [], notice: '' })
export const application = reactive(initialState())
let pending = null
let sequence = 0
export function tenantRange(context = application.context) {
  return context?.capabilities.spaces.filter(space => space.kind === 'tenant').map(space => space.tenantId) || []
}
// The platform space name is not tenant data, so it follows the interface language.
export const spaceName = space => space.kind === 'platform' ? t('identity.common.platformSpace') : space.displayName
export function spaceOptions(context = application.context) {
  return context?.capabilities.spaces.map(space => ({ value: space.kind === 'platform' ? '' : space.tenantId, label: spaceName(space) })) || []
}
function validateAccount(me) {
  if (!['local', 'oidc'].includes(me?.authentication) || !validRecordId(me.account?.id)) throw contextError('incompatible', 'shell.incompatible')
  return me.authentication + ':gva:' + me.account.id
}
function validate(me, capabilities) {
  validateAccount(me)
  if (capabilities?.format !== 'starter-capabilities/v4' || typeof capabilities.fingerprint !== 'string' || !Array.isArray(capabilities.spaces) || !Array.isArray(capabilities.enabledModules) || capabilities.enabledModules.some(id => typeof id !== 'string' || !/^[a-z][a-z0-9]*$/.test(id)) || new Set(capabilities.enabledModules).size !== capabilities.enabledModules.length || capabilities.spaces.some(space => !['platform', 'tenant'].includes(space.kind) || typeof space.displayName !== 'string' || !space.actions || !space.permissions || space.kind === 'tenant' && !/^[a-zA-Z0-9][a-zA-Z0-9_-]{0,99}$/.test(space.tenantId))) throw contextError('incompatible', 'shell.incompatible')
  return { ...me, principal: { subject: `gva:${me.account.id}` }, capabilities }
}
export function clearContext() {
  sequence++; pending = null
  Object.assign(application, initialState())
}
export function refreshContext() {
  if (session.reconcile()) clearContext()
  if (pending) return pending
  const stamp = session.capture(); const seq = ++sequence
  application.status = application.context ? 'refreshing' : 'loading'
  const me = request({ url: '/starter/me', method: 'get', sessionOnly: true, accountMatch: session.loginCondition() })
  const capabilities = (accountMatch) => request({ url: '/starter/capabilities', method: 'get', sessionOnly: true, accountMatch })
  // On first entry the server must establish the account before we request
  // capabilities. Subsequent parallel reads are both pinned to that account.
  const caps = session.state.status === 'unconfirmed'
    ? me.then(response => {
      if (!session.sameSession(stamp) || seq !== sequence) return
      return capabilities(validateAccount(response.data))
    })
    : capabilities()
  const promise = Promise.all([me, caps]).then(([me, caps]) => {
    if (!session.sameSession(stamp) || seq !== sequence) return
    const context = validate(me.data, caps.data)
    const previous = application.context
    if (previous && (previous.principal.subject !== context.principal.subject || previous.authentication !== context.authentication)) {
      session.rejectAccount(stamp); clearContext(); throw contextError('account_changed', 'shell.accountChanged')
    }
    // A gateway can go online or offline independently of the active editor.
    // Invalidate on permission changes or a change to this page's own module.
    const enabled = ctx => ctx.capabilities.enabledModules.includes(application.module)
    if (previous && (previous.capabilities.fingerprint !== context.capabilities.fingerprint || enabled(previous) !== enabled(context))) {
      session.changeView(); application.dirty = false
    }
    application.context = context; application.status = 'ready'; application.error = ''; session.confirm(context)
    return context
  }).catch((err) => {
    if (session.sameSession(stamp) && seq === sequence) { session.suspend(); application.status = 'unavailable'; application.error = err.code === 'incompatible' ? { key: 'shell.incompatible' } : err.code === 'account_changed' ? { key: 'shell.accountChanged' } : { key: 'shell.contextUnavailable' } }
    throw err
  }).finally(() => { if (pending === promise) pending = null })
  pending = promise
  return promise
}
export function chooseTenant(route) {
  const range = tenantRange(); const platform = application.context?.capabilities.spaces.some(space => space.kind === 'platform')
  if (platform && (route.query.space === 'platform' || route.path.startsWith('/starter/platform/'))) return ''
  const hint = route.query.tenant
  if (range.includes(hint)) return hint
  if (range.includes(application.tenant)) return application.tenant
  if (platform) return ''
  return range.length === 1 ? range[0] : ''
}
export function commitNavigation(route, tenant, tabPath = route.fullPath) {
  const { view, changed } = nextView(application, route, tenant)
  if (changed) {
    session.changeView(); application.dirty = false
  }
  application.location = route.fullPath; application.view = view; application.tenant = tenant; application.module = route.meta.module || ''
  if (route.name !== 'StarterHome') {
    const key = `${route.path}:${tenant}`
    const tab = application.tabs.find(item => item.key === key)
    if (tab) { tab.fullPath = tabPath; tab.title = route.meta.title }
    else application.tabs.push({ key, fullPath: tabPath, title: route.meta.title })
  }
}

clientEvents.addEventListener('forbidden', () => { refreshContext().catch(() => {}) })
clientEvents.addEventListener('unavailable', () => {
  session.suspend()
  application.status = 'unavailable'
  application.error = { key: 'shell.permissionUnavailable' }
})
