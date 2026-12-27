import { computed, nextTick, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { validRecordId } from './records'
import { formatNumber } from './format'
import { locale } from './locale'

const key = 'starter.records.layout'
export function useWorkspaceLayout(crud) {
  const route = useRoute()
  const mode = ref('split'), anchor = ref(''), list = ref(null)
  try { if (localStorage.getItem(key) === 'table') mode.value = 'table' } catch { /* Optional preference. */ }
  const directory = computed(() => mode.value === 'split')
  const inDrawer = computed(() => !directory.value && crud.isDetail.value && crud.split.value)
  const sideBySide = computed(() => directory.value && crud.split.value)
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
  function canStep(delta) {
    if (crud.busy.value || index.value < 0) return false
    const row = crud.rows.value[index.value + delta]
    if (row) return validRecordId(row.id)
    return delta < 0 ? crud.offset.value > 0 : crud.hasMore.value && crud.offset.value + 20 <= 100000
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
    list, directory, inDrawer, sideBySide, record, activeId, total, position, canStep, switchMode,
    customers: crud.workspace.options.module === 'customers'
  })
}
