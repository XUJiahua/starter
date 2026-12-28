<template>
  <div class="starter-batch" :class="{ 'has-selection': selection.selected.size }">
    <WorkspaceCheck class="starter-page-check" :selection="selection" :disabled="crud.busy.value">{{ t('workspace.selectPage') }}</WorkspaceCheck>
    <template v-if="selection.selected.size">
      <strong role="status">{{ t('workspace.selected', { count: selection.selected.size }) }}</strong>
      <IconAction v-if="selection.phase !== 'checking'" class="starter-clear-selection" :icon="Close" :disabled="!!selection.phase" :label="t('workspace.clear')" @click="selection.clear" />
      <div v-if="selection.phase === 'checking'" class="starter-batch-actions">
        <span role="status">{{ t(selection.progress === null ? 'workspace.checkingBatch' : 'workspace.checking', { done: selection.progress, count: selection.selected.size }) }}</span>
        <el-button @click="selection.cancel">{{ t('common.cancel') }}</el-button>
      </div>
      <div v-else class="starter-batch-actions">
        <el-button :icon="CopyDocument" :disabled="crud.busy.value" @click="selection.prepare('copy')">{{ t('workspace.copy') }}</el-button>
        <el-button :icon="Download" :disabled="crud.busy.value" @click="selection.prepare('export')">{{ t('workspace.export') }}</el-button>
        <el-button v-if="selection.canUpdate" ref="changeButton" :icon="EditPen" :disabled="crud.busy.value || !selection.canChange" @click="selection.prepare('change')">{{ t('workspace.change') }}</el-button>
      </div>
      <span v-if="selection.overLimit" role="status">{{ t('workspace.tooMany', { limit: crud.workspace.definition.statusChange.limit }) }}</span>
      <span v-else-if="selection.canUpdate && !selection.canChange">{{ t('workspace.mixed') }}</span>
    </template>
  </div>
  <el-dialog :model-value="!!selection.prepared" :title="t('workspace.change')" append-to-body
    class="starter-application starter-batch-dialog" width="min(32rem, calc(100vw - 1.5rem))"
    :close-on-click-modal="false" :show-close="!writing" :close-on-press-escape="!writing" @close="selection.cancel" @closed="restoreChangeFocus">
    <form v-if="selection.prepared" :id="formId" @submit.prevent="selection.commit">
      <p>{{ t('workspace.confirm', { count: selection.prepared.rows.length }) }}</p>
      <ul tabindex="0" :aria-label="t('workspace.chosenOrders')">
        <li v-for="row in selection.prepared.rows" :key="row.id"><span>{{ displayName(row) }}</span><span>{{ statusLabel(row) }}</span></li>
      </ul>
      <label class="starter-filter">{{ t('workspace.newStatus') }}
        <select :value="selection.status" @change="selection.setStatus($event.target.value)" class="starter-native-field" :disabled="writing" required>
          <option value="" disabled>{{ t('workspace.chooseStatus') }}</option>
          <option v-for="status in crud.workspace.options.filterOptions.status" :key="status" :value="status" :title="statusLabel({ status })">{{ statusLabel({ status }, true) }}</option>
        </select>
      </label>
      <p v-if="selection.status" :id="planId" role="status">{{ t(writing ? 'workspace.writing' : 'workspace.planned', { status: statusLabel({ status: selection.status }), count: changes, skipped: selection.prepared.rows.length - changes, done: selection.progress }) }}</p>
    </form>
    <template #footer>
      <div class="starter-batch-actions">
        <el-button :disabled="writing" @click="selection.cancel">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" native-type="submit" :form="formId" :aria-describedby="selection.status ? planId : undefined" :loading="writing" :disabled="!selection.status || !changes || writing">{{ t('workspace.apply') }}</el-button>
      </div>
    </template>
  </el-dialog>
</template>
<script setup>
import { computed, nextTick, ref, useId } from 'vue'
import { Close, CopyDocument, Download, EditPen } from '@element-plus/icons-vue'
import { useModalPause } from '@/starter/presentation'
import { t } from '@/starter/locale'
import WorkspaceCheck from './WorkspaceCheck.vue'
import IconAction from './IconAction.vue'
const props = defineProps({ selection: { type: Object, required: true }, crud: { type: Object, required: true }, displayName: { type: Function, required: true }, statusLabel: Function })
const formId = useId()
const planId = useId()
const changeButton = ref(null)
const writing = computed(() => props.selection.phase === 'writing')
const changes = computed(() => props.selection.prepared?.rows.filter(row => row.status !== props.selection.status).length || 0)
async function restoreChangeFocus() {
  // Preflight replaces the original trigger. Keep any focus the user has since moved.
  await nextTick()
  if (props.selection.phase || !props.selection.selected.size || document.activeElement !== document.body) return
  changeButton.value?.$el?.focus()
}
useModalPause(computed(() => !!props.selection.prepared))
</script>
<style scoped>
.starter-batch, .starter-batch-actions { display: flex; align-items: center; flex-wrap: wrap; gap: .375rem; }
.starter-batch { border-radius: var(--starter-radius); background: var(--starter-tint); color: var(--starter-accent); margin-block-end: .875rem; padding: .25rem .375rem .25rem .875rem; gap: .5rem .875rem; }
.starter-batch-actions { margin-inline-start: auto; justify-content: end; }
@media (max-width: 50rem) {
  .starter-batch { gap: var(--starter-space-xs) var(--starter-space); }
  .starter-batch :deep(.starter-clear-selection) { margin-inline-start: auto; }
}
@media (max-width: 24rem) {
  .starter-batch-actions { inline-size: 100%; }
  .starter-batch-actions .el-button { flex: 1 1 auto; }
}
@media (max-width: 23rem) {
  .starter-batch-actions .el-button { padding-inline: var(--starter-space-sm); }
  .starter-batch-actions :deep(.el-icon) { display: none; }
  .starter-batch-actions :deep(.el-icon + span) { margin-inline-start: 0; }
}
@media (min-width: 50.0625rem) {
  .starter-batch:not(.has-selection), .starter-batch .starter-page-check { display: none; }
}
/* Keep the plan and submit button in a single scroll flow, even at large text sizes. */
.starter-batch-dialog form { color: var(--starter-text); }
.starter-batch-dialog ul { max-block-size: 25dvh; margin: 1rem .25rem; padding: 0; overflow: auto; }
.starter-batch-dialog li { display: flex; justify-content: space-between; gap: .5rem; padding-block: .625rem; overflow-wrap: anywhere; border-block-end: 1px solid var(--starter-border); }
.starter-batch-dialog li span:last-child { color: var(--starter-muted); flex: none; max-inline-size: 45%; }
.starter-batch-dialog .starter-filter { grid-template-columns: minmax(0, 1fr); padding: .25rem; }
.starter-batch-dialog .starter-filter select { min-inline-size: 0; padding-inline: .5rem 1.625rem; background-position: right .375rem center; }
@media (max-width: 30rem), (max-height: 38rem) {
  :global(.starter-application.starter-batch-dialog) { margin-block: 4dvh; }
}
</style>
