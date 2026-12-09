<template>
  <StarterCrudView :crud="crud" :module-label="moduleLabel" :singular="singular" :columns="columns" :sort-fields="sortFields" :sort-label="sortLabel" :display-name="displayName"
    :search-placeholder="t('crud.searchBy', { field: fieldLabel('title') })" :field-id="f.fieldId" :field-error="fieldError">
    <template #detail="{ record }"><dl class="starter-detail-fields"><dt>{{ fieldLabel('title') }}</dt><dd>{{ valueText(record.title) }}</dd></dl></template>
    <template #editor>
      <el-form-item :label="fieldLabel('title')" :for="f.fieldId('title')" :error="f.hasError('title') ? fieldError('title') : ''">
        <p :id="f.helpId('title')" class="starter-field-help">{{ fieldHelp('title') }}</p>
        <el-input class="starter-control" :id="f.fieldId('title')" v-model="crud.form.value.title" :aria-describedby="f.describedBy('title')" :aria-invalid="f.hasError('title')" :maxlength="200 * 2" :disabled="!crud.available.value || crud.saving.value" @input="f.clearError('title')" />
        <template #error="{ error: message }"><p :id="f.errorId('title')" class="starter-field-error">{{ message }}</p></template>
      </el-form-item>
    </template>
    <template #compare="{ record }"><dt>{{ fieldLabel('title') }}</dt><dd>{{ valueText(record.title) }}</dd></template>
  </StarterCrudView>
</template>
<script setup>
import { computed } from 'vue'
import { invalidResponse } from '@/starter/records'
import { locale, t } from '@/starter/locale'
import { useCrudFields, useCrudPage } from '@/starter/crud'
import * as api from '@/api/starter/projects'
import StarterCrudView from '@/components/starter/StarterCrudView.vue'
// Only translated text resources are data; DTO and UI structure are explicit below.
const moduleLocales = {"en-US":{"label":"Projects","singular":"project","fields":{"title":{"label":"Project name","help":"Enter a clear name so people can find this record."}}},"zh-CN":{"label":"项目","singular":"项目","fields":{"title":{"label":"项目名称","help":"填写清晰的业务名称，便于查找。"}}}}
const moduleLabel = computed(() => moduleLocales[locale.value].label)
const singular = computed(() => moduleLocales[locale.value].singular)
const fieldLabel = field => moduleLocales[locale.value].fields[field].label
const constraintText = field => field === 'title' ? t('crud.stringConstraint', { max: 200 }) : ''
const fieldHelp = field => moduleLocales[locale.value].fields[field].help + ' ' + constraintText(field)
// Errors state the label and the violated rule; the help text stays above the field.
const fieldError = field => t('crud.fieldError', { label: fieldLabel(field), help: constraintText(field) })
const sortFields = ['id', 'title', 'createdAt', 'updatedAt']
const sortLabel = field => ['id', 'createdAt', 'updatedAt'].includes(field) ? t(`common.${field}`) : fieldLabel(field)
const displayName = row => row.title || t('common.unnamed')
const valueText = value => value == null || value === '' ? t('common.notProvided') : String(value)
const columns = computed(() => [
  { key: 'title', label: fieldLabel('title'), primary: true, sortable: true, value: displayName },
  { key: 'updatedAt', label: t('common.updatedAt'), sortable: true }
])
function recordValue(row) {
  if (!row || typeof row.id !== 'string' || typeof row.ownerId !== 'string' || typeof row.tenantId !== 'string' || !Number.isSafeInteger(row.version) || row.version < 1) throw invalidResponse()
  if (typeof row.title !== 'string') throw invalidResponse()
  return row
}
function validate(values) {
  const errors = []
  if (typeof values.title === 'string') values.title = values.title.trim()
  if (typeof values.title !== 'string' || !values.title || [...values.title].length > 200 || /\p{Cc}/u.test(values.title)) errors.push('title')
  return { values, errors }
}
const crud = useCrudPage({
  module: 'projects', api, routes: { list: 'StarterProjects', detail: 'StarterProjectDetail' },
  recordValue, validate, fields: ['title'], sortFields, displayName, moduleLabel: () => singular.value,
  toForm: row => ({ title: row?.title ?? '' }),
  unknownQuery: values => values.title
})
const f = useCrudFields(crud)
</script>
