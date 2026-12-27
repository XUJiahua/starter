// Client precheck only; the server stays authoritative (12–72 UTF-8 bytes, no control characters).
export const passwordBytes = value => new TextEncoder().encode(value || '').length
// Live rule feedback. "characters" is only said for ASCII input because the server counts bytes (Chinese = 3 bytes).
export function passwordHint(value) {
  const bytes = passwordBytes(value), ascii = bytes === (value || '').length
// eslint-disable-next-line no-control-regex -- matches the server's control-character rule
  if (/[\u0000-\u001f\u007f-\u009f]/.test(value || '')) return { ok: false, key: 'identity.password.control', params: {} }
  if (!bytes) return { ok: false, key: 'identity.password.rule', params: {} }
  if (bytes < 12) return { ok: false, key: ascii ? 'identity.password.moreChars' : 'identity.password.moreBytes', params: { n: 12 - bytes } }
  if (bytes > 72) return { ok: false, key: ascii ? 'identity.password.overChars' : 'identity.password.overBytes', params: { n: bytes - 72 } }
  return { ok: true, key: ascii ? 'identity.password.okChars' : 'identity.password.okBytes', params: { n: bytes } }
}
export const passwordValid = value => passwordHint(value).ok
