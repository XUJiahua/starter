<!-- Range status plus previous/next. The polite status announces each new result range. -->
<template>
  <nav class="starter-pager" :aria-label="t('crud.pagination')">
    <span role="status" class="starter-pager-range">{{ text }}</span>
    <el-button :disabled="disabled || offset === 0" @click="emit('page', -size)">{{ t('common.previous') }}</el-button>
    <el-button :disabled="disabled || !hasMore || offset >= 100000" @click="emit('page', size)">{{ t('common.next') }}</el-button>
  </nav>
</template>
<script setup>
import { computed } from 'vue'
import { locale, t } from '@/starter/locale'
import { formatNumber } from '@/starter/format'
// total: { value, capped } from list metadata, or null when the list reports no count.
const props = defineProps({ offset: { type: Number, required: true }, count: { type: Number, required: true }, total: { type: Object, default: null }, hasMore: Boolean, disabled: Boolean, size: { type: Number, default: 20 } })
const text = computed(() => {
  if (!props.count) return t('crud.rangeNone')
  const range = { from: props.offset + 1, to: props.offset + props.count }
  if (!props.total) return t(props.hasMore ? 'crud.rangeMore' : 'crud.range', range)
  const total = formatNumber(props.total.value, locale.value)
  return t(props.total.capped ? 'crud.rangeOfCapped' : 'crud.rangeOf', { ...range, total })
})
const emit = defineEmits(['page'])
</script>
<style scoped>
.starter-pager { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: .5rem; margin-block-start: .75rem; }
.starter-pager-range { margin-inline-end: auto; color: var(--starter-muted); }
</style>
