<!-- Row overflow menu. The trigger names the record; each item has a full accessible name. -->
<template>
  <el-dropdown trigger="click" :disabled="disabled" @command="emit('select', $event)">
    <el-button text class="starter-record-menu" :aria-label="t('crud.moreActions', { name })" :disabled="disabled"><el-icon aria-hidden="true"><MoreFilled /></el-icon></el-button>
    <template #dropdown>
      <el-dropdown-menu>
        <el-dropdown-item v-for="item in items" :key="item.key" :command="item.key" :disabled="item.disabled" :divided="item.danger" :class="{ 'starter-menu-danger': item.danger }">{{ item.label }}</el-dropdown-item>
      </el-dropdown-menu>
    </template>
  </el-dropdown>
</template>
<script setup>
import { MoreFilled } from '@element-plus/icons-vue'
import { t } from '@/starter/locale'
// items: [{ key, label, danger?, disabled? }]
defineProps({ name: { type: String, required: true }, items: { type: Array, required: true }, disabled: Boolean })
const emit = defineEmits(['select'])
</script>
<style scoped>
.starter-record-menu { min-inline-size: 44px; min-block-size: 44px; }
</style>
<style>
.el-dropdown-menu__item.starter-menu-danger:not(.is-disabled) { color: var(--el-color-danger); }
</style>
