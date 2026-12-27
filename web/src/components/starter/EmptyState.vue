<template>
  <section class="starter-empty" :data-state="kind">
    <el-icon aria-hidden="true">
      <Search v-if="kind === 'no-results'" />
      <FolderOpened v-else-if="kind === 'empty'" />
      <Lock v-else />
    </el-icon>
    <p>{{ message || t(`state.${kind}`) }}</p>
    <div v-if="$slots.default" class="starter-empty-actions"><slot /></div>
  </section>
</template>
<script setup>
import { FolderOpened, Lock, Search } from '@element-plus/icons-vue'
import { t } from '@/starter/locale'
defineProps({ kind: { type: String, required: true, validator: value => ['empty', 'no-results', 'disabled', 'forbidden'].includes(value) }, message: { type: String, default: '' } })
</script>
<style scoped>
.starter-empty { display: grid; justify-items: center; text-align: center; gap: var(--starter-space-md); padding: clamp(var(--starter-space-xl), 6vh, 4rem) var(--starter-space-md); }
.starter-empty p { max-inline-size: 36rem; margin: 0; overflow-wrap: anywhere; color: var(--starter-muted); }
.starter-empty .el-icon { color: var(--starter-accent); background: var(--starter-tint); border-radius: 50%; font-size: var(--starter-font-heading); padding: var(--starter-space-md); box-sizing: content-box; }
.starter-empty-actions { display: flex; flex-wrap: wrap; justify-content: center; gap: var(--starter-space-sm); }
</style>
