<template>
  <div class="starter-feedback" :class="`starter-feedback-${kind}`" :role="kind === 'error' ? 'alert' : kind === 'success' ? 'status' : undefined">
    <div class="starter-feedback-body"><p>{{ message }}</p><div v-if="$slots.actions" class="starter-feedback-actions"><slot name="actions" /></div></div>
    <IconAction v-if="dismissible" class="starter-feedback-dismiss" :icon="Close" :label="t('common.dismiss')" @click="emit('dismiss')" />
  </div>
</template>
<script setup>
import { Close } from '@element-plus/icons-vue'
import { t } from '@/starter/locale'
import IconAction from './IconAction.vue'
const emit = defineEmits(['dismiss'])
defineProps({ dismissible: Boolean, kind: { type: String, default: 'info', validator: value => ['info', 'success', 'error'].includes(value) }, message: { type: String, required: true } })
</script>
<style scoped>
.starter-feedback { display: flex; align-items: flex-start; gap: .5rem; border: 1px solid var(--starter-border); border-inline-start: .25rem solid var(--starter-muted); border-radius: .5rem; background: var(--starter-surface); padding: .75rem 1rem; margin-block: .75rem; overflow-wrap: anywhere; }
p { margin: 0; }
.starter-feedback-body { flex: 1; min-inline-size: 0; }
.starter-feedback-dismiss { flex: none; margin: -.5rem -.5rem -.5rem 0; }
.starter-feedback-success { border-inline-start-color: var(--starter-success); }
.starter-feedback-error { border-inline-start-color: var(--starter-danger); }
.starter-feedback-actions { display: flex; flex-wrap: wrap; gap: .75rem; margin-block-start: .5rem; }
@media (forced-colors: active) { .starter-feedback { border-color: CanvasText; } }
</style>
