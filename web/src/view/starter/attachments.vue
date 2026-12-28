<!-- Built-in product view on the shared CRUD pattern; the dedicated service and storage remain authoritative. -->
<template>
  <StarterCrudView :crud="crud" :title="t('nav.attachments')" :module-label="moduleLabel" :singular="singular" :columns="columns" :sort-fields="sortFields" :sort-label="sortLabel" :display-name="displayName"
    :search-placeholder="t('crud.searchBy', { field: fieldLabel('name') })" :field-id="f.fieldId" :field-error="fieldError" :disabled-message="enabled ? '' : t('state.disabled')"
    :edit-label="t('attachments.rename')" :editor-title="t('attachments.renameTitle')" :delete-label="t('attachments.revoke')" :extra-menu="extraMenu" @menu="onMenu">
    <template #create>
      <!-- Choosing a file uploads it at once; the native input stays the labelled, keyboard-reachable control. -->
      <label :class="['el-button', 'el-button--primary', 'starter-upload', { 'is-disabled': uploadDisabled }]" :for="f.fieldId('file')">{{ t('attachments.upload') }}</label>
      <input :id="f.fieldId('file')" ref="fileInput" class="starter-visually-hidden starter-file-input" type="file" multiple :aria-describedby="f.helpId('file')" :disabled="uploadDisabled" @change="pickFiles($event.target.files)">
      <span :id="f.helpId('file')" class="starter-visually-hidden">{{ t('attachments.fileHelp') }}</span>
    </template>
    <template #before-list>
      <!-- Drop target is a pointer convenience; the labelled file input stays the keyboard path. -->
      <div v-if="crud.canCreate.value" :class="['starter-dropzone', { 'is-over': dragOver }]" @dragenter.prevent="dragOver = true" @dragover.prevent="dragOver = true" @dragleave.prevent="dragOver = false" @drop.prevent="onDrop">
        <p>{{ t('attachments.dropHint') }}</p>
      </div>
      <section v-if="queue.length" class="starter-upload-queue" :aria-label="t('attachments.uploads')">
        <ul>
          <li v-for="item in queue" :key="item.key" :data-state="item.state">
            <span class="starter-upload-name">{{ item.name }}</span>
            <progress v-if="item.state === 'uploading'" max="1" :value="item.progress" :aria-label="t('attachments.uploadProgress', { name: item.name })" />
            <span class="starter-upload-state">{{ t(`attachments.state.${item.state}`) }}{{ item.message ? '：' + item.message : '' }}</span>
          </li>
        </ul>
        <span role="status" class="starter-visually-hidden">{{ queueStatus }}</span>
        <el-button v-if="!uploading" @click="queue = []">{{ t('attachments.clearUploads') }}</el-button>
      </section>
    </template>
    <template #cell-sizeBytes="{ row }"><span :title="`${formatNumber(row.sizeBytes, locale)} bytes`">{{ formatFileSize(row.sizeBytes, locale) }}</span></template>
    <template #detail="{ record }"><dl class="starter-detail-fields">
      <dt>{{ t('attachments.size') }}</dt><dd>{{ formatFileSize(record.sizeBytes, locale) }} ({{ formatNumber(record.sizeBytes, locale) }} bytes)</dd>
      <dt>SHA-256</dt>
      <dd><EntityId :value="record.sha256" :reveal-label="t('attachments.showChecksum')" :copy-label="t('attachments.copyChecksum')" /></dd>
    </dl>
    </template>
    <template #detail-actions="{ record }"><el-button :disabled="crud.busy.value" @click="download(record)">{{ t('attachments.download') }}</el-button><el-button v-if="previewable(record)" :disabled="crud.busy.value" @click="preview(record)">{{ t('attachments.preview') }}</el-button></template>
    <template #editor>
      <el-form-item :label="fieldLabel('name')" :for="f.fieldId('name')" :error="f.hasError('name') ? fieldError('name') : ''">
        <p :id="f.helpId('name')" class="starter-field-help">{{ fieldHelp('name') }}</p>
        <el-input class="starter-control" :id="f.fieldId('name')" v-model="crud.form.value.name" :aria-describedby="f.describedBy('name')" :aria-invalid="f.hasError('name')" :maxlength="200 * 2" :disabled="!crud.available.value || crud.saving.value" @input="f.clearError('name')" />
        <template #error="{ error: message }"><p :id="f.errorId('name')" class="starter-field-error">{{ message }}</p></template>
      </el-form-item>
    </template>
    <template #compare="{ record, changed }"><dt>{{ fieldLabel('name') }}</dt><dd>{{ record.name }}<ChangedMark v-if="changed.includes('name')" /></dd></template>
    <el-dialog v-model="imagePreview.open" append-to-body class="starter-application starter-image-preview" :title="imagePreview.name" width="min(64rem, calc(100vw - 2rem))" @closed="closePreview">
      <div class="starter-image-stage"><img v-if="imagePreview.url" :src="imagePreview.url" :alt="imagePreview.name" @load="imagePreview.size = `${$event.target.naturalWidth} × ${$event.target.naturalHeight}`"></div>
      <p v-if="imagePreview.size" class="starter-image-size">{{ t('attachments.imageSize', { size: imagePreview.size }) }}</p>
    </el-dialog>
  </StarterCrudView>
</template>
<script setup>
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import { session } from '@/starter/session'
import { invalidResponse, validRecordId } from '@/starter/records'
import { locale, t } from '@/starter/locale'
import { formatFileSize, formatNumber } from '@/starter/format'
import { useCrudFields, useCrudPage } from '@/starter/crud'
import * as api from '@/api/starter/attachments'
import StarterCrudView from '@/components/starter/StarterCrudView.vue'
import EntityId from '@/components/starter/EntityId.vue'
import ChangedMark from '@/components/starter/ChangedMark.vue'
import { errorText } from '@/starter/page'
const moduleLocales = {"en-US":{"label":"Attachments","singular":"attachment","fields":{"name":{"label":"File name","help":"Enter a clear name so people can find this record."}}},"zh-CN":{"label":"附件","singular":"附件","fields":{"name":{"label":"文件名称","help":"填写清晰的业务名称，便于查找。"}}}}
const moduleLabel = computed(() => moduleLocales[locale.value].label)
const singular = computed(() => moduleLocales[locale.value].singular)
const fieldLabel = field => moduleLocales[locale.value].fields[field].label
const constraintText = () => t('crud.stringConstraint', { max: 200 })
const fieldHelp = field => moduleLocales[locale.value].fields[field].help + ' ' + constraintText()
const fieldError = field => t('crud.stringError', { label: fieldLabel(field), max: 200 })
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
  savedResult: 'renamed',
  deleteText: { message: name => t('attachments.revokeNamed', { name }), title: () => t('attachments.revoke'), confirm: () => t('attachments.revoke'), result: 'revoked' }
})
const f = useCrudFields(crud)
const enabled = computed(() => crud.capabilities.value.enabledModules?.includes('attachments'))
const fileInput = ref(null), dragOver = ref(false), queue = ref([]), uploading = ref(false)
const uploadDisabled = computed(() => crud.busy.value || uploading.value || !crud.canCreate.value)
const fileProblem = file => !file || file.size < 1 ? 'empty' : file.size > 5 * 1024 * 1024 ? 'tooLarge' : !file.name.trim() || [...file.name].length > 200 || /[\p{Cc}/\\]/u.test(file.name) || ['.', '..'].includes(file.name) ? 'badName' : ''
const queueStatus = computed(() => { const done = queue.value.filter(item => item.state === 'done').length, failed = queue.value.filter(item => item.state === 'failed').length; return uploading.value ? t('attachments.uploadingStatus', { done, total: queue.value.length }) : queue.value.length ? t('attachments.uploadedStatus', { done, failed }) : '' })
let queueKey = 0
let uploadViewActive = true
onBeforeUnmount(() => { uploadViewActive = false })
function onDrop(event) { dragOver.value = false; pickFiles(event.dataTransfer?.files) }
// Files upload one at a time in order; each gets its own result and none is retried automatically.
async function pickFiles(list) {
  const files = [...(list || [])]
  if (fileInput.value) fileInput.value.value = ''
  if (!files.length || uploadDisabled.value) return
  const target = crud.tenant.value
  const stamp = session.capture()
  const current = () => uploadViewActive && session.current(stamp) && crud.tenant.value === target
  // reactive(): the loop below mutates these items, and the queue must re-render each change.
  const items = files.map(file => reactive({ key: ++queueKey, name: file.name, file, state: fileProblem(file) ? 'failed' : 'waiting', message: fileProblem(file) ? t(`attachments.problem.${fileProblem(file)}`) : '', progress: 0 }))
  queue.value = [...queue.value.filter(item => item.state === 'uploading' || item.state === 'waiting'), ...items]
  uploading.value = true
  let last = null
  try {
    for (const item of items.filter(entry => entry.state === 'waiting')) {
      if (!current() || !crud.available.value || !crud.canCreate.value || crud.outcomeUnknown.value) {
        item.state = 'stopped'; item.message = t('attachments.problem.stopped'); continue
      }
      item.state = 'uploading'
      // Reuse the same uncertain-write lock as edits. A failed response cannot certify rollback.
      const saved = await crud.mutate(() => api.uploadAttachment(target, item.file, progress => { item.progress = progress }), target, { reload: false })
      if (saved) { item.state = 'done'; last = saved }
      else { item.state = 'failed'; item.message = errorText(crud.failure.value.err) }
    }
  } finally { uploading.value = false; for (const item of items) item.file = null }
  if (!current()) return
  await crud.load()
  if (last && items.length === 1) crud.setResult('uploaded', { ...last, name: last.name || items[0].name })
}
// Server decides previewability from bytes; the client only offers it for likely types.
const previewable = row => /\.(png|jpe?g|gif|webp|pdf)$/i.test(row.name)
const imagePreview = ref({ open: false, url: '', name: '', size: '' })
function closePreview() { if (imagePreview.value.url) URL.revokeObjectURL(imagePreview.value.url); imagePreview.value = { open: false, url: '', name: '', size: '' } }
async function preview(row) {
  crud.failure.value = null
  // Open the tab synchronously so pop-up blockers allow it, then fill it once bytes arrive.
  const pdf = /\.pdf$/i.test(row.name), tab = pdf ? window.open('', '_blank') : null
  try {
    const response = await api.previewAttachment(crud.tenant.value, row)
    const url = URL.createObjectURL(response.data)
    if (response.data.type === 'application/pdf') { if (tab) { tab.opener = null; tab.location.href = url } else window.open(url, '_blank', 'noopener'); setTimeout(() => URL.revokeObjectURL(url), 60000) }
    else { tab?.close(); imagePreview.value = { open: true, url, name: row.name, size: '' } }
  } catch (err) {
    tab?.close()
    if (err.response?.data instanceof Blob) { try { err.response.data = JSON.parse(await err.response.data.text()) } catch { err.response.data = {} } }
    crud.failure.value = { err, read: true }
  }
}
const extraMenu = row => [{ key: 'download', label: t('attachments.download'), disabled: !validRecordId(row.id) }, ...(previewable(row) ? [{ key: 'preview', label: t('attachments.preview'), disabled: !validRecordId(row.id) }] : [])]
function onMenu(key, row) { if (key === 'download') download(row); else if (key === 'preview') preview(row) }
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
.starter-dropzone { border: 2px dashed var(--starter-border); border-radius: var(--starter-radius); padding: 1rem; margin-block-end: 1rem; text-align: center; color: var(--starter-muted); }
.starter-dropzone.is-over { border-color: var(--starter-accent); background: var(--starter-tint); color: var(--starter-text); }
.starter-dropzone p { margin: 0; }
.starter-upload-queue { border: 1px solid var(--starter-border); border-radius: var(--starter-radius); padding: .75rem 1rem; margin-block-end: 1rem; background: var(--starter-surface); }
.starter-upload-queue ul { list-style: none; margin: 0 0 .5rem; padding: 0; display: grid; gap: .5rem; }
.starter-upload-queue li { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem 1rem; }
.starter-upload-name { flex: 1 1 12rem; min-inline-size: 0; overflow-wrap: anywhere; }
.starter-upload-queue progress { inline-size: 8rem; }
.starter-upload-state { color: var(--starter-muted); font-size: .875rem; }
li[data-state="done"] .starter-upload-state { color: var(--starter-success); }
li[data-state="failed"] .starter-upload-state { color: var(--starter-danger); }
:global(.starter-image-stage) { display: grid; place-items: center; min-block-size: 12rem; border-radius: .5rem; background: repeating-conic-gradient(var(--starter-raised) 0 25%, var(--starter-surface) 0 50%) 50% / 1rem 1rem; }
:global(.starter-image-size) { margin: .5rem 0 0; color: var(--starter-muted); font-size: .875rem; text-align: center; }
:global(.starter-image-preview img) { display: block; max-inline-size: 100%; max-block-size: 75dvh; margin: 0 auto; object-fit: contain; }
</style>
