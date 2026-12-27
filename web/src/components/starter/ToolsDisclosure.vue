<template>
  <details ref="root" class="starter-tools-disclosure" :open="opened" @toggle="opened = $event.target.open" @keydown="onKeydown" @focusout="onFocusout">
    <summary ref="trigger">{{ label }}</summary>
    <div class="starter-tools-content"><slot /></div>
  </details>
</template>
<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useWideViewport } from '@/starter/viewport'
import { useModalPause } from '@/starter/presentation'
defineProps({ label: { type: String, required: true } })
const root = ref(), trigger = ref(), opened = ref(false)
const wide = useWideViewport()
watch(wide, value => { opened.value = value }, { immediate: true })
useModalPause(computed(() => opened.value && !wide.value))
function dismiss(event) { if (!wide.value && opened.value && !root.value?.contains(event.target)) opened.value = false }
function onFocusout(event) {
  const details = root.value
  if (!wide.value && details?.open && event.relatedTarget && !details.contains(event.relatedTarget)) {
    details.open = false
    opened.value = false
  }
}
function onKeydown(event) {
  if (event.key === 'Escape' && !wide.value && !event.target.closest('dialog[open]')) { opened.value = false; trigger.value?.focus() }
}
onMounted(() => window.addEventListener('pointerdown', dismiss))
onUnmounted(() => window.removeEventListener('pointerdown', dismiss))
</script>
<style scoped>
.starter-tools-disclosure { position: relative; max-inline-size: 100%; }
summary { cursor: pointer; min-block-size: max(44px, 2.75rem); box-sizing: border-box; padding: .625rem .75rem; border: 1px solid var(--starter-input-border); border-radius: .5rem; }
.starter-tools-content { position: absolute; inset-inline-end: 0; inset-block-start: calc(100% + .5rem); inline-size: min(20rem, calc(100vw - 2rem)); box-sizing: border-box; padding: .75rem; background: var(--starter-surface); border: 1px solid var(--starter-border); border-radius: .75rem; box-shadow: 0 .5rem 1.5rem #09142626; z-index: 2005; }
@media (min-width: 50rem) {
  summary { display: none; }
  .starter-tools-content { position: static; inline-size: auto; padding: 0; border: 0; box-shadow: none; background: transparent; }
}
@media (forced-colors: active) { .starter-tools-content { border-color: CanvasText; } }
</style>
