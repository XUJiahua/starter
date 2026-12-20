import { ref, computed, onUnmounted } from 'vue'
import request from '@/api/starter/client'
import { application, refreshContext } from './context'
import { session } from './session'
import { isUnknownMutation } from './errors'
import { errorText } from './page'
// Server reason codes (identityCode) mapped to actionable text. Unknown codes fall back to the status text.
const identityErrors = Object.freeze({
  invalid_current_password: '当前密码不正确',
  password_unchanged: '新密码不能与当前密码（含临时密码）相同',
  password_policy: '密码须为 12–72 个字节（中文按 3 字节计），且不能含控制字符',
  last_owner_or_admin: '操作会撤掉最后一位所有者或平台管理员，请先完成交接',
  last_login_path: '操作会导致没有可登录的平台管理员，请先验证其他登录方式',
  version_conflict: '版本已变化：记录已被其他人修改。你的输入已保留，请刷新后核对再操作。',
  identity_already_linked: '这个外部身份已关联到另一个 Starter 账号，不能再关联到当前账号。请改用其他外部账号，或联系平台管理员核对。',
  already_member: '该账号已在本租户（含停用成员）。请在成员列表中找到并启用或调整它。',
  account_disabled: '该账号已停用或不存在。请先在平台账号中启用它。',
  role_disabled: '所选角色已停用，不能用于新分配。请先启用角色或改选其他角色。',
  role_in_use: '仍有成员持有此角色，不能删除。请先移除这些成员的该角色，或改为停用角色。',
  role_name_taken: '本租户已有同名角色，请换一个名称。',
  unlink_last_login: '解绑后该账号将没有可用的登录方式，而它仍属于租户或持有平台角色。请先为它设置其他登录方式。',
  self_reset: '不能重置自己的密码。请在“我的账号”中修改密码。',
  tenant_id_taken: '租户 ID 已存在，请重试创建。',
  search_length: '请输入 2–100 个字符后再搜索',
  range_invalid: '所选数据范围不被该权限支持，请重新选择。',
  issuer_policy: 'Issuer 不被允许：必须为 https、默认 443 端口（或已列入允许清单的端口）、公网地址（私网须由部署配置允许），且不能带用户名或密码。',
  endpoint_policy: '提供方发现文档中的端点地址不符合同样的 https/公网/端口规则，请检查提供方配置。',
  issuer_mismatch: '发现文档中的 issuer 与填写的 Issuer 不完全一致（含末尾斜杠），请复制提供方公布的值。',
  issuer_unreachable: '无法连接 Issuer 或读取发现文档，请检查地址、网络与证书后重试。',
  issuer_immutable: 'Issuer 保存后不可更改。如需更换，请新建一个身份提供方。',
  connection_invalid: '连接设置不完整或无效：请检查 Client ID、Client secret、scope（须含 openid）与签名算法。',
  unified_logout_unsupported: '当前身份提供方未提供可用的统一退出端点，无法发起统一退出；请使用本地退出。'
})
export const identityErrorText = error => identityErrors[error.response?.data?.identityCode] || errorText(error)
export async function identityAPI(path, method = 'get', data) {
  try { return await request({ url: `/starter${path}`, method, data }) }
  catch (error) { if (method !== 'get' && isUnknownMutation(error)) error.unknownIdentityWrite = true; throw error }
}
export const tenantURL = (suffix = '') => `/tenants/${encodeURIComponent(application.tenant)}${suffix}`
export const ownAccountId = () => application.context?.account.id
export const textOrEmpty = value => value || '未提供'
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
    catch (err) { if (!err.stale && !disposed && session.current(stamp)) { unknown.value ||= !!err.unknownIdentityWrite; error.value = unknown.value ? '写入结果未知，请重新加载页面后核对记录；当前页面不会重试。' : identityErrorText(err); detail.value = err.response?.data?.data || null } }
    finally { if (!disposed) working.value = false }
  }
  return { error, busy, notice, detail, run }
}
export async function copy(value) { await navigator.clipboard.writeText(value || '') }
export async function refreshIdentity() { await refreshContext() }
// "显示名（用户名或邮箱）" for a server-provided presentation label; never used for access.
export function personText(label, fallback = '未知人员') {
  if (!label) return fallback
  if (label.kind === 'operator') return '离线运维初始化'
  const name = label.name || '未提供显示名'
  return label.detail ? `${name}（${label.detail}）` : name
}
export const auditActions = Object.freeze({
  'identity.init': '初始化首位平台管理员', 'session.login': '登录', 'session.logout': '退出登录', 'session.refreshed': '外部会话续期',
  'account.create': '新建本地账号', 'account.jit': '首次外部登录建号', 'account.update': '更新账号', 'account.password.change': '修改密码', 'account.password.reset': '重置临时密码',
  'identity.link': '关联外部登录', 'identity.unlink': '解绑外部身份', 'platform.assignment.replace': '变更平台角色',
  'tenant.create': '开租户', 'tenant.update': '更新租户', 'tenant.member.platform.add': '平台加入成员', 'tenant.owner.platform.assign': '平台指派所有者',
  'member.add': '添加成员', 'member.state': '启用/停用成员', 'member.remove': '移除成员', 'assignment.replace': '变更成员角色',
  'role.create': '新建角色', 'role.update': '更新角色', 'role.delete': '删除角色',
  'provider.create': '新建身份提供方', 'provider.update': '更新身份提供方', 'provider.enable': '启用身份提供方', 'provider.disable': '停用身份提供方', 'provider.test': '测试提供方连接', 'provider.renewal_observed': '记录提供方续期能力',
  'project.create': '新建项目', 'project.update': '更新项目', 'project.delete': '删除项目', 'customer.create': '新建客户', 'customer.update': '更新客户', 'customer.delete': '删除客户', 'customer.import': '导入客户',
  'attachment.upload': '上传附件', 'attachment.import': '导入附件', 'attachment.rename': '重命名附件', 'attachment.delete': '删除附件', 'attachment.download': '下载附件'
})
export const auditActionText = action => auditActions[action] || action
// Client precheck only; the server stays authoritative (12–72 UTF-8 bytes, no control characters).
export const passwordBytes = value => new TextEncoder().encode(value || '').length
export const passwordHint = '12–72 个字节（英文字母、数字、符号各 1 字节，中文约 3 字节）'
