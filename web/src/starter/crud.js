// Shared list/detail/editor state for Starter business modules. Pages declare fields, columns and
// validation explicitly and pass them in; this only removes duplicated orchestration. Identity,
// tenant and owner authorization stay in the service; permissions here only shape the UI.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, useId, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { actionScope, canAct } from '@/starter/permissions'
import { isUnknownMutation } from '@/starter/errors'
import { useWriteOutcome } from './write-outcome'
import { readPage, invalidResponse, validRecordId, ownerValue } from '@/starter/records'
import { refreshContext } from '@/starter/context'
import { usePageContext, confirmAction, useDirty, usePageLoader, errorText } from '@/starter/page'
import { discardOptions, needsDrawerFocus, useModalPause } from '@/starter/presentation'
import { readListQuery } from '@/starter/list-query'
import { t } from '@/starter/locale'
import { workspaceFor } from './modules'
import { session } from '@/starter/session'

export const PAGE_SIZE = 20
const MAX_OFFSET = 100000
const SEARCH_DELAY = 300

// Split list + detail needs room for both panes; narrower viewports render the detail route as a page.
export function useSplitViewport(query = '(min-width: 64rem)') {
  const split = ref(true)
  let media
  const update = () => { split.value = media.matches }
  onMounted(() => { media = window.matchMedia(query); update(); media.addEventListener('change', update) })
  onBeforeUnmount(() => media?.removeEventListener('change', update))
  return split
}

/**
 * @param {object} options
 * @param {string} options.module permission module id
 * @param {object} options.api { list(tenant, offset, query), get(tenant, id), create(tenant, values), update(tenant, row, values), remove(tenant, row) }
 * @param {{ list: string, detail: string }} options.routes route names
 * @param {(row: any) => any} options.recordValue validates one response record, throws invalidResponse()
 * @param {(row: any|null) => object} options.toForm editor values for a new (null) or existing record
 * @param {(values: object) => { values: object, errors: string[] }} options.validate trims and checks values; errors lists invalid fields in form order
 * @param {string[]} options.fields fields the server may report in error.field
 * @param {string[]} options.sortFields allowed sort keys
 * @param {{ sort: string, direction: 'asc'|'desc' }} [options.defaultSort]
 * @param {Record<string, string[]>} [options.filterOptions]
 * @param {(row: any) => string} options.displayName record name used in notices and confirmations
 * @param {() => string} options.moduleLabel localized module name used in titles
 * @param {string} [options.savedResult] notice kind after editing (default 'saved', e.g. 'renamed')
 * @param {(values: object) => string} [options.unknownQuery] search text used to inspect an unknown write
 * @param {{ message: (name: string) => string, title: () => string, confirm: () => string }} [options.deleteText] wording (and result notice kind) for modules whose delete is named differently (for example revoke)
 */
export function useCrudPage(options) {
  const { hasTenant, tenant, available, contextError, capabilities } = usePageContext()
  const route = useRoute(), router = useRouter()
  const split = useSplitViewport()
  // Only these modules can reconcile the server's exact query locally after a write.
  // For other pages, including generated modules, the server remains the source of list order.
  const definition = workspaceFor(options.module)
  const keepOrder = !!definition.searchField
  const heldPosition = ref(false), selecting = ref(false), batchWriting = ref(false)
  const defaultSort = options.defaultSort || { sort: 'updatedAt', direction: 'desc' }
  const filterOptions = options.filterOptions || {}

  const recordValue = (row) => options.recordValue(ownerValue(row))
  const rows = ref([]), offset = ref(0), hasMore = ref(false), count = ref(null), listLoading = ref(false), listLoaded = ref(false)
  const detail = ref(null), detailLoading = ref(false)
  const failure = shallowRef(null), unknownRows = ref(null)
  const { outcomeUnknown, singleUnknown, pauseSingle, pauseBatch, clearOutcome } = useWriteOutcome()
  const editorOpen = ref(false), editing = ref(null), form = ref({}), fieldErrors = ref([])
  const conflict = ref(false), comparison = ref(null), saving = ref(false)
  const result = ref(null) // { kind: 'created'|'saved'|'deleted', name, row }
  const searchText = ref(''), sortField = ref(defaultSort.sort), direction = ref(defaultSort.direction), filterValues = ref(Object.fromEntries(Object.keys(filterOptions).map((field) => [field, ''])))
  const detailHeading = ref(null), rowLinks = { table: new Map(), card: new Map() }
  let listRequest = 0, detailRequest = 0, targetTenant = '', originalForm = '', searchTimer = 0, focusedDetailId = ''
  let returning = null

  const routeId = computed(() => typeof route.params.id === 'string' ? route.params.id : '')
  const isDetail = computed(() => !!routeId.value)
  const showList = computed(() => !isDetail.value || split.value)
  const loading = computed(() => listLoading.value || detailLoading.value || saving.value || selecting.value)
  const busy = computed(() => !available.value || loading.value || outcomeUnknown.value)
  const canBrowse = computed(() => available.value && !listLoading.value && !saving.value && !selecting.value && !singleUnknown.value)
  const listQuery = () => Object.fromEntries(Object.entries(route.query).filter(([key]) => key !== 'tenant'))
  // Tenant first, then the list query in URL order, so list ↔ detail round trips return the same URL.
  const listLocation = computed(() => ({ name: options.routes.list, query: { tenant: tenant.value, ...listQuery() } }))
  const detailLocation = (row) => ({ name: options.routes.detail, params: { id: row.id }, query: { tenant: tenant.value, ...listQuery() } })
  const hasFilters = computed(() => !!route.query.q || Object.keys(route.query).some((key) => key.startsWith('filter.')))
  const canRead = computed(() => actionScope(options.module, 'read') !== 'none')
  const canCreate = computed(() => canAct(options.module, 'create'))
  const canWrite = (row) => validRecordId(row.id) && canAct(options.module, 'update', row)
  const canDelete = (row) => validRecordId(row.id) && canAct(options.module, 'delete', row)
  const error = computed(() => {
    if (!failure.value) return ''
    const { err, read } = failure.value
    return err.stale ? '' : err.queryInvalid ? t('error.invalidQuery') : err.invalidResponse ? t('error.invalidResponse') : read && !err.response ? t('common.readFailed') : errorText(err)
  })
  const dirty = computed(() => editorOpen.value && JSON.stringify(form.value) !== originalForm)
  // Fields whose saved value differs from my input, for the side-by-side conflict comparison.
  const conflictFields = computed(() => comparison.value ? Object.keys(form.value).filter((key) => JSON.stringify(form.value[key]) !== JSON.stringify(comparison.value[key])) : [])
  useModalPause(editorOpen)
  useDirty(() => dirty.value || batchWriting.value)

  function readQuery() {
    const state = readListQuery(route.query, options.sortFields, filterOptions, defaultSort)
    offset.value = state.offset; searchText.value = state.query.q; sortField.value = state.query.sort; direction.value = state.query.direction
    for (const field of Object.keys(filterOptions)) filterValues.value[field] = state.query[`filter.${field}`] || ''
    return state
  }
  async function fetchPage(state) {
    const target = tenant.value
    const page = readPage(await options.api.list(target, state.offset, state.query), { limit: PAGE_SIZE, offset: state.offset })
    page.rows = page.rows.map(recordValue)
    if (page.rows.some(row => row.tenantId !== target)) throw invalidResponse()
    return page
  }
  // A step across a page boundary resolves the destination ID before navigating. Hand that
  // single authorized response to the route watcher instead of racing a second list request.
  let arrival, stepTarget
  async function loadList() {
    const current = ++listRequest
    if (!available.value || !tenant.value || !canRead.value) return
    listLoading.value = true; failure.value = null; heldPosition.value = false
    try {
      const state = readQuery()
      const pending = arrival
      arrival = null
      let page = pending && pending.path === route.fullPath && session.current(pending.stamp) ? pending.page : await fetchPage(state)
      if (current !== listRequest) return
      // A deep link starts both reads. When the detail wins the race, only
      // the server can confirm membership and order on a generic filtered page.
      const observed = detail.value?.id === routeId.value ? detail.value : returning?.record
      const behind = () => observed && page.rows.some(row => row.id === observed.id && row.version < observed.version)
      if (behind() && !canKeepPosition(observed, state.query)) {
        page = await fetchPage(state)
        if (current !== listRequest) return
        if (behind()) throw invalidResponse()
      }
      rows.value = page.rows; hasMore.value = page.hasMore; count.value = page.count; listLoaded.value = true
      if (behind()) replaceVisibleRow(observed)
      const item = page.rows.find(row => row.id === routeId.value)
      if (item && detail.value?.id === item.id && item.version > detail.value.version) detail.value = item
    } catch (err) { if (current === listRequest) { rows.value = []; hasMore.value = false; count.value = null; failure.value = { err, read: true } } }
    finally { if (current === listRequest) listLoading.value = false }
    if (current === listRequest && returning) await restoreRowFocus()
  }
  async function loadDetail() {
    const current = ++detailRequest
    const target = stepTarget
    stepTarget = null
    if (failure.value?.detail) failure.value = null
    if (!isDetail.value) { detail.value = null; detailLoading.value = false; focusedDetailId = ''; return }
    if (!available.value || !tenant.value || !canRead.value) return
    const origin = target?.origin ?? document.activeElement
    const known = rows.value.find((row) => row.id === routeId.value)
    detail.value = known || null
    detailLoading.value = true
    try {
      const value = recordValue((await options.api.get(tenant.value, routeId.value)).data)
      if (current !== detailRequest) return
      if (value.id !== routeId.value || value.tenantId !== tenant.value) throw invalidResponse()
      const visible = rows.value.find(row => row.id === value.id)
      detail.value = visible && visible.version > value.version ? visible : value
      if (visible && visible.version !== detail.value.version && !replaceVisibleRow(detail.value)) {
        dropVisibleRow(value.id)
        loadList()
      }
    } catch (err) {
      if (current !== detailRequest) return
      detail.value = null
      if ([403, 404].includes(err.response?.status)) {
        dropVisibleRow(routeId.value)
        // Supersede even an in-flight list. An older response must never
        // re-expose an unavailable record after the detail is closed.
        if (available.value) loadList()
        else { listRequest++; listLoading.value = false }
      }
      failure.value = { err, read: true, detail: true }
    }
    finally { if (current === detailRequest) detailLoading.value = false }
    // Move focus only when a different record opens, never on a background reload of the same one.
    if (current === detailRequest && detail.value && focusedDetailId !== detail.value.id) {
      focusedDetailId = detail.value.id
      await nextTick()
      if (current !== detailRequest || editorOpen.value) return
      // A slow read can finish after the user has moved to another action.
      const active = document.activeElement
      if (active !== origin && active !== document.body && !needsDrawerFocus(detailHeading.value)) return
      if (target?.id === focusedDetailId && target.button?.isConnected) target.button.focus()
      else detailHeading.value?.focus()
    }
  }
  const load = () => Promise.all([loadList(), loadDetail()])

  // Query changes reload the list; id changes reload the detail. A shared-view module keeps this
  // component mounted across both, so stale responses are discarded by request sequence above.
  const pageKey = computed(() => JSON.stringify(route.query))
  watch([pageKey, routeId], ([key, id], [oldKey, previous]) => {
    returning = key === oldKey && !id && previous
      ? { id: previous, record: detail.value, origin: document.activeElement }
      : null
    if (key !== oldKey) {
      // A pager may be removed or disabled during loading. Use the same
      // guarded focus restoration as a return from detail, on the first row.
      if (!id && document.activeElement?.closest('.starter-pager')) returning = { origin: document.activeElement }
      // Never make old rows actionable with the new query or page number, even for one render.
      rows.value = []; count.value = null; hasMore.value = false; listLoaded.value = false
      loadList()
    }
    if (id !== previous) loadDetail()
    if (returning && !listLoading.value) restoreRowFocus()
  })
  // Only committed router changes reach this watcher. A cancelled dirty
  // navigation preserves the editor; an admitted one discards it even when
  // list and detail reuse this component. Keep uncertain-write locks intact.
  watch(() => route.fullPath, () => { result.value = null; editorOpen.value = false })
  usePageLoader(load)
  onMounted(load)
  // Workspace "New" shortcut: open the editor once, then drop the flag from the URL.
  onMounted(async () => {
    if (route.query.create !== '1') return
    const query = { ...route.query }
    delete query.create
    await router.replace({ query })
    // After a reload the confirmed context may arrive later; open once it is available.
    let opened = false
    const stop = watch(() => available.value && !!tenant.value, (ready) => {
      if (!ready || opened) return
      opened = true
      if (canCreate.value) openEditor()
    }, { immediate: true })
    if (opened) stop()
  })
  onBeforeUnmount(() => { clearTimeout(searchTimer); returning = null; listRequest++; detailRequest++ })

  function pushQuery(next, { replace = false } = {}) {
    const query = { tenant: tenant.value, ...next }
    for (const key of Object.keys(query)) if (query[key] === '' || query[key] === undefined) delete query[key]
    const location = { name: options.routes.list, query }
    return replace ? router.replace(location) : router.push(location)
  }
  const currentQuery = () => {
    const query = { q: searchText.value.trim(), sort: sortField.value, direction: direction.value }
    for (const [field, value] of Object.entries(filterValues.value)) if (value !== '') query[`filter.${field}`] = value
    return query
  }
  // Typing searches after a short pause without adding history entries; Enter commits immediately.
  function scheduleSearch() { clearTimeout(searchTimer); searchTimer = setTimeout(() => submitSearch({ replace: true }), SEARCH_DELAY) }
  function submitSearch({ replace = false } = {}) {
    clearTimeout(searchTimer)
    const next = currentQuery()
    let applied = null
    try { applied = readListQuery(route.query, options.sortFields, filterOptions, defaultSort).query } catch { /* invalid URL: replace it */ }
    if (applied && JSON.stringify(next) === JSON.stringify(applied)) return
    return pushQuery(next, { replace })
  }
  function filter(field, value) {
    filterValues.value[field] = value
    return submitSearch()
  }
  function sortBy(field, nextDirection) {
    clearTimeout(searchTimer)
    const dir = nextDirection || (sortField.value === field && direction.value === 'asc' ? 'desc' : 'asc')
    sortField.value = field; direction.value = dir
    return pushQuery(currentQuery())
  }
  function page(delta) { return pushQuery({ ...listQuery(), offset: Math.max(0, Math.min(MAX_OFFSET, offset.value + delta)) || undefined }) }
  function resetQuery() { clearTimeout(searchTimer); return router.push({ name: options.routes.list, query: { tenant: tenant.value } }) }
  function closeDetail() { return router.push(listLocation.value) }
  function canStep(row, delta) {
    // A rapid next/previous may supersede a pending detail GET. Editing and
    // batch actions still wait for that GET to confirm the displayed version.
    if (!row || !canBrowse.value) return false
    const index = rows.value.findIndex(r => r.id === row.id)
    if (index < 0) return false
    const adjacent = rows.value[index + delta]
    if (adjacent) return validRecordId(adjacent.id)
    return delta < 0 ? offset.value > 0 : hasMore.value && offset.value + PAGE_SIZE <= MAX_OFFSET
  }
  async function step(row, delta, button) {
    if (!canStep(row, delta)) return
    const origin = document.activeElement
    const index = rows.value.findIndex(r => r.id === row.id)
    let destination = rows.value[index + delta]
    let nextOffset = offset.value
    const stamp = session.capture(), path = route.fullPath, request = listRequest
    const current = () => session.current(stamp) && available.value && route.fullPath === path && request === listRequest
    try {
      let page
      if (!destination) {
        nextOffset = Math.max(0, offset.value + delta * PAGE_SIZE)
        selecting.value = true
        page = await fetchPage({ ...readListQuery(route.query, options.sortFields, filterOptions, defaultSort), offset: nextOffset })
        if (!current()) return
        const edge = delta < 0 ? offset.value - nextOffset - 1 : 0
        destination = page.rows[edge]
        if (!destination) { await loadList(); return }
        // A held sort key can put the current record at the next page's
        // boundary. Move past it, or re-anchor it at the end of the result.
        if (destination.id === row.id) destination = page.rows[edge + delta] || destination
      }
      if (!validRecordId(destination.id)) throw invalidResponse()
      const location = detailLocation(destination)
      if (page) {
        if (nextOffset) location.query.offset = String(nextOffset)
        else delete location.query.offset
        arrival = { stamp, page, path: router.resolve(location).fullPath }
      }
      stepTarget = { button, id: destination.id, origin }
      await router.push(location)
    } catch (err) { if (current()) failure.value = { err, read: true } }
    finally { selecting.value = false; arrival = null; stepTarget = null }
  }
  const dismissResult = () => { result.value = null }
  // Module-specific writes (for example upload) reuse the shared outcome handling.
  const setResult = (kind, row) => { result.value = { kind, name: options.displayName(row), row: validRecordId(row?.id) ? row : null } }
  const setSearchText = (value) => { searchText.value = value }
  const setDetailHeading = (el) => { detailHeading.value = el }
  const rowLink = (id, layout) => (el) => {
    if (el) rowLinks[layout].set(id, el.$el || el)
    else rowLinks[layout].delete(id)
  }
  // Both layouts are mounted. Let CSS choose the visible link at return time, even after a resize.
  function focusRow(id) {
    const fallback = rows.value.find(row => validRecordId(row.id))?.id
    const links = [rowLinks.table.get(id), rowLinks.card.get(id), rowLinks.table.get(fallback), rowLinks.card.get(fallback)]
    links.find(link => link?.getClientRects().length)?.focus()
  }
  async function restoreRowFocus() {
    const target = returning
    await nextTick()
    if (target !== returning || listLoading.value) return
    returning = null
    // A late list must not take focus away from a new task.
    if (document.activeElement === document.body || document.activeElement === target.origin) focusRow(target.id)
  }
  async function restoreEditorFocus() {
    await nextTick()
    const id = editing.value?.id
    if (!id || editorOpen.value || !available.value || tenant.value !== targetTenant) return
    if (document.activeElement !== document.body && !document.activeElement?.closest('.starter-record-editor')) return
    if (routeId.value === id) detailHeading.value?.focus()
    else if (!isDetail.value && rows.value.some(row => row.id === id)) focusRow(id)
  }

  // List or detail loading does not block opening the editor (buttons stay disabled meanwhile);
  // pending saves and unknown outcomes do.
  function openEditor(row = null) {
    if (!available.value || saving.value || selecting.value || outcomeUnknown.value) return
    editing.value = row ? { ...row } : null; targetTenant = tenant.value
    form.value = options.toForm(row); originalForm = JSON.stringify(form.value)
    failure.value = null; fieldErrors.value = []; conflict.value = false; comparison.value = null; unknownRows.value = null; editorOpen.value = true
  }
  async function save() {
    if (!available.value || loading.value || conflict.value || outcomeUnknown.value) return false
    const { values, errors } = options.validate({ ...form.value })
    fieldErrors.value = errors
    if (errors.length) return false
    const row = editing.value, target = targetTenant
    const key = pageKey.value
    const applyUpdate = keepOrder && row ? (saved) => {
      recordValue(saved)
      if (saved.tenantId !== target || saved.id !== row.id || saved.ownerId !== row.ownerId || saved.version !== row.version + 1) throw invalidResponse()
      if (key !== pageKey.value || listLoading.value || !replaceVisibleRow(saved)) return false
      if (routeId.value === saved.id) { detailRequest++; detailLoading.value = false; detail.value = saved }
      return true
    } : null
    const saved = await mutate(() => row ? options.api.update(target, row, values) : options.api.create(target, values), target, { applyUpdate })
    // The notice names the record even when a write-only response carries no display fields.
    if (saved) result.value = { kind: row ? (options.savedResult || 'saved') : 'created', name: options.displayName({ ...row, ...values, ...saved }), row: validRecordId(saved.id) ? saved : null }
    return !!saved
  }
  function dropVisibleRow(id) {
    rows.value = rows.value.filter(row => row.id !== id)
    count.value = null
  }
  // Keep the authorized page in its reading order until the user asks for the server order.
  // Opt-in pages search a single literal field and use exact-match filters.
  function canKeepPosition(saved, query) {
    if (!keepOrder) return false
    if (!saved[definition.searchField].includes(query.q)) return false
    return !Object.keys(filterOptions).some(key => query[`filter.${key}`] && String(saved[key]) !== query[`filter.${key}`])
  }
  function replaceVisibleRow(saved) {
    const index = rows.value.findIndex(item => item.id === saved.id)
    if (index < 0 || !listLoaded.value || !keepOrder) return false
    const { query } = readListQuery(route.query, options.sortFields, filterOptions, defaultSort)
    if (!canKeepPosition(saved, query)) return false
    if (rows.value[index][query.sort] !== saved[query.sort] && (offset.value || rows.value.length > 1)) heldPosition.value = true
    rows.value[index] = saved
    return true
  }
  function resort() {
    if (offset.value && sortField.value === 'updatedAt' && direction.value === 'desc') {
      return router.push({ ...listLocation.value, query: { ...route.query, offset: undefined } })
    }
    return load()
  }
  async function mutate(run, target, { reload = true, applyUpdate = null } = {}) {
    if (outcomeUnknown.value) return null
    result.value = null; saving.value = true; failure.value = null
    try {
      const response = await run()
      const saved = response?.data && typeof response.data === 'object' ? response.data : {}
      const replaced = tenant.value === target && applyUpdate?.(saved)
      editorOpen.value = false
      if (reload && tenant.value === target && !replaced) await load()
      return saved
    } catch (err) {
      failure.value = { err, read: false }; conflict.value = err.response?.status === 409; comparison.value = null
      if (isUnknownMutation(err)) pauseSingle()
      const field = err.response?.data?.error?.field
      if (options.fields.includes(field) && !fieldErrors.value.includes(field)) fieldErrors.value = [...fieldErrors.value, field]
      return null
    } finally { saving.value = false }
  }
  async function destroy(row) {
    const target = tenant.value, name = options.displayName(row)
    const text = options.deleteText || { message: (n) => t('crud.deleteNamed', { name: n }), title: () => t('crud.deleteTitle', { module: options.moduleLabel() }), confirm: () => t('common.delete') }
    try { await confirmAction(text.message(name), text.title(), { type: 'warning', confirmButtonText: text.confirm(), cancelButtonText: t('common.cancel'), confirmButtonClass: 'el-button--danger' }) }
    catch (err) { if (err !== 'cancel' && err !== 'close') failure.value = { err, read: false }; return }
    const removed = await mutate(() => options.api.remove(target, row), target, { reload: false })
    if (!removed) return
    // Leaving the deleted record's detail keeps the same list query, so the shared view does not
    // reload by itself; always reload the list so the removed row and the count disappear.
    if (routeId.value === row.id && tenant.value === target) await router.push(listLocation.value)
    if (tenant.value === target) await loadList()
    result.value = { kind: options.deleteText?.result || 'deleted', name, row: null }
  }
  async function compareCurrent() {
    if (!editing.value || !available.value || loading.value) return
    saving.value = true
    const row = editing.value
    try {
      const current = recordValue((await options.api.get(targetTenant, row.id)).data)
      if (current.id !== row.id || current.tenantId !== targetTenant || current.ownerId !== row.ownerId) throw invalidResponse()
      comparison.value = current
    } catch (err) { failure.value = { err, read: true } } finally { saving.value = false }
  }
  // Keep my input and adopt the current version; the write is never replayed automatically.
  function keepMine() { if (!comparison.value) return; editing.value = { ...comparison.value }; comparison.value = null; conflict.value = false; failure.value = null }
  // Discard my input and continue from the current record.
  function useTheirs() { if (!comparison.value) return; editing.value = { ...comparison.value }; form.value = options.toForm(comparison.value); originalForm = JSON.stringify(form.value); comparison.value = null; conflict.value = false; failure.value = null }
  async function copyId(row) {
    try { await navigator.clipboard.writeText(row.id); result.value = { kind: 'copied', name: options.displayName(row), row: null } }
    catch { result.value = { kind: 'copyFailed', name: row.id, row: null } }
  }
  async function recoverReading() { try { await refreshContext() } catch (err) { failure.value = { err, read: true } } }
  async function inspectUnknown() {
    if (!canRead.value || !available.value || loading.value) return
    saving.value = true
    const q = [...String(options.unknownQuery ? options.unknownQuery(form.value) : '').trim()].slice(0, 100).join('')
    try { unknownRows.value = readPage(await options.api.list(targetTenant, 0, { q, sort: options.sortFields.includes('createdAt') ? 'createdAt' : 'id', direction: 'desc' })).rows.map(recordValue) }
    catch (err) { failure.value = { err, read: true } } finally { saving.value = false }
  }
  async function finishUnknown() {
    try {
      const message = !editorOpen.value ? 'workspace.checkUnknown' : 'crud.closeUnknown'
      await confirmAction(t(message), t('crud.finishUnknown'))
      clearOutcome(); unknownRows.value = null
      return true
    } catch { return false }
  }
  // Closing the editor never silently drops input: unknown outcomes and unsaved changes are confirmed first.
  async function closeEditor() {
    if (outcomeUnknown.value && !await finishUnknown()) return false
    if (dirty.value) { try { await confirmAction(t('nav.unsaved'), t('nav.leaveTitle'), discardOptions({ confirmButtonText: t('nav.leave'), cancelButtonText: t('nav.continue') })) } catch { return false } }
    editorOpen.value = false
    return true
  }
  async function beforeEditorClose(done) { if (await closeEditor()) done() }

  return {
    workspace: { options, definition, recordValue, heldPosition, resort, canBrowse, canStep, step, filter, selecting, batchWriting, pauseBatch, restoreEditorFocus },
    // context
    hasTenant, tenant, available, contextError, capabilities, split,
    // list and detail
    rows, offset, hasMore, count, detail, isDetail, showList, routeId, loading, listLoading, detailLoading, busy, listLoaded,
    listLocation, detailLocation, hasFilters, canRead, canCreate, canWrite, canDelete, validRecordId,
    searchText, sortField, direction, filterValues, scheduleSearch, submitSearch, sortBy, page, resetQuery, closeDetail,
    setDetailHeading, rowLink, dismissResult, setSearchText, setResult, mutate, targetTenant: () => targetTenant, setTargetTenant: (value) => { targetTenant = value },
    // editor
    editorOpen, editing, form, fieldErrors, conflict, comparison, conflictFields, saving, dirty, openEditor, save, closeEditor, beforeEditorClose,
    compareCurrent, keepMine, useTheirs,
    // outcomes
    failure, error, result, outcomeUnknown, unknownRows, recoverReading, inspectUnknown, finishUnknown, destroy, copyId, load
  }
}

// Stable ids and ARIA wiring for editor fields; errors come from crud.fieldErrors.
export function useCrudFields(crud) {
  const prefix = useId()
  const fieldId = field => `${prefix}-${field}`
  const helpId = field => `${prefix}-${field}-help`
  const errorId = field => `${prefix}-${field}-error`
  const hasError = field => crud.fieldErrors.value.includes(field)
  const describedBy = field => [helpId(field), hasError(field) ? errorId(field) : ''].filter(Boolean).join(' ')
  const clearError = field => { crud.fieldErrors.value = crud.fieldErrors.value.filter(item => item !== field) }
  return { fieldId, helpId, errorId, hasError, describedBy, clearError }
}

export { invalidResponse }
