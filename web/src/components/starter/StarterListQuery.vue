<!-- Search landmark for business lists. Typing searches after a pause (no history entries); Enter commits.
     Search rules stay associated with the input through aria-describedby even though they are visually
     behind a help button. Filters and the narrow-viewport sort control are page-supplied slots. -->
<template>
  <div role="search" class="starter-list-query" :aria-label="label">
    <div v-if="searchable" class="starter-list-query-main">
      <label class="starter-visually-hidden" :for="inputId">{{ label }}</label>
      <el-input :id="inputId" class="starter-list-query-input" :model-value="modelValue" type="search" :placeholder="placeholder" :maxlength="100" :aria-describedby="helpId" :disabled="disabled" clearable
        @update:model-value="onInput" @keydown.enter.prevent="emit('submit')" @clear="emit('submit')" />
      <span :id="helpId" class="starter-visually-hidden">{{ help }}</span>
      <el-tooltip :content="help" placement="top"><button type="button" class="starter-list-query-help" :aria-label="t('crud.searchRules')">?</button></el-tooltip>
      <el-button v-if="active" :disabled="disabled" @click="emit('reset')">{{ t('common.reset') }}</el-button>
    </div>
    <div v-if="$slots.default" class="starter-list-query-options"><slot /></div>
  </div>
</template>
<script setup>
import { useId } from 'vue'
import { t } from '@/starter/locale'
defineProps({ searchable: { type: Boolean, default: true }, label: { type: String, required: true }, modelValue: { type: String, default: '' }, placeholder: { type: String, default: '' }, help: { type: String, required: true }, active: Boolean, disabled: Boolean })
const emit = defineEmits(['update:modelValue', 'input', 'submit', 'reset'])
const inputId = useId(), helpId = useId()
function onInput(value) { emit('update:modelValue', value); emit('input', value) }
</script>
<style scoped>
.starter-list-query { display: grid; gap: .75rem; margin-block: 0 1rem; }
.starter-list-query-main { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; max-inline-size: 42rem; }
.starter-list-query-input { flex: 1 1 18rem; }
.starter-list-query-help { flex: none; inline-size: 44px; block-size: 44px; border-radius: 50%; border: 1px solid var(--starter-border); background: var(--starter-surface); color: var(--starter-muted); cursor: help; font: inherit; }
.starter-list-query-help:focus-visible { outline: 2px solid var(--starter-focus); outline-offset: 2px; }
.starter-list-query-options { display: flex; flex-wrap: wrap; align-items: end; gap: .75rem; }
</style>
