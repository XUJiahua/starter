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
  const prefix = value.slice(0, 4)
  const label = prefix + '…' + suffix
  // Bound the length even if both ends match. The position is local to this
  // visible group and independent of list order. Always verify the original.
  const tied = collisions.filter(other => other.startsWith(prefix))
  if (!tied.length) return label
  const group = [...new Set([value, ...tied])].sort()
  return label + ' (' + (group.indexOf(value) + 1) + ')'
}
