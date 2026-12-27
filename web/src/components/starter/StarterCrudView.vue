<!-- Page skeleton for a business module on useCrudPage: header actions, outcome notices, search, table/cards,
     pager, addressable detail and editor. Pages supply only module-specific parts through slots:
     cell-<key> (list cells), query (extra filters), before-list (content above the list, e.g. upload), detail (business fields, own <dl>), detail-actions (extra buttons),
     editor (form fields), compare (conflict comparison of one record), unknown-row (unknown-write row). -->
<template>
  <PageContainer class="starter-crud" :class="{ 'starter-workspace': layout }" :title="title || t('crud.title', { module: moduleLabel })" @keydown="layout?.onKeydown($event)">
    <template v-if="layout?.total" #title-suffix><span class="starter-result-count">{{ layout.total }}</span></template>
    <template #actions>
      <IconAction :icon="Refresh" :label="t('common.refresh')" :disabled="!crud.available.value || crud.loading.value" @click="crud.load" />
      <div v-if="layout && crud.canRead.value" role="group" class="starter-mode" :aria-label="t('workspace.layout')">
        <button type="button" :aria-pressed="layout.directory" :disabled="crud.loading.value" @click="layout.switchMode('split')"><el-icon aria-hidden="true"><Postcard /></el-icon>{{ t('workspace.split') }}</button>
        <button type="button" :aria-pressed="!layout.directory" :disabled="crud.loading.value" @click="layout.switchMode('table')"><el-icon aria-hidden="true"><Grid /></el-icon>{{ t('workspace.table') }}</button>
      </div>
      <slot name="create"><el-button type="primary" :icon="layout ? Plus : undefined" :disabled="crud.busy.value || !crud.canCreate.value" @click="crud.openEditor()"><span :class="{ 'starter-create-label': layout }">{{ t('crud.create', { module: itemLabel }) }}</span></el-button></slot>
    </template>
    <StarterCrudFeedback v-if="!layout?.inDrawer" :crud="crud" :singular="itemLabel" :selection="selection" />
    <EmptyState v-if="disabledMessage" kind="disabled" :message="disabledMessage" />
    <EmptyState v-else-if="!crud.hasTenant.value" kind="forbidden" :message="forbiddenMessage" />
    <Feedback v-else-if="!crud.canRead.value" kind="info" :message="t('crud.noRead', { module: moduleLabel })" />
    <div v-else :class="['starter-crud-layout', { 'has-detail': !layout && crud.isDetail.value && crud.split.value, 'is-split': layout?.sideBySide, 'is-directory': layout?.directory }]">
      <section v-if="crud.showList.value" :id="listId" :ref="setList" class="starter-crud-list" :aria-label="moduleLabel">
        <slot name="before-list" />
        <StarterListQuery :searchable="searchable" :model-value="crud.searchText.value" @update:model-value="crud.setSearchText" :label="t('crud.search', { module: moduleLabel })" :placeholder="searchPlaceholder" :help="t('crud.searchHint')" :active="crud.hasFilters.value" :disabled="crud.workspace?.selecting.value" @input="crud.scheduleSearch" @submit="crud.submitSearch" @reset="crud.resetQuery">
          <template v-if="layout" #sort>
            <StarterSortSelect compact :fields="sortFields" :label="sortLabel" :sort="crud.sortField.value" :direction="crud.direction.value" :disabled="crud.workspace.selecting.value" @sort="crud.sortBy" />
          </template>
          <template v-if="layout && !layout.customers">
            <select class="starter-native-field" :aria-label="sortLabel('status')" :value="crud.filterValues.value.status" :disabled="crud.busy.value" @change="crud.workspace.filter('status', $event.target.value)">
              <option value="">{{ t('workspace.allStatuses') }}</option>
              <option v-for="status in crud.workspace.options.filterOptions.status" :key="status" :value="status" :title="statusLabel({ status })">{{ statusLabel({ status }, true) }}</option>
            </select>
            <div class="starter-urgency" role="group" :aria-label="sortLabel('urgent')">
              <button type="button" v-for="value in crud.workspace.options.filterOptions.urgent" :key="value"
                :aria-pressed="crud.filterValues.value.urgent === value" :disabled="crud.busy.value"
                @click="crud.workspace.filter('urgent', crud.filterValues.value.urgent === value ? '' : value)">
                {{ t(value === 'true' ? 'workspace.onlyUrgent' : 'workspace.notUrgent') }}
              </button>
            </div>
          </template>
          <slot v-else name="query" />
          <StarterSortSelect v-if="!layout" class="starter-crud-narrow" :fields="sortFields" :label="sortLabel" :sort="crud.sortField.value" :direction="crud.direction.value" @sort="crud.sortBy" />
        </StarterListQuery>
        <div v-if="crud.workspace?.heldPosition.value" class="starter-held"><span>{{ t('workspace.held') }}</span><el-button text :disabled="crud.busy.value" @click="crud.workspace.resort">{{ t('workspace.resort') }}</el-button></div>
        <WorkspaceBatch v-if="layout && !layout.directory" :selection="selection" :crud="crud" :display-name="displayName" :status-label="statusLabel" />
        <EmptyState v-if="crud.listLoaded.value && !crud.listLoading.value && !crud.rows.value.length && !crud.error.value" :kind="crud.hasFilters.value ? 'no-results' : 'empty'">
          <el-button v-if="!searchable && crud.hasFilters.value" @click="crud.resetQuery">{{ t('common.reset') }}</el-button>
        </EmptyState>
        <StarterDataTable v-else :rows="crud.rows.value" :columns="visibleColumns" :label="t('crud.table', { module: moduleLabel })" :sort-field="crud.workspace?.heldPosition.value ? '' : crud.sortField.value" :direction="crud.direction.value" :active-id="layout?.activeId || crud.routeId.value" :directory="layout?.directory" :selected="layout?.directory ? undefined : selection?.selected" :disabled="crud.workspace?.selecting.value" :loading="crud.listLoading.value" :to="crud.detailLocation" :linkable="row => validRecordId(row.id)" :row-link="crud.rowLink" @sort="crud.sortBy">
          <template v-if="layout && !layout.directory" #select="{ row }"><WorkspaceCheck :selection="selection" :row="row" :display-name="displayName" :disabled="crud.busy.value" /></template>
          <template v-if="layout?.customers" #mark="{ row }"><RecordMark :id="row.id" /></template>
          <template v-if="layout" #cell-owner="{ row }"><OwnerName :owner="row.owner" avatar /></template>
          <template v-if="layout && !layout.customers && layout.directory" #cell-priority="{ row }"><span class="starter-priority">{{ t('workspace.priority') }} {{ row.priority }}</span></template>
          <template v-if="layout && !layout.customers && layout.directory" #cell-urgent="{ row }"><span v-if="row.urgent" class="starter-urgent">{{ t('workspace.urgent') }}</span><span v-else class="starter-visually-hidden">{{ t('common.no') }}</span></template>
          <template v-for="column in slotColumns" :key="column.key" #[`cell-${column.key}`]="{ row }"><slot :name="`cell-${column.key}`" :row="row" /></template>
          <template #cell-updatedAt="{ row }"><RecordTime list :value="row.updatedAt" /></template>
          <template #actions="{ row }">
            <IconAction v-if="layout && !layout.directory && crud.canWrite(row)" :icon="EditPen" :label="t('workspace.editRow', { name: displayName(row) })" :disabled="crud.busy.value" @click="crud.openEditor(row)" />
            <RecordMenu :name="displayName(row)" :disabled="crud.busy.value" :items="menuItems(row)" @select="key => onMenu(key, row)" />
          </template>
        </StarterDataTable>
        <StarterPager v-if="crud.rows.value.length || crud.offset.value" :compact="!!layout" :offset="crud.offset.value" :count="crud.rows.value.length" :has-more="crud.hasMore.value" :total="crud.count.value" :disabled="crud.busy.value" @page="crud.page" />
      </section>
      <WorkspaceSplitter v-if="layout?.sideBySide" :controls="listId" />
      <StarterRecordDetail v-if="crud.isDetail.value || layout?.record" :layout="layout" :module-label="layout ? itemLabel : moduleLabel" :crud="crud" :display-name="displayName" :back-label="t('crud.return', { module: moduleLabel })" :loading-label="t('crud.loading', { module: itemLabel })">
        <template v-if="layout?.inDrawer" #feedback><StarterCrudFeedback :crud="crud" :singular="itemLabel" :selection="selection" /></template>
        <template #default="{ record }"><slot name="detail" :record="record" /></template>
        <template #actions="{ record }">
          <el-button v-if="!layout && crud.canWrite(record)" type="primary" :disabled="crud.busy.value" @click="crud.openEditor(record)">{{ editLabel || t('common.edit') }}</el-button>
          <slot name="detail-actions" :record="record" />
          <el-button v-if="(!layout || crud.isDetail.value) && crud.canDelete(record)" type="danger" plain :disabled="crud.busy.value" @click="crud.destroy(record)">{{ deleteLabel || t('common.delete') }}</el-button>
        </template>
      </StarterRecordDetail>
    </div>
    <StarterRecordEditor :crud="crud" :title="crud.editing.value ? (editorTitle || t('crud.edit', { module: itemLabel })) : t('crud.create', { module: itemLabel })" :field-id="fieldId" :field-error="fieldError" :display-name="displayName" :size="editorSize">
      <slot name="editor" />
      <template #compare="{ record, changed }"><dl class="starter-detail-fields"><slot name="compare" :record="record" :changed="changed" /></dl></template>
    </StarterRecordEditor>
    <slot />
  </PageContainer>
</template>
<script setup>
import { computed, useId, useSlots } from 'vue'
import { EditPen, Grid, Plus, Postcard, Refresh } from '@element-plus/icons-vue'
import { useWorkspaceLayout } from '@/starter/workspace-layout'
import { useWorkspaceSelection } from '@/starter/workspace-selection'
import { validRecordId } from '@/starter/records'
import { t } from '@/starter/locale'
import PageContainer from './PageContainer.vue'
import IconAction from './IconAction.vue'
import RecordTime from './RecordTime.vue'
import Feedback from './Feedback.vue'
import StarterCrudFeedback from './StarterCrudFeedback.vue'
import EmptyState from './EmptyState.vue'
import StarterListQuery from './StarterListQuery.vue'
import StarterSortSelect from './StarterSortSelect.vue'
import StarterDataTable from './StarterDataTable.vue'
import StarterPager from './StarterPager.vue'
import RecordMenu from './RecordMenu.vue'
import StarterRecordDetail from './StarterRecordDetail.vue'
import StarterRecordEditor from './StarterRecordEditor.vue'
import WorkspaceSplitter from './WorkspaceSplitter.vue'
import WorkspaceBatch from './WorkspaceBatch.vue'
import WorkspaceCheck from './WorkspaceCheck.vue'
import RecordMark from './RecordMark.vue'
import OwnerName from './OwnerName.vue'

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
const layout = props.crud.workspace ? useWorkspaceLayout(props.crud) : undefined
const selection = layout && useWorkspaceSelection(props.crud, () => props.columns)
const itemLabel = computed(() => layout && !layout.customers ? t('workspace.workOrder') : props.singular)
const listId = useId()
const setList = element => { if (layout) layout.list = element }
const statusValue = computed(() => props.columns.find(column => column.key === 'status')?.value)
// Native selects do not wrap text. Keep the full generated label in the
// record and confirmation summary, with a short option for the long state.
function statusLabel(row, compact = false) {
  return compact && row.status === 'open' ? t('workspace.openStatus') : statusValue.value(row)
}
const visibleColumns = computed(() => {
  if (!layout || layout.directory) return props.columns
  const columns = [...props.columns]
  columns.splice(-1, 0, { key: 'owner', label: t('workspace.owner') })
  return columns
})
const slotColumns = computed(() => props.columns.filter(column => slots[`cell-${column.key}`]))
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
