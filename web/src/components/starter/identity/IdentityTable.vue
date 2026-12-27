<!-- One authorized collection and one set of controls in both layouts. Headings
     name the slots; the caller always renders the fields and actions explicitly. -->
<template>
  <div v-loading="busy" class="identity-table" :aria-busy="busy || undefined">
    <div v-if="rows.length" class="starter-table-region" role="region" :aria-label="label" tabindex="0">
      <table>
        <thead>
          <tr>
            <th v-for="(caption, field) in headings" :key="field" scope="col">{{ caption }}</th>
            <th scope="col" class="actions">{{ t('common.actions') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in rows" :key="row[rowKey]" :class="{ interactive }" @click="emit('row-click', row, $event)">
            <td v-for="(caption, field) in headings" :key="field">
              <span class="caption" aria-hidden="true">{{ caption }}</span>
              <div class="value"><slot :name="field" :row="row" /></div>
            </td>
            <td class="actions"><slot name="actions" :row="row" /></td>
          </tr>
        </tbody>
      </table>
    </div>
    <EmptyState v-else-if="!busy" kind="empty" :message="empty" role="status"><slot name="empty" /></EmptyState>
  </div>
</template>
<script setup>
import EmptyState from '../EmptyState.vue'
import { t } from '@/starter/locale'

defineProps({
  label: { type: String, required: true },
  headings: { type: Object, required: true },
  rows: { type: Array, required: true },
  rowKey: { type: String, default: 'id' },
  empty: { type: String, required: true },
  busy: Boolean,
  interactive: Boolean
})
const emit = defineEmits(['row-click'])
</script>
<style scoped lang="scss">
.identity-table { container-type: inline-size; min-block-size: 4rem; }
table { inline-size: 100%; table-layout: fixed; border-collapse: collapse; }
th, td { text-align: start; padding: var(--starter-space-sm) var(--starter-space-md); border-block-end: 1px solid var(--starter-border); vertical-align: middle; overflow-wrap: anywhere; }
th, .caption { font-size: var(--starter-font-small); color: var(--starter-muted); font-weight: 550; }
th { background: var(--starter-raised); min-block-size: var(--starter-control-height); }
td:first-child { font-weight: 600; }
tbody tr:last-child td { border: 0; }
tbody tr:is(:focus-within, :hover) { background: var(--starter-raised); }
.interactive { cursor: pointer; }
.actions { text-align: end; inline-size: 10rem; }
.caption { display: none; }
.value { min-inline-size: 0; }
.value :deep(.starter-status + .starter-status) { margin: .125rem var(--starter-space-xs); }
@container (max-width: 52rem) {
  .starter-table-region { box-shadow: none; border: 0; border-radius: 0; overflow: visible; }
  thead { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); }
  table, tbody { display: block; }
  tbody tr {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--starter-space) var(--starter-space-sm);
    padding: var(--starter-space-md);
    background: var(--starter-surface);
    border: 1px solid var(--starter-border);
    border-radius: var(--starter-radius);
    box-shadow: var(--starter-shadow);
  }
  tbody tr + tr { margin-block-start: var(--starter-space-sm); }
  td { border: 0; padding: 0; min-inline-size: 0; }
  td:not(:first-child, .actions) { display: grid; grid-template-columns: minmax(0, 26%) minmax(0, 1fr); gap: var(--starter-space-sm); grid-column: 1 / -1; align-items: baseline; }
  td:not(:first-child) .caption { display: block; }
  .actions { grid-area: 1 / 2; inline-size: auto; max-inline-size: 10rem; }
}
@container (max-width: 19rem) {
  tbody tr { grid-template-columns: minmax(0, 1fr); padding: var(--starter-space-sm); }
  td:not(:first-child, .actions) { grid-template-columns: minmax(0, 1fr); gap: .125rem; }
  .actions { grid-area: auto; max-inline-size: none; }
  .actions :slotted(.el-button) { inline-size: 100%; }
}
</style>
