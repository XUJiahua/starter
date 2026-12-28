import { invalidResponse, validRecordId } from './records.js'

// Copy and CSV are both commonly opened as spreadsheets. Protect formula prefixes even
// after whitespace / invisible format characters. Do not alter the original record.
function spreadsheetCell(raw, csv) {
  let text = String(raw ?? '')
  if (/^[\s\p{Cc}\p{Cf}]*[=+@\-＝＋＠－]/u.test(text)) text = "'" + text
  return csv ? '"' + text.replaceAll('"', '""') + '"' : text.replace(/[\t\r\n\u2028\u2029]/g, ' ')
}

export function transferText(rows, columns, ownerText, ownerLabel, csv, transferFields) {
  // Deliberately exclude technical columns, including raw owner IDs and versions.
  const fields = columns.filter(column => transferFields.includes(column.key))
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
