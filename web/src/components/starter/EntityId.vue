<template>
  <div class="entity-id">
    <span v-if="label" class="entity-name">{{ label }}</span>
    <details v-if="value"><summary :aria-label="t('entity.summary', { id: summary })"><span class="entity-id-preview">{{ summary }}</span></summary><code>{{ value }}</code></details>
    <span v-else>{{ t('entity.none') }}</span>
    <IconAction v-if="value" :icon="CopyDocument" :label="t('entity.copy', { id: value })" @click="copy" />
    <span :id="feedbackId" role="status" aria-atomic="true">{{ feedback }}</span>
    <label v-if="copyFailed" :for="`${feedbackId}-copy`" class="entity-copy-fallback">{{ t('entity.manual') }}<input class="starter-native-field" :id="`${feedbackId}-copy`" ref="fallback" :value="value" readonly :aria-describedby="feedbackId" @focus="$event.target.select()"></label>
  </div>
</template>
<script setup>
import { t } from '@/starter/locale'
import { computed, nextTick, ref, useId } from 'vue'
import { CopyDocument } from '@element-plus/icons-vue'
import IconAction from './IconAction.vue'
const props = defineProps({ value: { type: String, default: '' }, label: { type: String, default: '' } })
const summary = computed(() => { const points = Array.from(props.value || ''); return points.length > 18 ? points.slice(0, 8).join('') + '…' + points.slice(-6).join('') : props.value })
const feedbackKey = ref(''), copyFailed = ref(false), fallback = ref(), feedbackId = useId()
const feedback = computed(() => feedbackKey.value ? t(feedbackKey.value) : '')
async function copy() {
  feedbackKey.value = ''; copyFailed.value = false
  try { await navigator.clipboard.writeText(props.value); feedbackKey.value = 'entity.copied' }
  catch { feedbackKey.value = 'entity.copyFailed'; copyFailed.value = true; await nextTick(); fallback.value?.focus() }
}
</script>
<style scoped>
.entity-id { display: grid; grid-template-columns: minmax(0, auto) auto; justify-content: start; align-items: center; column-gap: var(--starter-space); min-inline-size: 0; max-inline-size: 100%; }
.entity-name, [role="status"], .entity-copy-fallback { grid-column: 1 / -1; min-inline-size: 0; overflow-wrap: anywhere; }
.entity-name, details, code { max-inline-size: 100%; overflow-wrap: anywhere; }
.entity-name { font-weight: 600; }
details { min-inline-size: 0; }
summary { white-space: normal; cursor: pointer; padding-block: var(--starter-row-padding); min-block-size: max(44px, 2.75rem); box-sizing: border-box; }
summary:focus-visible { outline: 2px solid var(--el-color-primary); outline-offset: 2px; }
.entity-copy-fallback { display: grid; gap: .25rem; inline-size: 100%; font-size: .875rem; }
.entity-copy-fallback input { min-block-size: max(44px, 2.75rem); box-sizing: border-box; inline-size: 100%; min-inline-size: 0; border: 1px solid var(--starter-input-border, var(--el-border-color)); border-radius: .25rem; padding: .5rem; }
.entity-id-preview { font-family: monospace; font-size: .875rem; color: var(--starter-muted, var(--el-text-color-secondary)); }
code { display: block; font-size: 1rem; user-select: all; }
</style>
