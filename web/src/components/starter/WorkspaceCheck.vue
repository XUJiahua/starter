<template>
  <label class="starter-check">
    <input type="checkbox" :aria-label="row ? t('workspace.select', { name: displayName(row) }) : t('workspace.selectPage')"
      :disabled="disabled || (row ? !selection.readable(row) : !selection.page.length)"
      :checked="row ? selection.selected.has(row.id) : selection.all" :indeterminate="!row && selection.partial"
      @change="selection.toggle(row, $event.target.checked)" />
    <slot />
  </label>
</template>
<script setup>
import { t } from '@/starter/locale'
defineProps({ selection: { type: Object, required: true }, row: Object, displayName: Function, disabled: Boolean })
</script>
<style scoped>
.starter-check { display: inline-flex; align-items: center; justify-content: center; min-inline-size: 44px; min-block-size: 44px; cursor: pointer; gap: .5rem; font-size: .95rem; }
.starter-check input { inline-size: 1.25rem; block-size: 1.25rem; min-inline-size: 17px; min-block-size: 17px; margin: 0; cursor: inherit; }
.starter-check:has(:disabled) { cursor: not-allowed; }
.starter-check:has(:focus-visible) { outline: 2px solid var(--starter-focus); outline-offset: -2px; border-radius: var(--starter-control-radius); }
</style>
