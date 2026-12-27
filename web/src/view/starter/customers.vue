<!-- Built-in product view on the shared CRUD pattern; the dedicated service and storage remain authoritative. -->
<template>
  <StarterCrudView :crud="crud" :title="t('nav.customers')" :module-label="t('customers.module')" :singular="singular" :columns="columns" :sort-fields="sortFields" :sort-label="sortLabel" :display-name="displayName"
    :search-placeholder="t('crud.searchBy', { field: t('customers.name') })" :field-id="f.fieldId" :field-error="fieldError"
    :disabled-message="enabled ? '' : t('customers.disabled')" :forbidden-message="t('customers.noAccess')">
    <template #cell-phone="{ row }">{{ row.phone || t('common.notProvided') }}</template>
    <template #detail="{ record }"><dl class="starter-detail-fields">
      <dt><el-icon aria-hidden="true"><Phone /></el-icon>{{ t('customers.phone') }}</dt>
      <dd class="starter-contact"><span>{{ record.phone || t('common.notProvided') }}</span><IconAction v-if="record.phone" :icon="CopyDocument" :label="t('workspace.contactCopy')" :disabled="crud.busy.value" @click="copyContact(record)" /></dd>
    </dl>
    </template>
    <template #editor>
      <el-form-item v-for="field in ['name', 'phone']" :key="field" :label="t(field === 'name' ? 'customers.nameRequired' : 'customers.phoneOptional')" :for="f.fieldId(field)" :error="f.hasError(field) ? fieldError(field) : ''">
        <p :id="f.helpId(field)" class="starter-field-help">{{ t(`customers.${field}Help`) }}</p>
        <el-input class="starter-control" :id="f.fieldId(field)" v-model="crud.form.value[field]" :aria-describedby="f.describedBy(field)" :aria-invalid="f.hasError(field)" :maxlength="field === 'name' ? 400 : 128" :disabled="!crud.available.value || crud.saving.value" @input="f.clearError(field)" />
        <template #error="{ error: message }"><p :id="f.errorId(field)" class="starter-field-error">{{ message }}</p></template>
      </el-form-item>
    </template>
    <template #compare="{ record, changed }">
      <dt>{{ t('customers.name') }}</dt><dd>{{ record.name }}<ChangedMark v-if="changed.includes('name')" /></dd>
      <dt>{{ t('customers.phone') }}</dt><dd>{{ record.phone || t('common.notProvided') }}<ChangedMark v-if="changed.includes('phone')" /></dd>
    </template>
  </StarterCrudView>
</template>
<script setup>
import { computed } from 'vue'
import { CopyDocument, Phone } from '@element-plus/icons-vue'
import { invalidResponse } from '@/starter/records'
import { t } from '@/starter/locale'
import { useCrudFields, useCrudPage } from '@/starter/crud'
import { getCustomer, listCustomers, createCustomer, updateCustomer, deleteCustomer } from '@/api/starter/customers'
import StarterCrudView from '@/components/starter/StarterCrudView.vue'
import ChangedMark from '@/components/starter/ChangedMark.vue'
import IconAction from '@/components/starter/IconAction.vue'
const api = { list: listCustomers, get: getCustomer, create: (tenant, v) => createCustomer(tenant, v.name, v.phone), update: (tenant, row, v) => updateCustomer(tenant, row, v.name, v.phone), remove: deleteCustomer }
const singular = computed(() => t('customers.singular'))
const sortFields = ['id', 'name', 'createdAt', 'updatedAt']
const sortLabel = field => field === 'name' ? t('customers.name') : t(`common.${field}`)
const displayName = row => row.name || t('common.unnamed')
const fieldError = field => t(field === 'name' ? 'customers.nameError' : 'customers.phoneError')
const columns = computed(() => [
  { key: 'name', label: t('customers.name'), primary: true, sortable: true, value: displayName },
  { key: 'phone', label: t('customers.phone') },
  { key: 'updatedAt', label: t('common.updatedAt'), sortable: true }
])
function recordValue(row) {
  if (!row || typeof row.id !== 'string' || typeof row.name !== 'string' || typeof row.phone !== 'string' || typeof row.ownerId !== 'string' || typeof row.tenantId !== 'string' || !Number.isSafeInteger(row.version) || row.version < 1) throw invalidResponse()
  return row
}
function validate(values) {
  const errors = []
  values.name = values.name.trim(); values.phone = values.phone.trim()
  if (!values.name || [...values.name].length > 200 || /\p{Cc}/u.test(values.name)) errors.push('name')
  if ([...values.phone].length > 64 || /\p{Cc}/u.test(values.phone)) errors.push('phone')
  return { values, errors }
}
const crud = useCrudPage({
  module: 'customers', api, routes: { list: 'StarterCustomers', detail: 'StarterCustomerDetail' },
  recordValue, validate, fields: ['name', 'phone'], sortFields, displayName, moduleLabel: () => singular.value,
  toForm: row => ({ name: row?.name ?? '', phone: row?.phone ?? '' }),
  unknownQuery: values => values.name
})
const enabled = computed(() => crud.capabilities.value.enabledModules?.includes('customers'))
const f = useCrudFields(crud)
async function copyContact(record) {
  try {
    await navigator.clipboard.writeText(record.phone)
    crud.result.value = { kind: 'contactCopied', name: displayName(record) }
  } catch { crud.result.value = { kind: 'contactFailed' } }
}
</script>
