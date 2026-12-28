// Audit event codes and their filter groups. Pure data so tests can check every code lands in exactly one group.
export const auditActionCodes = Object.freeze(['identity.init', 'session.login', 'session.logout', 'session.refreshed', 'account.create', 'account.jit', 'account.update', 'account.password.change', 'account.password.reset', 'identity.link', 'identity.unlink', 'platform.assignment.replace', 'tenant.create', 'tenant.update', 'tenant.member.platform.add', 'tenant.owner.platform.assign', 'member.add', 'member.state', 'member.remove', 'assignment.replace', 'role.create', 'role.update', 'role.delete', 'provider.create', 'provider.update', 'provider.enable', 'provider.disable', 'provider.test', 'provider.renewal_observed', 'module.domain', 'module.catalog_reset', 'module.enable', 'module.disable', 'project.create', 'project.update', 'project.delete', 'customer.create', 'customer.update', 'customer.delete', 'customer.import', 'attachment.upload', 'attachment.import', 'attachment.rename', 'attachment.delete', 'attachment.download', 'workorders.create', 'workorders.update', 'workorders.delete'])
export const auditGroupIds = Object.freeze(['login', 'account', 'tenant', 'provider', 'module', 'business', 'other'])
export function auditGroupOf(code) {
  if (code === 'identity.init' || code.startsWith('session.')) return 'login'
  if (code.startsWith('account.') || code === 'identity.link' || code === 'identity.unlink' || code === 'platform.assignment.replace') return 'account'
  if (/^(tenant|member|role)\./.test(code) || code === 'assignment.replace') return 'tenant'
  if (code.startsWith('provider.')) return 'provider'
  if (code.startsWith('module.')) return 'module'
  if (/^(project|customer|attachment|workorders?)\./.test(code)) return 'business'
  return 'other'
}
// Ordered groups for the event-type select; codes outside the map land in "other" instead of disappearing.
export const auditActionGroupCodes = (codes = auditActionCodes) => auditGroupIds.map(id => ({ id, codes: codes.filter(code => auditGroupOf(code) === id) })).filter(group => group.codes.length)
