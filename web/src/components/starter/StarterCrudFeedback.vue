<template>
  <Feedback v-if="notice" :kind="copyError ? 'error' : 'success'" dismissible :message="notice" @dismiss="crud.dismissResult">
    <template v-if="crud.result.value.row && crud.result.value.row.id !== crud.routeId.value" #actions>
      <RouterLink :to="crud.detailLocation(crud.result.value.row)">{{ t('crud.viewRecord') }}</RouterLink>
    </template>
  </Feedback>
  <Feedback v-if="crud.error.value && !crud.editorOpen.value" kind="error" :message="crud.error.value">
    <template #actions>
      <el-button :disabled="crud.busy.value" @click="crud.load">{{ t('common.retry') }}</el-button>
      <el-button v-if="crud.hasFilters.value || crud.failure.value?.err?.queryInvalid" :disabled="crud.loading.value" @click="crud.resetQuery">{{ t('common.reset') }}</el-button>
    </template>
  </Feedback>
  <Feedback v-if="crud.outcomeUnknown.value && !crud.editorOpen.value && !batchUnknown" kind="error" :message="t('crud.unknown')">
    <template #actions><el-button @click="crud.finishUnknown">{{ t('crud.finishUnknown') }}</el-button></template>
  </Feedback>
  <Feedback v-if="selection?.report" :kind="selection.report.failed ? 'error' : 'success'" :message="batchMessage" :dismissible="!crud.outcomeUnknown.value" @dismiss="selection.dismiss()">
    <template #actions>
      <el-button v-if="['changed', 'readFailed'].includes(selection.report.kind)" :disabled="crud.busy.value" @click="selection.dismiss(); crud.load()">{{ t('common.refresh') }}</el-button>
      <el-button v-if="crud.available.value && ['denied', 'interrupted'].includes(selection.report.kind)" :disabled="crud.busy.value" @click="selection.dismiss(); crud.recoverReading()">{{ t('shell.refresh') }}</el-button>
      <RouterLink v-if="selection.report.id && selection.report.id !== crud.routeId.value" :to="crud.detailLocation(selection.report)">{{ t('crud.viewRecord') }}</RouterLink>
      <details v-if="batchUnknown && selection.report.review?.length" class="starter-result-review">
        <summary>{{ t('workspace.review', { count: selection.report.review.length }) }}</summary>
        <ul>
          <li v-for="item in selection.report.review" :key="item.id">
            <RouterLink v-if="crud.available.value" :to="crud.detailLocation(item)">{{ item.name }}</RouterLink>
            <span v-else>{{ item.name }}</span>
          </li>
        </ul>
      </details>
      <el-button v-if="batchUnknown && crud.available.value" class="starter-finish-review" :disabled="crud.loading.value" @click="resolveBatch">{{ t('crud.finishUnknown') }}</el-button>
    </template>
  </Feedback>
</template>
<script setup>
import { computed } from 'vue'
import { t } from '@/starter/locale'
import Feedback from './Feedback.vue'
const props = defineProps({ crud: { type: Object, required: true }, singular: { type: String, required: true }, selection: Object })
const selection = props.selection
const copyError = computed(() => ['copyFailed', 'contactFailed'].includes(props.crud.result.value?.kind))
const notice = computed(() => {
  const crud = props.crud, result = crud.result.value
  if (!result) return ''
  const text = t(`crud.${result.kind}`, { module: props.singular, name: result.name })
  if (crud.workspace && result.kind === 'saved' && result.row && crud.listLoaded.value && !crud.error.value &&
      !crud.listLoading.value && !crud.rows.value.some(row => row.id === result.row.id)) return text + ' ' + t('workspace.outsidePage')
  return text
})
const batchUnknown = computed(() => selection?.report?.kind === 'uncertain' && props.crud.outcomeUnknown.value)
async function resolveBatch() {
  if (await props.crud.finishUnknown()) selection.dismiss()
}
const batchMessage = computed(() => {
  const report = selection.report
  const counts = report.failed && report.done !== undefined ? ' ' + t('workspace.counts', report) : ''
  const key = report.kind === 'uncertain' && !report.review ? 'reviewAfterChange' : report.kind
  const target = selection.reviewStatus ? ' ' + t('workspace.reviewStatus', { status: selection.reviewStatus }) : ''
  return t(`workspace.${key}`, report) + counts + target
})
</script>
<style scoped>
.starter-result-review { max-inline-size: 100%; overflow-wrap: anywhere; }
.starter-result-review summary { cursor: pointer; }
.starter-result-review ul { max-block-size: 35dvh; overflow: auto; padding-inline-start: var(--starter-space-lg); }
.starter-result-review a { display: inline-block; padding-block: var(--starter-space-sm); }
.starter-finish-review { align-self: flex-start; }
</style>
