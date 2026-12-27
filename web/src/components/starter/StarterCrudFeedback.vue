<template>
    <Feedback :kind="['copyFailed', 'contactFailed'].includes(crud.result.value?.kind) ? 'error' : 'success'" v-if="notice" dismissible :message="notice" @dismiss="crud.dismissResult"><template v-if="crud.result.value?.row && crud.result.value.row.id !== crud.routeId.value" #actions><RouterLink :to="crud.detailLocation(crud.result.value.row)">{{ t('crud.viewRecord') }}</RouterLink></template></Feedback>
    <Feedback v-if="crud.error.value && !crud.editorOpen.value" kind="error" :message="crud.error.value"><template #actions><el-button :disabled="crud.busy.value" @click="crud.load">{{ t('common.retry') }}</el-button><el-button v-if="crud.hasFilters.value || crud.failure.value?.err?.queryInvalid" :disabled="crud.loading.value" @click="crud.resetQuery">{{ t('common.reset') }}</el-button></template></Feedback>
    <Feedback v-if="crud.outcomeUnknown.value && !crud.editorOpen.value && !batchUnknown" kind="error" :message="t('crud.unknown')"><template #actions><el-button @click="crud.finishUnknown">{{ t('crud.finishUnknown') }}</el-button></template></Feedback>
    <Feedback v-if="selection?.report" :kind="selection.report.failed ? 'error' : 'success'" :message="batchMessage" :dismissible="!crud.outcomeUnknown.value" @dismiss="selection.dismiss()">
      <template v-if="selection.report.id" #actions>
        <RouterLink v-if="selection.report.id !== crud.routeId.value" :to="crud.detailLocation(selection.report)">{{ t('crud.viewRecord') }}</RouterLink>
        <el-button v-if="batchUnknown" :disabled="!crud.available.value || crud.loading.value" @click="resolveBatch">{{ t('crud.finishUnknown') }}</el-button>
      </template>
    </Feedback>
</template>
<script setup>
import { computed } from 'vue'
import { t } from '@/starter/locale'
import Feedback from './Feedback.vue'
const props = defineProps({ crud: { type: Object, required: true }, singular: { type: String, required: true }, selection: Object })
const selection = props.selection
const notice = computed(() => props.crud.result.value ? t(`crud.${props.crud.result.value.kind}`, { module: props.singular, name: props.crud.result.value.name }) : '')
const batchUnknown = computed(() => selection?.report?.kind === 'uncertain' && props.crud.outcomeUnknown.value)
async function resolveBatch() {
  if (await props.crud.finishUnknown()) selection.dismiss()
}
const batchMessage = computed(() => {
  const report = selection.report
  const counts = report.failed && report.done !== undefined ? ' ' + t('workspace.counts', report) : ''
  return t(`workspace.${report.kind}`, report) + counts
})
</script>
