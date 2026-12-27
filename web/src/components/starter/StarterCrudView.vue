<!-- Page skeleton for a business module on useCrudPage: header actions, outcome notices, search, table/cards,
     pager, addressable detail and editor. Pages supply only module-specific parts through slots:
     cell-<key> (list cells), query (extra filters), before-list (content above the list, e.g. upload), detail (business fields, own <dl>), detail-actions (extra buttons),
     editor (form fields), compare (conflict comparison of one record), unknown-row (unknown-write row). -->
<template>
  <PageContainer class="starter-crud" :title="title || t('crud.title', { module: moduleLabel })">
    <template #actions>
      <IconAction :icon="Refresh" :label="t('common.refresh')" :disabled="!crud.available.value || crud.loading.value" @click="crud.load" />
      <slot name="create"><el-button type="primary" :disabled="crud.busy.value || !crud.canCreate.value" @click="crud.openEditor()">{{ t('crud.create', { module: singular }) }}</el-button></slot>
    </template>
    <Feedback v-if="notice" kind="success" dismissible :message="notice" @dismiss="crud.dismissResult"><template v-if="crud.result.value?.row && crud.result.value.row.id !== crud.routeId.value" #actions><RouterLink :to="crud.detailLocation(crud.result.value.row)">{{ t('crud.viewRecord') }}</RouterLink></template></Feedback>
    <Feedback v-if="crud.error.value && !crud.editorOpen.value" kind="error" :message="crud.error.value"><template #actions><el-button :disabled="crud.busy.value" @click="crud.load">{{ t('common.retry') }}</el-button><el-button v-if="crud.hasFilters.value || crud.failure.value?.err?.queryInvalid" :disabled="crud.loading.value" @click="crud.resetQuery">{{ t('common.reset') }}</el-button></template></Feedback>
    <Feedback v-if="crud.outcomeUnknown.value && !crud.editorOpen.value" kind="error" :message="t('crud.unknown')"><template #actions><el-button @click="crud.finishUnknown">{{ t('crud.finishUnknown') }}</el-button></template></Feedback>
    <EmptyState v-if="disabledMessage" kind="disabled" :message="disabledMessage" />
    <EmptyState v-else-if="!crud.hasTenant.value" kind="forbidden" :message="forbiddenMessage" />
    <Feedback v-else-if="!crud.canRead.value" kind="info" :message="t('crud.noRead', { module: moduleLabel })" />
    <div v-else :class="['starter-crud-layout', { 'has-detail': crud.isDetail.value && crud.split.value }]">
      <section v-if="crud.showList.value" class="starter-crud-list" :aria-label="moduleLabel">
        <slot name="before-list" />
        <StarterListQuery :searchable="searchable" :model-value="crud.searchText.value" @update:model-value="crud.setSearchText" :label="t('crud.search', { module: moduleLabel })" :placeholder="searchPlaceholder" :help="t('crud.searchHint')" :active="crud.hasFilters.value" @input="crud.scheduleSearch" @submit="crud.submitSearch" @reset="crud.resetQuery">
          <slot name="query" />
          <StarterSortSelect class="starter-crud-narrow" :fields="sortFields" :label="sortLabel" :sort="crud.sortField.value" :direction="crud.direction.value" @sort="crud.sortBy" />
        </StarterListQuery>
        <EmptyState v-if="crud.listLoaded.value && !crud.listLoading.value && !crud.rows.value.length && !crud.error.value" :kind="crud.hasFilters.value ? 'no-results' : 'empty'">
          <el-button v-if="!searchable && crud.hasFilters.value" @click="crud.resetQuery">{{ t('common.reset') }}</el-button>
        </EmptyState>
        <StarterDataTable v-else :rows="crud.rows.value" :columns="columns" :label="t('crud.table', { module: moduleLabel })" :sort-field="crud.sortField.value" :direction="crud.direction.value" :active-id="crud.routeId.value" :loading="crud.listLoading.value" :to="crud.detailLocation" :linkable="row => validRecordId(row.id)" :row-link="crud.rowLink" @sort="crud.sortBy">
          <template v-for="column in slotColumns" :key="column.key" #[`cell-${column.key}`]="{ row }"><slot :name="`cell-${column.key}`" :row="row" /></template>
          <template #cell-updatedAt="{ row }"><RecordTime list :value="row.updatedAt" /></template>
          <template #actions="{ row }"><RecordMenu :name="displayName(row)" :disabled="crud.busy.value" :items="menuItems(row)" @select="key => onMenu(key, row)" /></template>
        </StarterDataTable>
        <StarterPager v-if="crud.rows.value.length || crud.offset.value" :offset="crud.offset.value" :count="crud.rows.value.length" :has-more="crud.hasMore.value" :total="crud.count.value" :disabled="crud.busy.value" @page="crud.page" />
      </section>
      <StarterRecordDetail v-if="crud.isDetail.value" :crud="crud" :display-name="displayName" :back-label="t('crud.return', { module: moduleLabel })" :loading-label="t('crud.loading', { module: singular })">
        <template #default="{ record }"><slot name="detail" :record="record" /></template>
        <template #actions="{ record }">
          <el-button v-if="crud.canWrite(record)" type="primary" :disabled="crud.busy.value" @click="crud.openEditor(record)">{{ editLabel || t('common.edit') }}</el-button>
          <slot name="detail-actions" :record="record" />
          <el-button v-if="crud.canDelete(record)" type="danger" plain :disabled="crud.busy.value" @click="crud.destroy(record)">{{ deleteLabel || t('common.delete') }}</el-button>
        </template>
      </StarterRecordDetail>
    </div>
    <StarterRecordEditor :crud="crud" :title="crud.editing.value ? (editorTitle || t('crud.edit', { module: singular })) : t('crud.create', { module: singular })" :field-id="fieldId" :field-error="fieldError" :display-name="displayName" :size="editorSize">
      <slot name="editor" />
      <template #compare="{ record, changed }"><dl class="starter-detail-fields"><slot name="compare" :record="record" :changed="changed" /></dl></template>
    </StarterRecordEditor>
    <slot />
  </PageContainer>
</template>
<script setup>
import { computed, useSlots } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import { validRecordId } from '@/starter/records'
import { t } from '@/starter/locale'
import PageContainer from './PageContainer.vue'
import IconAction from './IconAction.vue'
import RecordTime from './RecordTime.vue'
import Feedback from './Feedback.vue'
import EmptyState from './EmptyState.vue'
import StarterListQuery from './StarterListQuery.vue'
import StarterSortSelect from './StarterSortSelect.vue'
import StarterDataTable from './StarterDataTable.vue'
import StarterPager from './StarterPager.vue'
import RecordMenu from './RecordMenu.vue'
import StarterRecordDetail from './StarterRecordDetail.vue'
import StarterRecordEditor from './StarterRecordEditor.vue'

const props = defineProps({
  crud: { type: Object, required: true },
  moduleLabel: { type: String, required: true },
  // Page heading; defaults to the navigation-style "{module}管理".
  title: { type: String, default: '' },
  singular: { type: String, required: true },
  // Primary column first, then one or two business columns, then updatedAt (visual-system.md).
  columns: { type: Array, required: true },
  sortFields: { type: Array, required: true },
  sortLabel: { type: Function, required: true },
  displayName: { type: Function, required: true },
  searchPlaceholder: { type: String, default: '' },
  searchable: { type: Boolean, default: true },
  editorSize: { type: String, default: undefined },
  fieldId: { type: Function, required: true },
  fieldError: { type: Function, required: true },
  disabledMessage: { type: String, default: '' },
  forbiddenMessage: { type: String, default: '' },
  // Extra row menu items placed before delete: [{ key, label, disabled }]; selections are emitted as `menu`.
  extraMenu: { type: Function, default: () => [] },
  // Wording for modules whose edit/delete are named differently (attachments: rename/revoke).
  editLabel: { type: String, default: '' },
  editorTitle: { type: String, default: '' },
  deleteLabel: { type: String, default: '' }
})
const emit = defineEmits(['menu'])
const slots = useSlots()
const slotColumns = computed(() => props.columns.filter(column => slots[`cell-${column.key}`]))
const notice = computed(() => props.crud.result.value ? t(`crud.${props.crud.result.value.kind}`, { module: props.singular, name: props.crud.result.value.name }) : '')
const menuItems = row => [
  { key: 'edit', label: props.editLabel || t('common.edit'), disabled: !props.crud.canWrite(row) },
  ...props.extraMenu(row),
  { key: 'copy', label: t('crud.copyId'), disabled: !validRecordId(row.id) },
  { key: 'delete', label: props.deleteLabel || t('common.delete'), danger: true, disabled: !props.crud.canDelete(row) }
]
function onMenu(key, row) {
  if (key === 'edit') props.crud.openEditor(row)
  else if (key === 'delete') props.crud.destroy(row)
  else if (key === 'copy') props.crud.copyId(row)
  else emit('menu', key, row)
}
</script>
