// Formatting never changes the stored timestamp, number or form input value.
export function formatTimestamp(value, language, timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone) {
  if (typeof value !== 'string' || !/^\d{4}-\d{2}-\d{2}T.*(?:Z|[+-]\d{2}:\d{2})$/.test(value)) return null
  const date = new Date(value)
  if (!Number.isFinite(date.getTime())) return null
  return new Intl.DateTimeFormat(language, { dateStyle: 'medium', timeStyle: 'long', timeZone }).format(date)
}
// List cells: relative time within a day, a short date after that. The full value stays available
// through <time datetime> and the title, and detail views keep formatTimestamp.
export function formatListTime(value, language, now = Date.now(), timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone) {
  if (formatTimestamp(value, language, timeZone) === null) return null
  const seconds = (new Date(value).getTime() - now) / 1000
  const relative = new Intl.RelativeTimeFormat(language, { numeric: 'auto' })
  if (Math.abs(seconds) < 60) return relative.format(Math.round(seconds), 'second')
  if (Math.abs(seconds) < 3600) return relative.format(Math.round(seconds / 60), 'minute')
  if (Math.abs(seconds) < 86400) return relative.format(Math.round(seconds / 3600), 'hour')
  return new Intl.DateTimeFormat(language, { dateStyle: 'medium', timeZone }).format(new Date(value))
}
export function formatNumber(value, language) {
  return typeof value === 'number' && Number.isFinite(value) ? new Intl.NumberFormat(language).format(value) : null
}
export function formatFileSize(bytes, language) {
  if (!Number.isSafeInteger(bytes) || bytes < 0) return null
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  const index = bytes === 0 ? 0 : Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  return `${new Intl.NumberFormat(language, { maximumFractionDigits: index ? 1 : 0 }).format(bytes / (1024 ** index))} ${units[index]}`
}
