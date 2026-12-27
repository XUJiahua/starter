import { invalidResponse, validRecordId } from './records.js'
import { isUnknownMutation } from './errors.js'

// Copy and CSV are both commonly opened as spreadsheets. Protect formula prefixes even
// after whitespace / invisible format characters. Do not alter the original record.
function spreadsheetCell(raw, csv) {
  let text = String(raw ?? '')
  if (/^[\s\p{Cc}\p{Cf}]*[=+@\-＝＋＠－]/u.test(text)) text = "'" + text
  return csv ? '"' + text.replaceAll('"', '""') + '"' : text.replace(/[\t\r\n\u2028\u2029]/g, ' ')
}

export function transferText(rows, columns, ownerText, ownerLabel, csv) {
  // Deliberately exclude technical columns, including raw owner IDs and versions.
  const fields = columns.filter(column => ['name', 'phone', 'title', 'status', 'priority', 'urgent'].includes(column.key))
  const header = [...fields.map(field => field.label), ownerLabel]
  const body = rows.map(row => [...fields.map(field => field.value ? field.value(row) : row[field.key]), ownerText(row.owner)])
  return [header, ...body].map(row => row.map(value => spreadsheetCell(value, csv)).join(csv ? ',' : '\t')).join(csv ? '\r\n' : '\n')
}

const stop = reason => { throw Object.assign(new Error(reason), { reason }) }

// Selection is a set of references. An old page is never a data source for a subsequent
// download or mutation. The GETs use the same service's read scope and response contract.
export async function readSelection({ entries, tenant, current, verifyAccount, get, recordValue, allowed, progress }) {
  const rows = []
  for (const [id, { version }] of entries) {
    if (!current() || !await verifyAccount() || !current()) stop('stopped')
    if (!validRecordId(id)) throw invalidResponse()
    const response = await get(tenant, id)
    if (!current()) stop('stopped')
    const row = recordValue(response.data)
    if (row.id !== id || row.tenantId !== tenant) throw invalidResponse()
    if (row.version !== version) stop('changed')
    if (!allowed(row)) stop('denied')
    rows.push(row)
    progress(rows.length)
  }
  return rows
}

// Validate the *entire* plan before the first PATCH. The existing endpoint takes a full
// edit DTO, so reject a row if normalizing it would change anything other than status.
export function planStatus(rows, status, options) {
  if (!options.filterOptions.status.includes(status)) throw invalidResponse()
  return rows.filter(row => row.status !== status).map(row => {
    const { values, errors } = options.validate({ ...options.toForm(row), status })
    if (errors.length || !options.filterOptions.status.includes(row.status) ||
        Object.keys(values).some(key => values[key] !== (key === 'status' ? status : row[key]))) stop('changed')
    return { row, values }
  })
}

// Each row is independently versioned and audited by the server. Never replay, roll back
// a confirmed write, or continue past the first refusal or indeterminate result.
export async function applyStatus({ changes, tenant, current, verifyAccount, allowed, update, recordValue, progress }) {
  let done = 0
  for (const { row, values } of changes) {
    if (!current() || !allowed(row) || row.tenantId !== tenant) return { done, reason: 'stopped' }
    // An inconclusive identity read is a stop *before* sending this mutation.
    if (!await verifyAccount() || !current()) return { done, reason: 'stopped' }
    try {
      const result = await update(tenant, row, values)
      const saved = recordValue(result.data)
      if (saved.id !== row.id || saved.tenantId !== tenant || saved.ownerId !== row.ownerId || saved.version !== row.version + 1 ||
          Object.keys(values).some(key => saved[key] !== values[key])) throw invalidResponse()
    } catch (error) {
      const unknown = error.stale || isUnknownMutation(error)
      const reason = unknown ? 'uncertain' : error.response?.status === 409 ? 'conflict' : 'rejected'
      return { done, reason, row, error }
    }
    done++
    if (!current()) return { done, reason: 'stopped' }
    progress(done)
  }
  return { done }
}
