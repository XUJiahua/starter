import { computed, inject, onBeforeUnmount, reactive, ref, shallowRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useEventListener } from '@vueuse/core'
import request from '@/api/starter/client'
import { getMemberships } from '@/api/starter/projects'
import { epochs, session } from './session'
import { application, refreshContext } from './context'
import { canAct } from './permissions'
import { validRecordId } from './records'
import { t } from './locale'
import { readSelection, transferText } from './workspace-batch'

function downloadCSV(text, module) {
  const link = document.createElement('a')
  link.href = URL.createObjectURL(new Blob(['\uFEFF', text], { type: 'text/csv;charset=utf-8' }))
  link.download = module + '.csv'
  try { link.click() } finally { setTimeout(() => URL.revokeObjectURL(link.href), 1000) }
}

export function useWorkspaceSelection(crud, getColumns) {
  const route = useRoute()
  const { options, recordValue, selecting, batchWriting } = crud.workspace
  const selected = reactive(new Map())
  const phase = ref(''), progress = ref(0), localReport = shallowRef(null)
  const interruptions = inject('workspaceInterruptions', new Map())
  const report = computed({
    get: () => localReport.value || (canAct(options.module, 'read') && interruptions.get(options.module)) || null,
    set: value => { localReport.value = value; interruptions.delete(options.module) }
  })
  // Permission changes remount the page. Restore the pause from anonymous
  // progress only. Record names and links belong to the original view.
  watch(() => report.value?.kind, kind => {
    if (kind === 'uncertain') crud.workspace.pauseBatch()
  }, { immediate: true, flush: 'sync' })
  const prepared = shallowRef(null), status = ref('')
  const dismiss = () => { report.value = null }
  const setStatus = value => { status.value = value }
  const { statusChange, transferFields } = crud.workspace.definition
  const reviewStatus = computed(() => report.value?.targetStatus && statusChange.label({ status: report.value.targetStatus }, false, getColumns()))
  const readable = row => validRecordId(row.id) && canAct(options.module, 'read', row)
  const writable = row => !!statusChange && readable(row) && crud.canWrite(row)
  const canUpdate = computed(() => !!statusChange && canAct(options.module, 'update'))
  const overLimit = computed(() => canUpdate.value && selected.size > statusChange.limit)
  const canChange = computed(() => canUpdate.value && !overLimit.value && [...selected.values()].every(item => item.writable))
  const page = computed(() => crud.rows.value.filter(readable))
  const count = computed(() => page.value.filter(row => selected.has(row.id)).length)
  const all = computed(() => page.value.length > 0 && page.value.length === count.value)
  const partial = computed(() => count.value > 0 && !all.value)
  function toggle(row, checked) {
    if (crud.busy.value) return
    report.value = null
    for (const item of row ? [row] : page.value) {
      if (!checked) selected.delete(item.id)
      else if (readable(item)) selected.set(item.id, { version: item.version, writable: writable(item) })
    }
  }
  let sequence = 0, mounted = true
  function finish() {
    sequence++
    if (phase.value) selecting.value = false
    phase.value = ''; prepared.value = null; status.value = ''; progress.value = 0
    batchWriting.value = false
  }
  function clear() {
    if (!phase.value) selected.clear()
  }
  function cancel() {
    if (!batchWriting.value) finish()
  }
  function suspend() {
    if (!phase.value) return
    sequence++
    if (batchWriting.value) return // an already sent command may finish in the background
    selected.clear()
    report.value = { kind: 'stopped', failed: true }
    cancel()
  }
  useEventListener(document, 'visibilitychange', () => { if (document.hidden) suspend() })
  useEventListener(window, 'pagehide', suspend)
  // A component survives pagination and detail navigation. Invalidate pending work even
  // when the shared router view does not remount. Keep only IDs and versions across pages.
  const scope = computed(() => JSON.stringify([crud.tenant.value, epochs.viewEpoch, epochs.sessionEpoch]))
  const query = computed(() => JSON.stringify(Object.entries(route.query).filter(([key]) => !['tenant', 'offset'].includes(key)).sort()))
  watch([scope, query], ([active], [before]) => {
    selected.clear()
    // An unresolved write may follow a filter change, but its name and link must
    // never survive a change in identity, permissions or tenant.
    if (active !== before || !crud.outcomeUnknown.value) localReport.value = null
  }, { flush: 'sync' })
  watch([scope, () => route.fullPath, crud.available], ([active, path, available], [before, previous]) => {
    if (!phase.value) return
    sequence++
    if (batchWriting.value) return
    // The API initiates a permission refresh synchronously on 403, before
    // readSelection can catch the rejection. Explain why the operation stopped.
    if (!available && active === before && path === previous && ['checking', 'confirm'].includes(phase.value)) {
      selected.clear()
      interruptions.set(options.module, { kind: 'interrupted', failed: true })
    }
    cancel()
  }, { flush: 'sync' })
  watch(crud.result, result => {
    if (result?.kind === 'deleted') clear()
    if (result?.kind === 'saved') selected.delete(result.row?.id)
  })
  onBeforeUnmount(() => { mounted = false; sequence++ })

  async function prepare(action) {
    if (document.hidden || crud.busy.value || crud.editorOpen.value || !selected.size || (action === 'change' && !canChange.value)) return
    const id = ++sequence, stamp = session.capture(), tenant = crud.tenant.value, path = route.fullPath
    const subject = application.context.principal.subject, authentication = application.context.authentication
    const inScope = () => {
      if (!session.credentialsCurrent()) { refreshContext().catch(() => {}); return false }
      return mounted && session.current(stamp) && crud.tenant.value === tenant
    }
    const current = () => inScope() && sequence === id && crud.available.value
    // An HttpOnly external cookie can change independently of local storage.
    // Compare the server's live account and method without adopting any roles
    // from this response. Only the normal context refresh may change the view.
    const verifyAccount = async () => {
      if (!current()) return false
      if (application.context.authenticationMode === 'local' && session.state.mode === 'local') return true
      try {
        const { data } = await getMemberships()
        if (!current()) return false
        if (data?.account?.id && 'gva:' + data.account.id === subject && data.authentication === authentication) return true
        refreshContext().catch(() => {})
      } catch { /* A failed check must not authorize the next step. */ }
      return false
    }
    const entries = [...selected]
    progress.value = action === 'change' ? null : 0
    phase.value = 'checking'; selecting.value = true; report.value = null; crud.dismissResult()
    try {
      const rows = action === 'change'
        ? await statusChange.preview({ request, entries, tenant, current, verifyAccount, options, allowed: writable })
        : await readSelection({
          entries, tenant, current, verifyAccount, get: options.api.get, recordValue,
          allowed: readable, progress: n => { progress.value = n }
        })
      if (!current()) return
      if (!await verifyAccount() || !current()) throw Object.assign(new Error('stopped'), { reason: 'stopped' })
      if (action === 'change') {
        prepared.value = { rows, current, verifyAccount, inScope, tenant, path, stamp }
        phase.value = 'confirm'
        return
      }
      const ownerText = owner => !owner ? t('common.notProvided') : owner.former ? t('owner.former') : owner.name || t('owner.unnamed')
      const text = transferText(rows, getColumns(), ownerText, t('workspace.owner'), action === 'export', transferFields)
      if (!current()) return
      phase.value = action
      if (action === 'export') downloadCSV(text, options.module)
      else await navigator.clipboard.writeText(text)
      if (current()) report.value = { kind: action === 'export' ? 'exported' : 'copied', count: rows.length }
    } catch (error) {
      if (!current()) return
      const reason = phase.value === 'checking' ? error.reason || 'readFailed' : 'transferFailed'
      // A stale page can no longer represent what was checked. Require an explicit
      // new selection, even if the same IDs still appear in the refreshed list.
      if (phase.value === 'checking') selected.clear()
      report.value = { kind: reason, failed: true }
    } finally {
      if (sequence === id && !prepared.value) finish()
    }
  }

  async function commit() {
    const proposal = prepared.value
    if (phase.value !== 'confirm' || !proposal?.current() || !canChange.value || !status.value) return
    const { rows, current, inScope, tenant } = proposal
    let changes
    try { changes = statusChange.plan(rows, status.value, options) }
    catch {
      selected.clear()
      report.value = { kind: 'changed', failed: true }
      finish()
      return
    }
    if (!changes.length) return
    phase.value = 'writing'; progress.value = 0; batchWriting.value = true
    try {
      const result = await statusChange.apply({
        request, changes, tenant, current, verifyAccount: proposal.verifyAccount, allowed: writable, status: status.value, options
      })
      const { done, reason, row, error, remaining } = result
      const skipped = done === undefined ? undefined : rows.length - changes.length + result.skipped
      const samePage = session.sameSession(proposal.stamp) && route.fullPath === proposal.path &&
        crud.tenant.value === tenant && canAct(options.module, 'read')
      const uncertain = reason === 'uncertain'
      if (error?.response?.status === 403) {
        // Never carry a previously readable record's ID, name or link across revocation.
        if (samePage) interruptions.set(options.module, { kind: uncertain ? 'uncertain' : 'revoked', failed: true, done, skipped, remaining })
        selected.clear()
        return
      }
      // A network failure can mark the page unavailable without changing the
      // session. Keep its unknown outcome, but discard a departed view's data.
      if (uncertain && samePage) {
        interruptions.set(options.module, { kind: 'uncertain', failed: true, done, skipped, remaining })
      }
      if (!inScope()) return
      localReport.value = {
        kind: reason || 'completed', failed: !!reason, done, skipped, remaining,
        name: row && options.displayName(row), id: row?.id,
        targetStatus: uncertain ? status.value : undefined,
        review: uncertain ? changes.map(item => ({ id: item.id, name: options.displayName(item) })) : undefined
      }
      selected.clear()
      // The command may have finished while this tab was hidden. Check the
      // account before the next list read; never replay the command.
      if (!document.hidden && reason !== 'stopped' && current() && await proposal.verifyAccount() && current()) await crud.load()
    } finally { finish() }
  }
  return reactive({ selected, readable, toggle, canUpdate, canChange, overLimit, all, partial, page, clear, prepare, cancel, commit, prepared, status, setStatus, dismiss, phase, progress, report, reviewStatus })
}
