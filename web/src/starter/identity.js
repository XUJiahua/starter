import { ref, computed, onUnmounted } from 'vue'
import request from '@/api/starter/client'
import { endStarterSession } from '@/api/starter/auth'
import { application, clearContext, refreshContext } from './context'
import { session } from './session'
import { isUnknownMutation } from './errors'
import { errorText } from './page'
import { messages } from './locales/messages'
import { locale, t } from './locale'
import { auditActionCodes, auditActionGroupCodes } from './audit-groups'
import { isOpaqueName, roleTitle, shortReference } from './identifiers'
// Server reason codes (identityCode) map to actionable text in identity.error.<code>. Unknown codes fall back to the status text.
export const identityErrorCodes = Object.freeze(['invalid_current_password', 'password_unchanged', 'password_policy', 'last_owner_or_admin', 'last_login_path', 'version_conflict', 'identity_already_linked', 'already_member', 'account_disabled', 'role_disabled', 'role_in_use', 'role_name_taken', 'unlink_last_login', 'self_reset', 'self_disable', 'tenant_id_taken', 'search_length', 'range_invalid', 'issuer_policy', 'endpoint_policy', 'issuer_mismatch', 'issuer_unreachable', 'issuer_immutable', 'connection_invalid', 'unified_logout_unsupported'])
function identityMessage(prefix, code) { return typeof code === 'string' && Object.hasOwn(messages[locale.value], `${prefix}.${code}`) ? t(`${prefix}.${code}`) : '' }
export const identityErrorText = error => identityMessage('identity.error', error.response?.data?.identityCode) || errorText(error)
// The matrix and its confirmation use the same vocabulary. Preserve extension keys.
export const moduleName = id => identityMessage('identity.matrix.module', id) || id
export const rangeName = range => identityMessage('identity.matrix.range', range || 'none') || range
export const managementName = key => identityMessage('identity.matrix.mgmt', key) || key
export function permissionName(key) {
  const governance = managementName(key)
  if (governance !== key) return governance
  const [module, action, extra] = key.split('.')
  const label = !extra && identityMessage('identity.matrix.action', action)
  return label ? `${moduleName(module)} · ${label}` : key
}
export async function identityAPI(path, method = 'get', data) {
  try { return await request({ url: `/starter${path}`, method, data }) }
  catch (error) { if (method !== 'get' && isUnknownMutation(error)) error.unknownIdentityWrite = true; throw error }
}
export const tenantURL = (suffix = '') => `/tenants/${encodeURIComponent(application.tenant)}${suffix}`
export const ownAccountId = () => application.context?.account.id
export const textOrEmpty = value => value || t('identity.common.notProvided')
// A membership's own ID is not its account ID. Only directory entries with
// no membership use id here. No extra directory lookups for missing details.
export function accountLabel(row, peers) {
  const name = row.displayName || t('identity.common.noDisplayName')
  const email = row.email && row.emailUnverified ? row.email + t('identity.common.unverifiedParen') : row.email
  const reference = peers && t('identity.common.accountRef', { code: shortReference(row.accountId || row.id, peers) })
  return [name, row.username !== name && row.username, email || t('identity.common.noEmail'), reference].filter(Boolean).join(' · ')
}
// Summaries keep human names. An opaque name is still available verbatim in
// the disclosure. Only use a custom-role count supplied by the membership.
export function roleSummary(names, customRoles) {
  const readable = names.map(roleTitle).filter(Boolean)
  const count = names.length - readable.length
  if (count) {
    const custom = customRoles >= count
    const key = custom ? (count === 1 ? 'oneCustomRole' : 'customRoleCount') : (count === 1 ? 'oneRole' : 'roleCount')
    readable.push(t(`identity.common.${key}`, { count }))
  }
  return readable.join(t('identity.common.listSeparator'))
}
// For choices and confirmations, distinguish individual roles by their actual
// role ID, never by parsing a subject out of the name.
export function roleLabel(role, roles) {
  const title = roleTitle(role.name)
  if (title === role.name) return title
  const code = shortReference(role.id, roles.map(item => item.id))
  const base = title ? title + ' ' + code : t('identity.common.customRole', { code })
  // A real user-defined name can be exactly the localized summary. Reserve
  // all original names before assigning a presentation label.
  const reserved = new Set(roles.map(item => item.name))
  let label = base
  for (let i = 2; reserved.has(label); i++) label = base + ' · ' + i
  return label
}
export function tenantLabel(tenant, tenants) {
  const { displayName, id } = tenant
  const code = id.length > 18 || isOpaqueName(id) ? shortReference(id, tenants.map(item => item.id)) : id
  return displayName && displayName !== id ? displayName + ' · ' + code : code
}
export function roleContext(role) {
  const count = Object.keys(role.permissions || {}).length
  return [t(count === 1 ? 'identity.common.onePermission' : 'identity.common.permissionCount', { count }),
    role.heldByMe && t('identity.common.held')].filter(Boolean).join(' · ')
}
export const localProvision = () => application.context?.authenticationMode !== 'oidc'
export function useIdentityTask() {
  const error = ref(''), working = ref(false), unknown = ref(false), notice = ref(''), detail = ref(null)
  const busy = computed(() => working.value || unknown.value)
  let disposed = false
  onUnmounted(() => { disposed = true })
  async function run(operation) {
    if (busy.value || disposed) return
    const stamp = session.capture()
    working.value = true; error.value = ''; detail.value = null
    try { const value = await operation(); return !disposed && session.current(stamp) ? value : undefined }
    catch (err) { if (!err.stale && !disposed && session.current(stamp)) { unknown.value ||= !!err.unknownIdentityWrite; error.value = unknown.value ? t('identity.error.unknownWrite') : identityErrorText(err); detail.value = err.response?.data?.data || null } }
    finally { if (!disposed) working.value = false }
  }
  return { error, busy, working, unknown, notice, detail, run }
}
export async function copy(value) { await navigator.clipboard.writeText(value || '') }
export async function refreshIdentity() { await refreshContext() }
// A confirmed password change is final. Ending the old session advances the
// view epoch, so its outcome belongs on the login page, outside the old form.
export async function finishPasswordChange(router) {
  try { await session.endRevokedSession(endStarterSession) }
  catch (err) {
    if (err.code !== 'account_changed' && session.state.status !== 'auth-unknown') throw err
  }
  clearContext()
  await router.replace({ path: '/login', query: { password: 'changed' }, state: { passwordChanged: true } })
}
// "Name (username or email)" for a server-provided presentation label; never used for access.
export function personText(label, fallback = t('identity.person.unknown')) {
  if (!label) return fallback
  if (label.kind === 'operator') return t('identity.person.operator')
  const name = label.name || t('identity.person.noName')
  return label.detail ? t('identity.person.withDetail', { name, detail: label.detail }) : name
}
// Audit event codes, listed once; labels live in identity.auditAction.<code> and groups in identity.auditGroup.<id>.
export { auditActionCodes, auditGroupIds, auditGroupOf } from './audit-groups'
export const auditActionGroups = (codes = auditActionCodes) => auditActionGroupCodes(codes).map(group => ({ ...group, label: t(`identity.auditGroup.${group.id}`) }))
export const auditActionText = action => identityMessage('identity.auditAction', action) || action
export { passwordBytes, passwordHint, passwordValid } from './password-hint'
// The built-in platform role is seeded with a fixed Chinese name (identityadmin governance.go) and cannot be
// renamed, so its label follows the interface language. Role objects carry builtinKey; /me only returns names.
// The zh-CN label equals the seeded name, so it identifies the role when only the name is known.
const builtinPlatformRoleName = messages['zh-CN']['identity.role.platformAdmin']
export const platformRoleLabel = role => {
  const name = typeof role === 'string' ? role : role?.name
  const builtin = typeof role === 'string' ? (role === builtinPlatformRoleName ? 'platform_admin' : '') : role?.builtinKey
  return builtin === 'platform_admin' ? t('identity.role.platformAdmin') : name
}
