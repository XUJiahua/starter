// The check records the first failing step. Later steps are never implied.
export const domainSteps = ['dns', 'tls', 'route', 'instance']
export function checkStage(result, index) {
  if (result === 'passed') return 'passed'
  const failed = domainSteps.indexOf(({ unsafe: 'dns', connect: 'route' })[result] || result)
  if (result === 'connect' && index === 1) return 'pending'
  if (failed < 0 || index > failed) return 'pending'
  return index === failed ? 'failed' : 'passed'
}

export function slugError(err) {
  const code = err.response?.data?.tunnelCode
  return ['slug_invalid', 'slug_reserved', 'slug_console', 'slug_taken', 'slug_cooling'].includes(code) ? 'identity.error.' + code : ''
}

// A build change must never promote a persisted management-only decision.
export function tunnelActivation(row, result) {
  const ready = !row.localConsole && !row.noAgentBuild && (!!row.catalog || result === 'passed')
  const management = !ready && !row.catalog && !!result
  const status = !row.enabled ? 'disabled' : !row.running ? 'stopped' : row.managementOnly ? 'management' : 'enabled'
  return { ready, management, status }
}
