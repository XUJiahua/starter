// URL state is display/query state only. Identity and tenant authorization stay in the service.
export function readListQuery(raw, sortFields, filters = {}, defaults = { sort: 'id', direction: 'asc' }) {
  const invalid = () => { throw Object.assign(new Error('查询条件无效，请重置后重试。'), { queryInvalid: true }) }
  if (Object.keys(raw).some(key => !['tenant', 'q', 'sort', 'direction', 'offset'].includes(key) && !(key.startsWith('filter.') && Object.hasOwn(filters, key.slice(7))))) invalid()
  for (const value of Object.values(raw)) if (typeof value !== 'string') invalid()
  if (raw.sort === '' || raw.direction === '') invalid()
  const query = { q: raw.q || '', sort: raw.sort || defaults.sort, direction: raw.direction || defaults.direction }
  if ([...query.q].length > 100 || query.q !== query.q.trim() || /\p{Cc}/u.test(query.q) || !sortFields.includes(query.sort) || !['asc', 'desc'].includes(query.direction)) invalid()
  if (raw.offset !== undefined && !/^\d+$/.test(raw.offset)) invalid()
  const offset = Number(raw.offset || 0)
  if (!Number.isSafeInteger(offset) || offset < 0 || offset > 100000) invalid()
  for (const [field, values] of Object.entries(filters)) {
    const value = raw[`filter.${field}`]
    if (value !== undefined) { if (!values.includes(value)) invalid(); query[`filter.${field}`] = value }
  }
  return { query, offset }
}
