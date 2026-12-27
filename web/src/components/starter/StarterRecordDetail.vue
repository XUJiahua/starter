<!-- Record detail on its own addressable route. Wide viewports show it as a non-modal panel next to the
     list (list-detail layout); narrow ones as a page with a back link. Focus moves to the heading when a
     record opens; Escape in the panel returns to the list and focus goes back to the record's row link.
     Business fields are the default slot; system information is a collapsible group. -->
<template>
  <WorkspaceDetailHost :drawer="layout?.inDrawer" :title="detailTitle" :close="crud.closeDetail" @opened="focusInDrawer">
  <component :is="split ? 'aside' : 'article'" :class="split ? 'starter-detail-panel' : 'starter-detail-page'" :aria-labelledby="headingId" @keydown.esc="onEscape">
    <div v-if="layout" class="starter-detail-navigation">
      <span v-if="split">{{ detailTitle }}</span>
      <RouterLink v-else class="starter-detail-back" :to="crud.listLocation.value"><span aria-hidden="true">← </span>{{ backLabel }}</RouterLink>
      <div class="starter-detail-steps">
        <IconAction :icon="ArrowLeft" :label="t('workspace.previous', { module: moduleLabel })" :disabled="!layout.canStep(-1)" @click="crud.workspace.step(record, -1, $event.currentTarget)" />
        <span aria-live="polite">{{ layout.position }}<template v-if="layout.position && layout.total"> / {{ layout.total }}</template></span>
        <IconAction :icon="ArrowRight" :label="t('workspace.next', { module: moduleLabel })" :disabled="!layout.canStep(1)" @click="crud.workspace.step(record, 1, $event.currentTarget)" />
        <IconAction v-if="split && crud.isDetail.value" :icon="Close" :label="t('crud.closeDetail')" @click="crud.closeDetail" />
      </div>
    </div>
    <RouterLink v-else-if="!split" class="starter-detail-back" :to="crud.listLocation.value"><span aria-hidden="true">← </span>{{ backLabel }}</RouterLink>
    <slot name="feedback" />
    <div class="starter-detail-head">
      <!-- The page h1 stays the module title; the record name is the panel or page section heading and
           is not repeated in the field list. -->
      <RecordMark v-if="layout && record" :id="record.id" :ticket="!layout.customers" />
      <h2 :id="headingId" :ref="crud.setDetailHeading" tabindex="-1">{{ record ? displayName(record) : crud.error.value ? detailTitle : loadingLabel }}</h2>
      <el-button v-if="layout && record && crud.canWrite(record)" class="starter-detail-edit" aria-keyshortcuts="e" :icon="EditPen" :disabled="crud.busy.value" @click="crud.openEditor(record)">{{ t('common.edit') }}</el-button>
      <IconAction v-if="split && !layout" :icon="Close" :label="t('crud.closeDetail')" @click="crud.closeDetail" />
    </div>
    <div v-if="!record && !crud.error.value" class="starter-data-skeleton" aria-hidden="true"><span v-for="n in 4" :key="n" /></div>
    <template v-else-if="record">
      <slot :record="record" />
      <dl v-if="layout" class="starter-detail-fields starter-detail-owner">
        <dt><el-icon aria-hidden="true"><User /></el-icon>{{ t('workspace.owner') }}</dt><dd><OwnerName :owner="record.owner" avatar /></dd>
      </dl>
      <details class="starter-detail-info" :open="layout?.customers && split">
        <summary>{{ t('crud.recordInfo') }}<RecordTime v-if="layout" list :value="record.updatedAt" /></summary>
        <dl class="starter-detail-fields">
          <template v-if="!layout"><dt>{{ t('common.owner') }}</dt><dd><OwnerName :owner="record.owner" /><EntityId :value="record.ownerId" /></dd></template>
          <dt><el-icon v-if="layout" aria-hidden="true"><Clock /></el-icon>{{ t('common.updatedAt') }}</dt><dd><RecordTime :value="record.updatedAt" /></dd>
          <dt><el-icon v-if="layout" aria-hidden="true"><Calendar /></el-icon>{{ t('common.createdAt') }}</dt><dd><RecordTime :value="record.createdAt" /></dd>
          <dt><el-icon v-if="layout" aria-hidden="true"><CollectionTag /></el-icon>{{ t('common.version') }}</dt><dd>{{ formatNumber(record.version, locale) }}</dd>
          <dt>{{ t('common.id') }}</dt><dd><EntityId :value="record.id" /></dd>
          <template v-if="layout"><dt>{{ t('common.owner') }}</dt><dd><EntityId :value="record.ownerId" /></dd></template>
        </dl>
      </details>
      <FormActions v-if="$slots.actions"><slot name="actions" :record="record" /></FormActions>
    </template>
  </component>
  </WorkspaceDetailHost>
</template>
<script setup>
import { computed, useId } from 'vue'
import { ArrowLeft, ArrowRight, Calendar, Clock, Close, CollectionTag, EditPen, User } from '@element-plus/icons-vue'
import { locale, t } from '@/starter/locale'
import { formatNumber } from '@/starter/format'
import IconAction from './IconAction.vue'
import EntityId from './EntityId.vue'
import RecordTime from './RecordTime.vue'
import OwnerName from './OwnerName.vue'
import RecordMark from './RecordMark.vue'
import WorkspaceDetailHost from './WorkspaceDetailHost.vue'
import FormActions from './FormActions.vue'

const props = defineProps({ crud: { type: Object, required: true }, layout: Object, moduleLabel: String, displayName: { type: Function, required: true }, backLabel: { type: String, required: true }, loadingLabel: { type: String, required: true } })
const headingId = useId()
const detailTitle = computed(() => {
  const module = props.moduleLabel || ''
  return t('workspace.detail', { module: module.charAt(0).toUpperCase() + module.slice(1) })
})
const split = computed(() => props.crud.split.value)
const record = computed(() => props.layout ? props.layout.record : props.crud.detail.value)
function focusInDrawer() {
  const heading = document.getElementById(headingId)
  if (!heading?.closest('aside')?.contains(document.activeElement)) heading?.focus()
}
// Escape closes only the panel, and never while a menu, popover or dialog inside it handles the key.
function onEscape(event) { if (props.crud.isDetail.value && (props.layout || split.value) && !event.defaultPrevented && !document.querySelector('.el-overlay:not([style*="display: none"])')) props.crud.closeDetail() }
</script>
<style scoped>
.starter-detail-panel, .starter-detail-page { background: var(--starter-surface); border: 1px solid var(--starter-border); border-radius: var(--starter-radius); padding: 1rem 1.25rem; min-inline-size: 0; }
.starter-detail-panel { position: sticky; inset-block-start: 1rem; max-block-size: calc(100dvh - 2rem); overflow: auto; }
.starter-detail-back { display: inline-flex; align-items: center; min-block-size: 44px; margin-block-end: .5rem; }
.starter-detail-head { display: flex; align-items: flex-start; justify-content: space-between; gap: .5rem; margin-block-end: 1rem; }
/* Long names are clamped here; the full value stays in the field list below. */
.starter-detail-head h2 { margin: 0; overflow-wrap: anywhere; }
.starter-detail-page .starter-detail-head h2 { font-size: 1.5rem; line-height: 1.35; }
.starter-detail-head h2 { font-size: 1.25rem; line-height: 1.4; font-weight: 650; }
.starter-detail-head :is(h1, h2):focus-visible { outline: 2px solid var(--starter-focus); outline-offset: 2px; }
.starter-detail-info { margin-block-start: 1.25rem; border-block-start: 1px solid var(--starter-border); padding-block-start: .5rem; }
.starter-detail-info summary { min-block-size: 44px; display: flex; align-items: center; gap: .375rem; cursor: pointer; font-weight: 600; color: var(--starter-muted); list-style: none; }
.starter-detail-info summary::-webkit-details-marker { display: none; }
.starter-detail-info summary::before { content: '▸'; transition: transform .15s; }
.starter-detail-info[open] summary::before { transform: rotate(90deg); }
@media (prefers-reduced-motion: reduce) { .starter-detail-info summary::before { transition: none; } }
.starter-detail-info summary:focus-visible { outline: 2px solid var(--starter-focus); outline-offset: 2px; }
:deep(.starter-detail-fields) { display: grid; grid-template-columns: minmax(6rem, min(14rem, 35%)) minmax(0, 1fr); gap: .5rem 1rem; margin: 0; }
:deep(.starter-detail-fields dt) { color: var(--starter-muted); }
:deep(.starter-detail-fields dd) { margin: 0; overflow-wrap: anywhere; min-inline-size: 0; }
.starter-data-skeleton { display: grid; gap: .75rem; }
.starter-data-skeleton span { block-size: 1.25rem; border-radius: .375rem; background: var(--starter-raised); }
@media (max-width: 30rem) { :deep(.starter-detail-fields) { grid-template-columns: 1fr; gap: .125rem; } :deep(.starter-detail-fields dd) { margin-block-end: .5rem; } }
</style>
