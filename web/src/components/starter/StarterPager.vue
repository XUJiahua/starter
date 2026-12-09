<!-- Range status plus previous/next. The polite status announces each new result range. -->
<template>
  <nav class="starter-pager" :aria-label="t('crud.pagination')">
    <span role="status" class="starter-pager-range">{{ count ? t(hasMore ? 'crud.rangeMore' : 'crud.range', { from: offset + 1, to: offset + count }) : t('crud.rangeNone') }}</span>
    <el-button :disabled="disabled || offset === 0" @click="emit('page', -size)">{{ t('common.previous') }}</el-button>
    <el-button :disabled="disabled || !hasMore || offset >= 100000" @click="emit('page', size)">{{ t('common.next') }}</el-button>
  </nav>
</template>
<script setup>
import { t } from '@/starter/locale'
defineProps({ offset: { type: Number, required: true }, count: { type: Number, required: true }, hasMore: Boolean, disabled: Boolean, size: { type: Number, default: 20 } })
const emit = defineEmits(['page'])
</script>
<style scoped>
.starter-pager { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: .5rem; margin-block-start: .75rem; }
.starter-pager-range { margin-inline-end: auto; color: var(--starter-muted); }
</style>
