// Presentation only. Never infer a person, role, grant or owner from a name.
const opaque = /^(?:gva:)?(?:[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}|[0-9a-f]{32}|[0-9a-f]{64})$/i
export const isOpaqueName = value => typeof value === 'string' && opaque.test(value)

// A role can also have a readable title followed by a generated identifier.
// Restrict this to the last, whitespace-separated word of a role name.
export function roleTitle(name) {
  if (!name || isOpaqueName(name)) return ''
  const last = name.match(/\s+(\S+)$/u)
  return last && isOpaqueName(last[1]) ? name.slice(0, last.index) : name
}
export const hasRoleReference = name => !!name && roleTitle(name) !== name

// A suffix is a visual aid, never a lookup key. If visible options share that
// suffix, add a distinguishing prefix. Keep the original available on demand.
export function shortReference(value, peers = []) {
  if (!value || value.length <= 8) return value || ''
  const suffix = value.slice(-6)
  const collisions = peers.filter(other => other && other !== value && other.endsWith(suffix))
  if (!collisions.length) return '…' + suffix
  // Some imports use the same prefix too. Skip common characters instead of
  // expanding a whole UUID just to reach the first differing character.
  let start = 0
  while (start + 10 < value.length && collisions.every(other => other[start] === value[start])) start++
  let end = start + 4
  while (end + 6 < value.length && collisions.some(other => other.slice(start, end) === value.slice(start, end))) end++
  const prefix = start ? '…' : ''
  return prefix + (end + 6 < value.length ? value.slice(start, end) + '…' + suffix : value.slice(start))
}
