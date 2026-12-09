<template><time :class="['starter-record-time', { 'is-list': list }]" :datetime="value" :title="full || value">{{ (list ? formatListTime(value, locale) : full) || t('common.notProvided') }}</time></template>
<script setup>
import { computed } from 'vue'
import { formatListTime, formatTimestamp } from '@/starter/format'
import { locale, t } from '@/starter/locale'
const props = defineProps({ value: { type: String, default: '' }, list: Boolean })
const full = computed(() => formatTimestamp(props.value, locale.value))
</script>
<style scoped>
.starter-record-time { display: block; font: inherit; line-height: 1.5; overflow-wrap: anywhere; }
.starter-record-time.is-list { white-space: nowrap; }
</style>
