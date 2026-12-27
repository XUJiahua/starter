<template>
  <div ref="grip" role="separator" class="starter-splitter" tabindex="0" aria-orientation="vertical"
    :aria-controls="controls" :aria-label="t('workspace.resize')" :title="t('workspace.resizeHint')"
    :aria-valuemin="min" :aria-valuemax="max" :aria-valuenow="width"
    @pointerdown="start" @pointermove="move" @lostpointercapture="stop"
    @keydown="resize" @dblclick="setWidth(null)" />
</template>
<script setup>
import { ref, computed, onMounted, onBeforeUnmount, watch } from 'vue'
import { t } from '@/starter/locale'
defineProps({ controls: { type: String, required: true } })
const grip = ref(null), available = ref(0), unit = ref(16), preference = ref(null)
const key = 'starter.records.width'
try {
  const stored = Number(localStorage.getItem(key))
  if (Number.isFinite(stored) && stored > 0) preference.value = stored
} catch { /* Optional preference. */ }
const max = computed(() => Math.max(0, Math.floor(Math.min(available.value * .56, available.value - unit.value * 25))))
const min = computed(() => Math.min(max.value, Math.round(unit.value * 22)))
const width = computed(() => Math.max(min.value, Math.min(max.value, Math.round(preference.value ?? Math.min(unit.value * 31, available.value / 3)))))
let observer, drag
function measure() {
  available.value = grip.value.parentElement.clientWidth
  unit.value = parseFloat(getComputedStyle(document.documentElement).fontSize)
}
onMounted(() => {
  observer = new ResizeObserver(measure)
  observer.observe(grip.value.parentElement)
  measure()
})
watch(width, value => grip.value?.parentElement.style.setProperty('--directory-size', value + 'px'))
onBeforeUnmount(() => observer?.disconnect())
function setWidth(value) {
  preference.value = value
  try {
    if (value === null) localStorage.removeItem(key)
    else localStorage.setItem(key, String(width.value))
  } catch { /* Resizing does not require storage. */ }
}
function start(event) {
  if (!event.isPrimary || event.button !== 0) return
  drag = { pointer: event.pointerId, origin: event.clientX, initial: width.value }
  grip.value.setPointerCapture(event.pointerId)
}
function move(event) {
  if (drag?.pointer === event.pointerId) preference.value = drag.initial + event.clientX - drag.origin
}
function stop(event) {
  if (drag?.pointer !== event.pointerId) return
  drag = null
  setWidth(width.value)
}
function resize(event) {
  const moves = { ArrowLeft: width.value - 16, ArrowRight: width.value + 16, Home: min.value, End: max.value, Enter: null }
  if (!Object.hasOwn(moves, event.key)) return
  event.preventDefault()
  setWidth(moves[event.key])
}
</script>
<style scoped>
.starter-splitter { position: relative; z-index: 2; cursor: col-resize; touch-action: none; user-select: none; display: grid; place-items: center; inline-size: 1rem; margin-inline: -.5rem; }
.starter-splitter::before { content: ''; position: absolute; inset-block: 0; inline-size: 1px; background: var(--starter-border); }
.starter-splitter::after { content: ''; z-index: 1; inline-size: .85rem; block-size: 3.25rem; border-radius: var(--starter-radius); border: 1px solid var(--starter-border); background: linear-gradient(90deg, currentColor 1px, transparent 1px 3px, currentColor 3px) center / 4px 1.25rem no-repeat var(--starter-surface); color: var(--starter-muted); }
.starter-splitter:is(:hover, :focus-visible, :active)::before { background: var(--starter-accent); }
.starter-splitter:focus-visible { outline: none; }
.starter-splitter:is(:hover, :focus-visible, :active)::after { color: var(--starter-accent); outline: 2px solid var(--starter-focus); }
@media (pointer: coarse) { .starter-splitter { inline-size: 2.75rem; margin-inline: -1.375rem; } }
</style>
