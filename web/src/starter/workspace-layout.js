import { computed, nextTick, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { validRecordId } from './records'
import { formatNumber } from './format'
import { locale } from './locale'
import { modalOpen } from './presentation'

export function useWorkspaceLayout(crud) {
  const route = useRoute()
  const module = crud.workspace.options.module
  const installed = ['customers', 'workorders', 'projects', 'attachments'].includes(module)
  // Generated lists start with their declared columns and non-modal detail panel.
  // A layout preference never enables new bulk operations or changes query semantics.
  const key = installed ? 'starter.records.layout' : 'starter.records.layout.' + module
  const mode = ref(installed ? 'split' : 'table'), anchor = ref(''), list = ref(null)
  try {
    const preference = localStorage.getItem(key)
    if (['split', 'table'].includes(preference)) mode.value = preference
  } catch { /* Optional preference. */ }
  const directory = computed(() => mode.value === 'split')
  const inDrawer = computed(() => installed && !directory.value && crud.isDetail.value && crud.split.value)
  const sideBySide = computed(() => crud.split.value && (directory.value || (!installed && crud.isDetail.value)))
  const record = computed(() => {
    if (crud.isDetail.value) return crud.detail.value
    if (!sideBySide.value || crud.listLoading.value) return null
    const rows = crud.rows.value
    return rows.find(row => row.id === anchor.value) || rows.find(row => validRecordId(row.id))
  })
  const activeId = computed(() => crud.routeId.value || record.value?.id || anchor.value)
  const index = computed(() => crud.rows.value.findIndex(row => row.id === activeId.value))
  const total = computed(() => {
    const count = crud.count.value
    return count ? formatNumber(count.value, locale.value) + (count.capped ? '+' : '') : ''
  })
  const position = computed(() => index.value < 0 ? '' : formatNumber(crud.offset.value + index.value + 1, locale.value))
  const canStep = delta => crud.workspace.canStep(record.value, delta)
  // Single-key shortcuts are local to the focused workspace, never to a form,
  // menu, confirmation or another mounted list.
  function onKeydown(event) {
    const { key, target } = event
    if (event.defaultPrevented || event.isComposing || event.altKey || event.ctrlKey || event.metaKey ||
        target.closest('input, textarea, select, [contenteditable], [role="menu"]') ||
        crud.editorOpen.value || (modalOpen.value && !inDrawer.value)) return
    if (key === '/' && !inDrawer.value) {
      const search = list.value?.querySelector('input[type="search"]:enabled')
      if (search) { event.preventDefault(); search.focus() }
      return
    }
    if (target.matches('a.starter-data-name') && (key === 'ArrowDown' || key === 'ArrowUp')) {
      const row = target.closest('[data-record]')
      const next = key === 'ArrowDown' ? row.nextElementSibling : row.previousElementSibling
      event.preventDefault()
      next?.querySelector('a.starter-data-name')?.focus()
      return
    }
    if (!target.closest('.starter-detail-panel, .starter-detail-page') || !record.value) return
    if (key === 'e' && !crud.busy.value && crud.canWrite(record.value)) {
      event.preventDefault()
      crud.openEditor(record.value)
    } else if (key === 'ArrowLeft' || key === 'ArrowRight') {
      const direction = key === 'ArrowLeft' ? -1 : 1
      event.preventDefault()
      if (canStep(direction)) crud.workspace.step(record.value, direction)
    }
  }
  function visibleId() {
    const region = list.value?.querySelector('.starter-data')
    if (!region) return ''
    const bounds = region.getBoundingClientRect()
    const top = Math.max(bounds.top, 0) + (region.querySelector('thead:not(.starter-visually-hidden)')?.offsetHeight || 0)
    let first
    for (const row of region.querySelectorAll('[data-record]')) {
      const rect = row.getBoundingClientRect()
      if (!rect.height || rect.bottom <= top + 4 || rect.top >= Math.min(innerHeight, bounds.bottom)) continue
      if (row.dataset.record === activeId.value) return activeId.value
      first ||= row.dataset.record
    }
    return first || ''
  }
  function reveal(id) {
    if (!id) return
    const rows = list.value?.querySelectorAll('[data-record]') || []
    for (const row of rows) {
      if (row.dataset.record === id && row.getClientRects().length) row.scrollIntoView({ block: 'nearest' })
    }
  }
  async function switchMode(value) {
    if (crud.busy.value) return
    const id = visibleId() || activeId.value
    if (value === 'table' && crud.isDetail.value && await crud.closeDetail()) return
    anchor.value = id
    mode.value = value
    try { localStorage.setItem(key, value) } catch { /* The current view still works. */ }
    await nextTick()
    reveal(id)
  }
  watch(() => JSON.stringify(route.query), () => {
    anchor.value = ''
    const region = list.value?.querySelector('.starter-data-region')
    if (region) region.scrollTop = 0
  })
  watch(crud.routeId, async (id, previous) => {
    if (!id) {
      if (previous && !crud.listLoading.value) anchor.value = previous
      return
    }
    anchor.value = id
    await nextTick()
    reveal(id)
  })
  watch(crud.rows, async () => {
    if (!crud.rows.value.some(row => row.id === anchor.value)) anchor.value = ''
    await nextTick()
    if (crud.isDetail.value) reveal(crud.routeId.value)
  })
  // Feedback and the re-sort control can shrink the scroller after the drawer closes.
  watch(crud.result, async result => {
    if (result?.kind !== 'saved' || !result.row) return
    anchor.value = result.row.id
    await nextTick()
    reveal(result.row.id)
  })
  return reactive({
    list, directory, inDrawer, sideBySide, record, activeId, total, position, canStep, switchMode, onKeydown,
    module, customers: module === 'customers', workorders: module === 'workorders'
  })
}
