<!-- Modal side sheet for creating and editing a record, paired with useCrudPage. It carries the shared
     outcomes: error summary linked to fields, 409 comparison with explicit choices, unknown-write
     recovery and the unsaved-changes guard. Fields are page-supplied in the default slot. -->
<template>
  <el-drawer :model-value="crud.editorOpen.value" append-to-body class="starter-application starter-record-editor" :size="size" :title="title" :close-on-click-modal="false" :show-close="!crud.saving.value" :before-close="crud.beforeEditorClose" @opened="focusFirst" @closed="crud.workspace.restoreEditorFocus()">
    <div v-if="summary.length" ref="summaryEl" class="starter-error-summary" role="alert" tabindex="-1" :aria-labelledby="summaryId">
      <h3 :id="summaryId">{{ t('crud.errorSummary') }}</h3>
      <ul><li v-for="field in summary" :key="field"><a :href="`#${fieldId(field)}`" @click.prevent="focusField(field)">{{ fieldError(field) }}</a></li></ul>
    </div>
    <Feedback v-else-if="crud.error.value" kind="error" :message="crud.error.value" />
    <div v-if="!crud.available.value" class="starter-panel"><Feedback v-if="crud.contextError.value" kind="error" :message="crud.contextError.value" /><el-button :disabled="crud.saving.value" @click="crud.recoverReading">{{ t('shell.refresh') }}</el-button></div>
    <div v-if="crud.outcomeUnknown.value" class="starter-panel">
      <p>{{ t('crud.unknown') }}</p>
      <FormActions>
        <el-button v-if="crud.available.value" :disabled="crud.saving.value" @click="crud.recoverReading">{{ t('shell.refresh') }}</el-button>
        <el-button v-if="crud.canRead.value" :disabled="!crud.available.value || crud.saving.value" @click="crud.inspectUnknown">{{ t('crud.inspectUnknown') }}</el-button>
      </FormActions>
      <div v-if="crud.unknownRows.value !== null"><p>{{ t('crud.unknownCheck') }}</p><ul><li v-for="row in crud.unknownRows.value" :key="row.id"><EntityId :value="row.id" :label="displayName(row)" /></li></ul></div>
    </div>
    <div v-if="crud.conflict.value" class="starter-panel starter-conflict">
      <p><strong>{{ t('crud.conflictTitle') }}</strong> {{ t('crud.conflictHelp') }}</p>
      <el-button v-if="!crud.comparison.value" :disabled="!crud.available.value || crud.saving.value" @click="crud.compareCurrent">{{ t('crud.compare') }}</el-button>
      <template v-else>
        <div class="starter-conflict-compare">
          <section><h3>{{ t('crud.mine') }}</h3><slot name="compare" :record="crud.form.value" :changed="crud.conflictFields.value" /></section>
          <section><h3>{{ t('crud.theirs') }}</h3><slot name="compare" :record="crud.comparison.value" :changed="crud.conflictFields.value" /></section>
        </div>
        <FormActions>
          <el-button type="primary" :disabled="crud.saving.value" @click="crud.keepMine">{{ t('crud.keepMine') }}</el-button>
          <el-button :disabled="crud.saving.value" @click="crud.useTheirs">{{ t('crud.useTheirs') }}</el-button>
        </FormActions>
      </template>
    </div>
    <el-form ref="formEl" :inert="!crud.available.value" label-position="top" @submit.prevent="submit">
      <slot />
      <button type="submit" hidden tabindex="-1" aria-hidden="true" />
    </el-form>
    <template #footer>
      <FormActions>
        <el-button :disabled="crud.saving.value" @click="crud.closeEditor">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="crud.saving.value" :disabled="!crud.available.value || crud.conflict.value || crud.outcomeUnknown.value" @click="submit">{{ t('common.save') }}</el-button>
      </FormActions>
    </template>
  </el-drawer>
</template>
<script setup>
import { computed, nextTick, ref, useId } from 'vue'
import { t } from '@/starter/locale'
import { needsDrawerFocus } from '@/starter/presentation'
import Feedback from './Feedback.vue'
import FormActions from './FormActions.vue'
import EntityId from './EntityId.vue'

const props = defineProps({
  crud: { type: Object, required: true },
  title: { type: String, required: true },
  fieldId: { type: Function, required: true },
  fieldError: { type: Function, required: true },
  displayName: { type: Function, required: true },
  size: { type: String, default: 'min(36rem, 100vw)' }
})
const summaryId = useId(), summaryEl = ref(null), formEl = ref(null)
// Form dialogs start at the first field (WAI-ARIA APG dialog pattern).
function focusFirst() {
  const form = formEl.value?.$el
  if (!needsDrawerFocus(form)) return
  const preferred = props.crud.editing.value && props.crud.workspace.definition.editFocus
  if (preferred) {
    const field = document.getElementById(props.fieldId(preferred))
    if (field && !field.disabled) { field.focus(); return }
  }
  form.querySelector('input:not([disabled]), textarea:not([disabled]), select:not([disabled])')?.focus()
}
const summary = computed(() => props.crud.fieldErrors.value)
async function focusField(field) {
  await nextTick()
  const el = document.getElementById(props.fieldId(field))
  ;(el?.matches('input, textarea, select, button, [tabindex]') ? el : el?.querySelector('input, textarea, select, button, [tabindex]'))?.focus()
}
// Field errors move focus to the first invalid field; the summary is announced and links to every field.
async function submit() {
  const saved = await props.crud.save()
  if (!saved && summary.value.length) await focusField(summary.value[0])
}
</script>
<style scoped>
.starter-error-summary { border: 2px solid var(--starter-danger); border-radius: .5rem; padding: .75rem 1rem; margin-block-end: 1rem; }
.starter-error-summary h3 { margin: 0 0 .5rem; font-size: 1rem; }
.starter-error-summary ul { margin: 0; padding-inline-start: 1.25rem; }
.starter-error-summary a { color: var(--starter-danger); }
.starter-error-summary:focus-visible { outline: 2px solid var(--starter-focus); outline-offset: 2px; }
.starter-conflict { margin-block-end: 1rem; background: var(--starter-tint); }
.starter-conflict p { margin-block: 0 .75rem; }
.starter-conflict-compare { display: grid; grid-template-columns: repeat(auto-fit, minmax(12rem, 1fr)); gap: .75rem; }
:deep(.starter-changed) { display: inline-block; margin-inline-start: .375rem; padding: 0 .375rem; border: 1px solid var(--starter-warning); border-radius: .25rem; color: var(--starter-warning); font-size: .75rem; }
.starter-conflict-compare h3 { margin: 0 0 .25rem; font-size: .875rem; color: var(--starter-muted); }
</style>
