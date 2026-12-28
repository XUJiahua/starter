<!-- Native semantic table for business lists, with a card list on narrow viewports. Both presentations
     render the same authorized rows; only the one for the current viewport is in the accessibility tree.
     The primary column is the record name and always a real link to the detail route. -->
<template>
  <div class="starter-data" :aria-busy="loading || undefined">
    <div v-if="loading && !rows.length" class="starter-data-skeleton" aria-hidden="true"><span v-for="n in 5" :key="n" /></div>
    <template v-else-if="rows.length">
      <div class="starter-data-region starter-data-wide" role="region" :aria-label="label" tabindex="0">
        <table class="starter-data-table">
          <caption class="starter-visually-hidden">{{ label }}</caption>
          <thead :class="{ 'starter-visually-hidden': directory }"><tr>
            <th v-if="$slots.select" scope="col" class="starter-row-select"><slot name="select" /></th>
            <th v-for="column in columns" :key="column.key" scope="col" :class="alignClass(column)" :aria-sort="ariaSort(column)">
              <button v-if="column.sortable && !directory" type="button" class="starter-data-sort" :disabled="disabled" @click="emit('sort', column.key)">
                <span>{{ column.label }}</span><span aria-hidden="true" :class="['starter-data-glyph', { idle: sortField !== column.key }]">{{ glyph(column) }}</span>
              </button>
              <span v-else>{{ column.label }}</span>
            </th>
            <th v-if="$slots.actions" scope="col" class="starter-data-actions"><span :class="{ 'starter-visually-hidden': !$slots.select }">{{ t('common.actions') }}</span></th>
          </tr></thead>
          <tbody><tr v-for="row in rows" :key="row.id" :data-record="row.id" :class="{ 'is-active': row.id === activeId, 'is-selected': selected?.has(row.id) }" @click="onRowClick($event, row)">
            <td v-if="$slots.select" class="starter-row-select" @click.stop><slot name="select" :row="row" /></td>
            <td v-for="column in columns" :key="column.key" :data-column="column.key" :class="[alignClass(column), { 'is-primary': column.primary }]">
              <RouterLink v-if="column.primary && linkable(row)" :ref="rowLink?.(row.id, 'table')" class="starter-data-name" :to="to(row)" :title="text(row, column)" :aria-current="row.id === activeId ? 'true' : undefined"><slot name="mark" :row="row" /><span>{{ text(row, column) }}</span></RouterLink>
              <span v-else-if="column.primary" class="starter-data-name">{{ text(row, column) }}</span>
              <slot v-else :name="`cell-${column.key}`" :row="row"><span :class="{ 'starter-data-clamp': column.clamp }">{{ text(row, column) }}</span></slot>
            </td>
            <td v-if="$slots.actions" class="starter-data-actions" @click.stop><slot name="actions" :row="row" /></td>
          </tr></tbody>
        </table>
      </div>
      <ul class="starter-data-cards" :aria-label="label">
        <li v-for="row in rows" :key="row.id" :data-record="row.id" :class="{ 'is-active': row.id === activeId, 'is-selected': selected?.has(row.id) }">
          <slot name="select" :row="row" />
          <div class="starter-data-card-main">
            <RouterLink v-if="linkable(row)" :ref="rowLink?.(row.id, 'card')" class="starter-data-name" :to="to(row)" :title="text(row, primary)" :aria-current="row.id === activeId ? 'true' : undefined"><slot name="mark" :row="row" /><span>{{ text(row, primary) }}</span></RouterLink>
            <span v-else class="starter-data-name">{{ text(row, primary) }}</span>
            <dl v-if="cardColumns.length">
              <div v-for="column in cardColumns" :key="column.key" :data-column="column.key"><dt>{{ column.label }}</dt><dd><slot :name="`cell-${column.key}`" :row="row"><span :class="{ 'starter-data-clamp': column.clamp }">{{ text(row, column) }}</span></slot></dd></div>
            </dl>
          </div>
          <div v-if="$slots.actions" class="starter-data-card-actions"><slot name="actions" :row="row" /></div>
        </li>
      </ul>
    </template>
  </div>
</template>
<script setup>
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '@/starter/locale'

const props = defineProps({
  rows: { type: Array, required: true },
  // [{ key, label, primary?, sortable?, align?: 'end', clamp?: boolean (long text, two lines), card?: boolean, value?: (row) => string }]
  columns: { type: Array, required: true },
  label: { type: String, required: true },
  sortField: { type: String, default: '' },
  direction: { type: String, default: 'asc' },
  activeId: { type: String, default: '' },
  loading: Boolean,
  directory: Boolean,
  disabled: Boolean,
  selected: Map,
  to: { type: Function, required: true },
  linkable: { type: Function, default: () => true },
  rowLink: { type: Function, default: undefined }
})
const emit = defineEmits(['sort'])
const router = useRouter()
const primary = computed(() => props.columns.find((column) => column.primary) || props.columns[0])
const cardColumns = computed(() => props.columns.filter((column) => !column.primary && column.card !== false))
const text = (row, column) => column.value ? column.value(row) : row[column.key]
const alignClass = (column) => column.align === 'end' ? 'is-end' : undefined
// aria-sort only on the current sort column (WAI-ARIA APG sortable table).
const ariaSort = (column) => column.sortable && props.sortField === column.key ? (props.direction === 'asc' ? 'ascending' : 'descending') : undefined
const glyph = (column) => props.sortField !== column.key ? '↕' : props.direction === 'asc' ? '↑' : '↓'
// Whole-row click is a pointer convenience; the record link remains the keyboard and assistive path.
function onRowClick(event, row) {
  if (props.disabled || !props.linkable(row) || event.target.closest('a, button, input, select, textarea, summary, [role="menuitem"]')) return
  if (window.getSelection()?.toString()) return
  router.push(props.to(row))
}
</script>
<style scoped>
.starter-data { background: var(--starter-surface); border: 1px solid var(--starter-border); border-radius: var(--starter-radius); overflow: hidden; }
.starter-data[aria-busy] .starter-data-table, .starter-data[aria-busy] .starter-data-cards { opacity: .6; }
.starter-data-region { overflow-x: auto; }
.starter-data-region:focus-visible { outline: 2px solid var(--starter-focus); outline-offset: -2px; }
.starter-data-table { inline-size: 100%; border-collapse: collapse; }
.starter-data-table th { text-align: start; font-weight: 600; font-size: .875rem; color: var(--starter-muted); padding: 0 1rem; background: var(--starter-raised); border-block-end: 1px solid var(--starter-border); white-space: nowrap; }
.starter-data-table td { overflow-wrap: anywhere; padding: var(--starter-row-padding, .625rem) 1rem; border-block-end: 1px solid var(--starter-border); vertical-align: middle; }
.starter-data-table tbody tr { cursor: pointer; }
.starter-data-table tbody tr:hover { background: var(--starter-raised); }
.starter-data-table tbody tr.is-active { background: var(--starter-tint); box-shadow: inset 3px 0 0 var(--starter-accent); }
.starter-data-table tbody tr:last-child td { border-block-end: 0; }
.starter-data-table td.is-primary { min-inline-size: 12rem; max-inline-size: 20rem; }
a.starter-data-name > span, .starter-data-cards span.starter-data-name { line-height: 1.5; max-block-size: 4.5em; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3; line-clamp: 3; overflow: hidden; overflow-wrap: anywhere; }
.is-end { text-align: end; font-variant-numeric: tabular-nums; }
.starter-data-clamp { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere; max-inline-size: 32rem; }
.starter-data-sort { all: unset; box-sizing: border-box; display: inline-flex; align-items: center; gap: .25rem; min-block-size: 44px; cursor: pointer; }
.starter-data-sort:focus-visible, .starter-data-name:focus-visible { outline: 2px solid var(--starter-focus); outline-offset: 2px; }
.starter-data-glyph.idle { opacity: .4; }
.starter-data-name { font-weight: 600; color: var(--starter-accent); text-decoration: none; overflow-wrap: anywhere; display: inline-flex; align-items: center; min-block-size: 24px; }
a.starter-data-name { display: flex; min-block-size: max(44px, var(--starter-control-height)); }
a.starter-data-name:hover { text-decoration: underline; }
.starter-data-actions { inline-size: 1%; white-space: nowrap; text-align: end; }
.starter-data-cards { display: none; list-style: none; margin: 0; padding: 0; }
.starter-data-cards li { display: flex; gap: .5rem; align-items: center; padding: .75rem 1rem; border-block-end: 1px solid var(--starter-border); }
.starter-data-cards li:last-child { border-block-end: 0; }
.starter-data-cards li.is-active { background: var(--starter-tint); }
.starter-data-card-main { flex: 1; min-inline-size: 0; }
.starter-data-cards dl { margin: .25rem 0 0; display: grid; gap: .125rem; }
.starter-data-cards dl > div { display: flex; flex-wrap: wrap; gap: .25rem .5rem; color: var(--starter-muted); font-size: .875rem; }
.starter-data-cards dd { margin: 0; overflow-wrap: anywhere; color: var(--starter-text); }
.starter-data-skeleton { display: grid; gap: .75rem; padding: 1rem; }
.starter-data-skeleton span { block-size: 1.25rem; border-radius: .375rem; background: linear-gradient(90deg, var(--starter-raised), var(--starter-border), var(--starter-raised)); background-size: 200% 100%; animation: starter-shimmer 1.2s infinite; }
@keyframes starter-shimmer { to { background-position: -200% 0; } }
@media (prefers-reduced-motion: reduce) { .starter-data-skeleton span { animation: none; } }
@media (max-width: 50rem) { .starter-data-wide { display: none; } .starter-data-cards { display: block; } }
@media (forced-colors: active) { .starter-data-table tbody tr.is-active { outline: 2px solid Highlight; } }
</style>
