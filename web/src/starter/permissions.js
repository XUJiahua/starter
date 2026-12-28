import { application } from './context'
export const scopeRank = scope => ({ own: 1, tenant: 2 })[scope] || 0
export function namespaceCapability(tenant = application.tenant, context = application.context) {
  return context?.capabilities.spaces.find(space => tenant ? space.kind === 'tenant' && space.tenantId === tenant : space.kind === 'platform')
}
export function actionScope(module, action, tenant = application.tenant, context = application.context) {
  return namespaceCapability(tenant, context)?.actions[module]?.[action] || 'none'
}
export function canAct(module, action, row, tenant = application.tenant, context = application.context) {
  const scope = actionScope(module, action, tenant, context)
  return scope === 'tenant' || scope === 'platform' || (scope === 'own' && (!row || row.ownerId === context?.principal.subject))
}
