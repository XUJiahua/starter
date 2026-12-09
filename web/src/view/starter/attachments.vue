<!-- Built-in product view on the shared CRUD pattern; the dedicated service and storage remain authoritative. -->
<template>
  <StarterCrudView :crud="crud" :title="t('nav.attachments')" :module-label="moduleLabel" :singular="singular" :columns="columns" :sort-fields="sortFields" :sort-label="sortLabel" :display-name="displayName"
    :search-placeholder="t('crud.searchBy', { field: fieldLabel('name') })" :field-id="f.fieldId" :field-error="fieldError" :disabled-message="enabled ? '' : t('state.disabled')"
    :edit-label="t('attachments.rename')" :editor-title="t('attachments.renameTitle')" :delete-label="t('attachments.revoke')" :extra-menu="extraMenu" @menu="onMenu">
    <template #create>
      <!-- Choosing a file uploads it at once; the native input stays the labelled, keyboard-reachable control. -->
      <label :class="['el-button', 'el-button--primary', 'starter-upload', { 'is-disabled': uploadDisabled }]" :for="f.fieldId('file')">{{ t('attachments.upload') }}</label>
      <input :id="f.fieldId('file')" ref="fileInput" class="starter-visually-hidden starter-file-input" type="file" :aria-describedby="f.helpId('file')" :disabled="uploadDisabled" @change="pickFile">
      <span :id="f.helpId('file')" class="starter-visually-hidden">{{ t('attachments.fileHelp') }}</span>
    </template>
    <template #cell-sizeBytes="{ row }"><span :title="`${formatNumber(row.sizeBytes, locale)} bytes`">{{ formatFileSize(row.sizeBytes, locale) }}</span></template>
    <template #detail="{ record }"><dl class="starter-detail-fields">
      <dt>{{ fieldLabel('name') }}</dt><dd>{{ record.name }}</dd>
      <dt>{{ t('attachments.size') }}</dt><dd>{{ formatFileSize(record.sizeBytes, locale) }} ({{ formatNumber(record.sizeBytes, locale) }} bytes)</dd>
      <dt>SHA-256</dt><dd><code>{{ record.sha256 }}</code></dd>
    </dl>
    </template>
    <template #detail-actions="{ record }"><el-button :disabled="crud.busy.value" @click="download(record)">{{ t('attachments.download') }}</el-button></template>
    <template #editor>
      <el-form-item :label="fieldLabel('name')" :for="f.fieldId('name')" :error="f.hasError('name') ? fieldError('name') : ''">
        <p :id="f.helpId('name')" class="starter-field-help">{{ fieldHelp('name') }}</p>
        <el-input class="starter-control" :id="f.fieldId('name')" v-model="crud.form.value.name" :aria-describedby="f.describedBy('name')" :aria-invalid="f.hasError('name')" :maxlength="200 * 2" :disabled="!crud.available.value || crud.saving.value" @input="f.clearError('name')" />
        <template #error="{ error: message }"><p :id="f.errorId('name')" class="starter-field-error">{{ message }}</p></template>
      </el-form-item>
    </template>
    <template #compare="{ record }"><dt>{{ fieldLabel('name') }}</dt><dd>{{ record.name }}</dd></template>
    <Feedback v-if="fileError" kind="error" :message="t('attachments.fileHelp')" />
  </StarterCrudView>
</template>
<script setup>
import { computed, ref } from 'vue'
import { invalidResponse, validRecordId } from '@/starter/records'
import { locale, t } from '@/starter/locale'
import { formatFileSize, formatNumber } from '@/starter/format'
import { useCrudFields, useCrudPage } from '@/starter/crud'
import * as api from '@/api/starter/attachments'
import StarterCrudView from '@/components/starter/StarterCrudView.vue'
import Feedback from '@/components/starter/Feedback.vue'
const moduleLocales = {"en-US":{"label":"Attachments","singular":"attachment","fields":{"name":{"label":"File name","help":"Enter a clear name so people can find this record."}}},"zh-CN":{"label":"附件","singular":"附件","fields":{"name":{"label":"文件名称","help":"填写清晰的业务名称，便于查找。"}}}}
const moduleLabel = computed(() => moduleLocales[locale.value].label)
const singular = computed(() => moduleLocales[locale.value].singular)
const fieldLabel = field => moduleLocales[locale.value].fields[field].label
const constraintText = () => t('crud.stringConstraint', { max: 200 })
const fieldHelp = field => moduleLocales[locale.value].fields[field].help + ' ' + constraintText()
const fieldError = field => t('crud.fieldError', { label: fieldLabel(field), help: constraintText() })
const sortFields = ['id', 'name', 'createdAt', 'updatedAt']
const sortLabel = field => field === 'name' ? fieldLabel('name') : t(`common.${field}`)
const displayName = row => row.name || t('common.unnamed')
const columns = computed(() => [
  { key: 'name', label: fieldLabel('name'), primary: true, sortable: true, value: displayName },
  { key: 'sizeBytes', label: t('attachments.size'), align: 'end' },
  { key: 'updatedAt', label: t('common.updatedAt'), sortable: true }
])
function recordValue(row) {
  if (!row || typeof row.id !== 'string' || typeof row.ownerId !== 'string' || typeof row.tenantId !== 'string' || !Number.isSafeInteger(row.version) || row.version < 1) throw invalidResponse()
  if (typeof row.name !== 'string' || !Number.isSafeInteger(row.sizeBytes) || row.sizeBytes < 1 || typeof row.sha256 !== 'string') throw invalidResponse()
  return row
}
function validate(values) {
  values.name = values.name.trim()
  return { values, errors: !values.name || [...values.name].length > 200 || /\p{Cc}/u.test(values.name) ? ['name'] : [] }
}
const crud = useCrudPage({
  module: 'attachments', api, routes: { list: 'StarterAttachments', detail: 'StarterAttachmentDetail' },
  recordValue, validate, fields: ['name'], sortFields, displayName, moduleLabel: () => singular.value,
  toForm: row => ({ name: row?.name ?? '' }),
  unknownQuery: values => values.name,
  deleteText: { message: name => t('attachments.revokeNamed', { name }), title: () => t('attachments.revoke'), confirm: () => t('attachments.revoke'), result: 'revoked' }
})
const f = useCrudFields(crud)
const enabled = computed(() => crud.capabilities.value.attachments)
const fileInput = ref(null), fileError = ref(false)
const uploadDisabled = computed(() => crud.busy.value || !crud.canCreate.value)
const validFile = file => file && file.size >= 1 && file.size <= 5 * 1024 * 1024 && file.name.trim() && [...file.name].length <= 200 && !/[\p{Cc}/\\]/u.test(file.name) && !['.', '..'].includes(file.name)
async function pickFile(event) {
  const selected = event.target.files?.[0]
  if (fileInput.value) fileInput.value.value = ''
  fileError.value = !!selected && !validFile(selected)
  if (!selected || fileError.value || uploadDisabled.value) return
  const target = crud.tenant.value
  crud.setTargetTenant(target); crud.form.value = { name: selected.name }
  const saved = await crud.mutate(() => api.uploadAttachment(target, selected), target)
  if (saved) crud.setResult('uploaded', { ...saved, name: saved.name || selected.name })
}
const extraMenu = row => [{ key: 'download', label: t('attachments.download'), disabled: !validRecordId(row.id) }]
function onMenu(key, row) { if (key === 'download') download(row) }
async function download(row) {
  if (!crud.available.value || !validRecordId(row.id)) return
  crud.failure.value = null
  try {
    const response = await api.downloadAttachment(crud.tenant.value, row)
    const url = URL.createObjectURL(response.data), link = document.createElement('a')
    link.href = url; link.download = row.name; link.click(); setTimeout(() => URL.revokeObjectURL(url), 1000)
  } catch (err) {
    if (err.response?.data instanceof Blob) { try { err.response.data = JSON.parse(await err.response.data.text()) } catch { err.response.data = {} } }
    crud.failure.value = { err, read: true }
  }
}
</script>
<style scoped>
.starter-upload { min-block-size: 44px; box-sizing: border-box; cursor: pointer; }
.starter-upload.is-disabled { cursor: not-allowed; opacity: .5; }
.starter-upload:has(+ .starter-file-input:focus-visible) { outline: 2px solid var(--starter-focus); outline-offset: 2px; }
</style>
