<!-- One titled block of an identity detail page, matching StarterRecordDetail's surface,
     field grid and action spacing. -->
<template>
  <section class="identity-section" :aria-labelledby="headingId">
    <header class="identity-section-head">
      <div>
        <h2 :id="headingId">{{ title }}</h2>
        <p v-if="description" class="identity-section-description">{{ description }}</p>
        <template v-if="$slots.detail">
          <button type="button" class="identity-learn" :aria-expanded="more" :aria-controls="detailId" @click="more = !more">{{ t(more ? 'identity.common.showLess' : 'identity.common.learnMore') }}</button>
          <div v-show="more" :id="detailId" class="identity-section-detail"><slot name="detail" /></div>
        </template>
      </div>
      <div v-if="$slots.actions" class="identity-section-actions"><slot name="actions" /></div>
    </header>
    <slot />
  </section>
</template>
<script setup>
import { ref, useId } from 'vue'
import { t } from '@/starter/locale'
defineProps({ title: { type: String, required: true }, description: { type: String, default: '' } })
const headingId = useId(), detailId = useId(), more = ref(false)
</script>
<style scoped>
.identity-section { background: var(--starter-surface); border: 1px solid var(--starter-border); border-radius: var(--starter-radius); padding: var(--starter-space-lg) var(--starter-space-xl); box-shadow: var(--starter-shadow); min-inline-size: 0; }
.identity-section + .identity-section { margin-block-start: 1rem; }
.identity-section-head { display: flex; flex-wrap: wrap; align-items: flex-start; justify-content: space-between; gap: .75rem 1rem; margin-block-end: 1rem; }
.identity-section-head h2 { margin: 0; font-size: 1.0625rem; line-height: 1.5; font-weight: 650; color: var(--starter-text); }
.identity-section-description { margin: .25rem 0 0; color: var(--starter-muted); font-size: .875rem; line-height: 1.6; max-inline-size: 48rem; }
.identity-learn { margin: .25rem 0 0; padding: 0; min-block-size: 24px; border: 0; background: none; color: var(--starter-accent); font: inherit; font-size: .875rem; cursor: pointer; text-decoration: underline; }
.identity-learn:focus-visible { outline: 2px solid var(--starter-focus); outline-offset: 2px; }
.identity-section-detail { margin-block-start: .5rem; color: var(--starter-muted); font-size: .875rem; line-height: 1.6; max-inline-size: 48rem; }
.identity-section-detail :deep(p) { margin: 0 0 .5rem; }
.identity-section-actions { display: flex; flex-wrap: wrap; gap: .75rem; }
.identity-section-actions :slotted(.el-button) { margin: 0; }
:deep(.identity-fields) { display: grid; grid-template-columns: minmax(6rem, min(12rem, 32%)) minmax(0, 1fr); gap: .75rem 1.25rem; margin: 0; align-items: baseline; }
:deep(.identity-fields dt) { color: var(--starter-muted); font-size: .875rem; }
:deep(.identity-fields dd) { margin: 0; overflow-wrap: anywhere; min-inline-size: 0; }
:deep(.identity-form) { display: grid; gap: 1rem; max-inline-size: 32rem; }
:deep(.identity-form .starter-form-actions), :deep(.identity-buttons) { display: flex; flex-wrap: wrap; gap: .75rem; margin: 0; }
:deep(.identity-buttons .el-button) { margin: 0; }
:deep(.identity-hint) { margin: 0; color: var(--starter-muted); font-size: var(--starter-font-small); line-height: 1.6; overflow-wrap: anywhere; }
:deep(.identity-list) { list-style: none; margin: 0; padding: 0; display: grid; gap: .75rem; }
:deep(.identity-list + .identity-hint), :deep(.identity-list + .identity-hint + .identity-hint) { margin-block-start: .75rem; }
:deep(.identity-list > li) { border: 1px solid var(--starter-border); border-radius: var(--starter-control-radius); padding: var(--starter-card-gap) var(--starter-space-md); display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--starter-space); min-inline-size: 0; overflow-wrap: anywhere; }
@media (max-width: 30rem) {
  .identity-section { padding: 1rem; }
  :deep(.identity-fields) { grid-template-columns: 1fr; gap: .125rem; }
  :deep(.identity-fields dd) { margin-block-end: .625rem; }
  :deep(.identity-buttons .el-button), :deep(.identity-form .el-button) { flex: 1 1 100%; }
}
</style>
