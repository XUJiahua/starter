<!-- Search landmark for business lists. Typing searches after a pause (no history entries); Enter commits.
     Search rules stay associated with the input through aria-describedby even though they are visually
     behind a help button. Filters and the narrow-viewport sort control are page-supplied slots. -->
<template>
  <div role="search" class="starter-list-query" :aria-label="label">
    <div v-if="searchable" class="starter-list-query-main">
      <label class="starter-visually-hidden" :for="inputId">{{ label }}</label>
      <el-input ref="search" :id="inputId" class="starter-list-query-input" :model-value="modelValue" type="search" :placeholder="$slots.sort && narrow ? t('common.search') : placeholder" :maxlength="100" :aria-describedby="helpId" :disabled="disabled" :prefix-icon="$slots.sort && availableWidth >= 128 ? Search : undefined" clearable
        @update:model-value="onInput" @keydown.enter.prevent="emit('submit')" @clear="emit('submit')" />
      <!-- Rules stay linked to the input for assistive tech and can be opened in place by anyone. -->
      <button type="button" class="starter-list-query-help" :aria-label="t('crud.searchRules')" :aria-expanded="rulesOpen" :aria-controls="helpId" @click="rulesOpen = !rulesOpen">?</button>
      <slot name="sort" />
      <el-button v-if="active" :disabled="disabled" @click="reset">{{ t('common.reset') }}</el-button>
      <p :id="helpId" :class="['starter-list-query-rules', { 'starter-visually-hidden': !rulesOpen }]">{{ help }}<template v-if="$slots.sort"> {{ t('workspace.shortcuts') }}</template></p>
    </div>
    <slot v-else name="sort" />
    <div v-if="$slots.default" class="starter-list-query-options"><slot /></div>
  </div>
</template>
<script setup>
import { computed, ref, useId } from 'vue'
import { useElementSize } from '@vueuse/core'
import { Search } from '@element-plus/icons-vue'
import { locale, t } from '@/starter/locale'
defineProps({ searchable: { type: Boolean, default: true }, label: { type: String, required: true }, modelValue: { type: String, default: '' }, placeholder: { type: String, default: '' }, help: { type: String, required: true }, active: Boolean, disabled: Boolean })
const emit = defineEmits(['update:modelValue', 'input', 'submit', 'reset'])
const inputId = useId(), helpId = useId(), rulesOpen = ref(false)
// The directory resizes independently of the window. Text-only zoom grows
// the control above its 44px minimum without widening the search field.
const search = ref(null)
const { width, height } = useElementSize(search)
const availableWidth = computed(() => width.value / Math.max(1, height.value / 44))
const narrow = computed(() => availableWidth.value < (locale.value === 'zh-CN' ? 170 : 240))
function onInput(value) { emit('update:modelValue', value); emit('input', value) }
function reset() {
  search.value?.focus()
  emit('reset')
}
</script>
<style scoped>
.starter-list-query { display: grid; gap: .75rem; margin-block: 0 1rem; }
.starter-list-query-main { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; max-inline-size: 42rem; }
.starter-list-query-input { flex: 1 1 18rem; }
.starter-list-query-input :deep(input::-webkit-search-cancel-button) { appearance: none; }
.starter-list-query-help { flex: none; inline-size: 44px; block-size: 44px; border-radius: 50%; border: 1px solid var(--starter-border); background: var(--starter-surface); color: var(--starter-muted); cursor: help; font: inherit; }
.starter-list-query-help[aria-expanded="true"] { border-color: var(--starter-accent); color: var(--starter-accent); }
.starter-list-query-rules { flex-basis: 100%; margin: 0; color: var(--starter-muted); font-size: .875rem; }
.starter-list-query-help:focus-visible { outline: 2px solid var(--starter-focus); outline-offset: 2px; }
.starter-list-query-options { display: flex; flex-wrap: wrap; align-items: end; gap: .75rem; }
</style>
