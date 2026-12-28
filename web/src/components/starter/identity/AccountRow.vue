<template>
  <div class="account-row" :class="{ 'wide-value': wide, 'has-actions': $slots.actions || more }">
    <div class="row-name">
      <span :id="nameId">{{ label }}</span>
      <slot name="badges" />
    </div>
    <div class="row-value"><slot /></div>
    <div v-if="$slots.actions || more" class="row-actions">
      <slot name="actions" />
      <button v-if="more" type="button" class="row-more" :aria-expanded="expanded" :aria-controls="detailsId" :aria-describedby="description ? nameId + ' ' + descriptionId : nameId" @click="expanded = !expanded">
        <span>{{ more }}</span>
        <el-icon aria-hidden="true"><ArrowDown /></el-icon>
      </button>
    </div>
    <div v-if="more" v-show="expanded" :id="detailsId" class="row-details">
      <p v-if="description" :id="descriptionId">{{ description }}</p>
      <slot name="detail" />
    </div>
  </div>
</template>

<script setup>
import { ref, useId } from 'vue'
import { ArrowDown } from '@element-plus/icons-vue'

defineProps({
  label: { type: String, required: true },
  more: { type: String, default: '' },
  description: { type: String, default: '' },
  wide: Boolean
})
const expanded = ref(false), detailsId = useId(), nameId = useId(), descriptionId = useId()
</script>

<style scoped lang="scss">
.account-row {
  display: grid;
  grid-template-columns: var(--starter-field-label) minmax(0, 1fr) fit-content(46%);
  align-items: center;
  gap: var(--starter-space-xs) var(--starter-space-md);
  min-block-size: 4.25rem;
  padding-block: var(--starter-space);
  box-sizing: border-box;
  overflow-wrap: anywhere;
}
.account-row + .account-row { border-block-start: 1px solid var(--starter-border); }
.row-name, .row-actions, .row-more { display: flex; align-items: center; gap: var(--starter-space); }
.row-name { flex-wrap: wrap; font-weight: 550; }
.row-value, .row-details { min-inline-size: 0; color: var(--starter-muted); }
.account-row:not(.has-actions) .row-value { grid-column: 2 / -1; }
.row-actions { justify-content: end; flex-wrap: wrap; gap: var(--starter-space-xs) var(--starter-space-md); }
.row-actions, .row-actions > *, .row-name { min-inline-size: 0; }
.row-more {
  font: inherit; color: var(--starter-accent);
  background: none; border: 0; padding: 0; cursor: pointer;
  min-block-size: max(44px, var(--starter-control-height));
}
.row-more:hover { text-decoration: underline; }
.row-more[aria-expanded="true"] .el-icon { transform: rotate(180deg); }
.row-details { grid-column: 2 / -1; padding-block-end: var(--starter-space-sm); line-height: 1.65; }
.row-details p, .row-details :slotted(p) { margin: 0; }
.row-details p + :slotted(p) { margin-block-start: var(--starter-space); }
@container (max-width: 41rem) {
  .account-row {
    grid-template-columns: minmax(0, 1fr) fit-content(49%);
    min-block-size: 4.25rem; padding-block: var(--starter-space-sm);
    column-gap: var(--starter-space);
  }
  .row-value, .account-row:not(.has-actions) .row-value { grid-area: 2 / 1; }
  .wide-value .row-value, .account-row:not(.has-actions) .row-value { grid-column: 1 / -1; }
  .row-actions { grid-area: 1 / 2 / 3; }
  .row-actions :slotted(.el-button) { padding-inline: var(--starter-space-sm); }
  .wide-value .row-actions { grid-row: 1; }
  .row-details { grid-column: 1 / -1; padding-block: var(--starter-space); }
  .row-actions:has(> :nth-child(2)) { grid-area: 3 / 1 / 4 / -1; justify-content: start; }
  .account-row:has(.row-actions > :nth-child(2)) .row-value { grid-column: 1 / -1; }
}
@container (max-width: 17rem) {
  .account-row { grid-template-columns: minmax(0, 1fr); }
  .row-actions, .wide-value .row-actions { grid-area: 3 / 1; justify-content: start; }
}
</style>
