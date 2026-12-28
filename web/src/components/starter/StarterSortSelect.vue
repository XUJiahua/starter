<!-- Sort control for card layouts, where table headers are not shown. Changing either value applies it. -->
<template>
  <div class="starter-sort-select">
    <label class="starter-filter" :for="fieldId"><span :class="{ 'starter-visually-hidden': compact }">{{ t('common.sort') }}</span><select :id="fieldId" class="starter-native-field" :value="sort" :disabled="disabled" @change="emit('sort', $event.target.value, compact ? ($event.target.value === 'updatedAt' ? 'desc' : 'asc') : direction)">
      <option v-for="field in fields" :key="field" :value="field">{{ label(field) }}</option>
    </select></label>
    <el-button class="starter-sort-direction" :disabled="disabled" :aria-label="t('crud.sortDirection', { direction: t(direction === 'asc' ? 'common.ascending' : 'common.descending') })" @click="emit('sort', sort, direction === 'asc' ? 'desc' : 'asc')">
      <span aria-hidden="true">{{ direction === 'asc' ? '↑' : '↓' }}</span>
    </el-button>
  </div>
</template>
<script setup>
import { useId } from 'vue'
import { t } from '@/starter/locale'
defineProps({ fields: { type: Array, required: true }, label: { type: Function, required: true }, sort: { type: String, required: true }, direction: { type: String, required: true }, compact: Boolean, disabled: Boolean })
const emit = defineEmits(['sort'])
const fieldId = useId()
</script>
<style scoped>
.starter-sort-select { display: flex; align-items: end; gap: .5rem; }
.starter-sort-select select { min-block-size: 44px; }
.starter-sort-direction { min-inline-size: 44px; min-block-size: 44px; }
</style>
