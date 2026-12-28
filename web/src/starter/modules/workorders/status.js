import { invalidResponse, validRecordId } from '../../records.js'

export const maxStatusItems = 100

function stop(reason) { throw Object.assign(new Error(reason), { reason }) }
function revisions(rows) {
  const seen = new Set()
  if (!rows.length || rows.length > maxStatusItems) throw invalidResponse()
  return rows.map(({ id, version }) => {
    if (seen.has(id) || !validRecordId(id) || !Number.isSafeInteger(version) || version < 1) throw invalidResponse()
    seen.add(id)
    return { id, version }
  })
}

export async function previewStatus({ entries, tenant, current, verifyAccount, preview, allowed, options }) {
  const items = revisions(entries.map(([id, { version }]) => ({ id, version })))
  if (!current() || !await verifyAccount() || !current()) stop('stopped')
  let rows
  try {
    rows = (await preview(tenant, items)).data
  } catch (error) {
    if (error.response?.status === 409) stop('changed')
    if ([403, 404].includes(error.response?.status)) stop('denied')
    throw error
  }
  if (!current()) stop('stopped')
  if (!Array.isArray(rows) || rows.length !== items.length) throw invalidResponse()
  for (const [i, row] of rows.entries()) {
    if (row?.id !== items[i].id || row.tenantId !== tenant || typeof row.title !== 'string' || !row.title.trim() ||
        typeof row.ownerId !== 'string' || !row.ownerId || !options.filterOptions.status.includes(row.status)) throw invalidResponse()
    if (row.version !== items[i].version) stop('changed')
    if (!allowed(row)) stop('denied')
  }
  return rows
}

export function planStatus(rows, status, options) {
  const statuses = options.filterOptions.status
  if (!statuses.includes(status) || rows.some(row => !statuses.includes(row.status))) throw invalidResponse()
  return rows.filter(row => row.status !== status)
}

// The error prefix excludes the failed item. A transport error is never proof
// of zero commits, even if no progress was received.
function counts(value, length, failed) {
  const { updated, skipped, remaining } = value || {}
  if (![updated, skipped, remaining].every(n => Number.isSafeInteger(n) && n >= 0) ||
      updated + skipped + remaining + Number(failed) !== length || (!failed && remaining !== 0)) return
  return { done: updated, skipped, remaining }
}

export async function applyStatus({ changes, status, options, tenant, current, verifyAccount, allowed, submit }) {
  const items = revisions(changes)
  const ready = () => current() && options.filterOptions.status.includes(status) &&
    changes.every(row => row.tenantId === tenant && allowed(row))
  if (!ready() || !await verifyAccount() || !ready()) return { reason: 'stopped' }
  try {
    const result = await submit(tenant, items, status)
    return counts(result.data, items.length, false) || { reason: 'uncertain' }
  } catch (error) {
    const { status: code, data } = error.response || {}
    const progress = data?.code === code && counts(data?.progress, items.length, true)
    if (progress && [403, 404, 409].includes(code)) {
      const row = code === 409 ? changes[progress.done + progress.skipped] : undefined
      return { ...progress, reason: row ? 'conflict' : 'rejected', row, error }
    }
    // A 403 may come after earlier commits. Without trustworthy counts it
    // cannot prove how far the server got. Only recognize pre-command errors
    // with their documented envelope and no execution progress.
    const key = data?.error?.key
    if (data && data.code === code && !Object.hasOwn(data, 'progress') &&
        ((code === 400 && key === 'invalid_request') || (code === 412 && key === 'account_changed'))) {
      return { reason: 'rejected', error }
    }
    return { ...progress, reason: 'uncertain', error }
  }
}
