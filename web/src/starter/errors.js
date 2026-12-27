import { translate } from './locales/messages.js'
const errorKeys = Object.freeze({ invalid_request: 'error.invalid_request', invalid_field: 'error.invalid_field', unauthenticated: 'error.unauthenticated', forbidden: 'error.forbidden', not_found: 'error.not_found', conflict: 'error.conflict', unavailable: 'error.unavailable', internal: 'error.internal' })
export function errorMessage(err, language) {
  if (err.code === 'account_changed') return translate(language, 'shell.accountChanged')
  if (err.stale) return ''
  if (!err.response) return translate(language, 'error.unknown')
  const fallback = { 400: 'invalid_request', 401: 'unauthenticated', 403: 'forbidden', 404: 'not_found', 409: 'conflict', 503: 'unavailable' }
  const declared = err.response.data?.error?.key
  const key = Object.hasOwn(errorKeys, declared) ? errorKeys[declared] : errorKeys[fallback[err.response.status] || 'internal']
  const requestId = err.response.headers?.['x-request-id']
  const reference = typeof requestId === 'string' && /^[a-zA-Z0-9-]{1,100}$/.test(requestId) ? ' ' + translate(language, 'error.reference', { id: requestId }) : ''
  return translate(language, key) + reference
}

// A server/commit failure cannot certify rollback, even with an application error
// body. Preserve the write lock until explicit human resolution; never replay it.
export function isUnknownMutation(err) {
  if (err.stale) return false
  if (!err.response) return true
  const { status, data } = err.response
  if (status >= 500) return true
  return status >= 200 && status < 300 && data?.code !== 0
}
