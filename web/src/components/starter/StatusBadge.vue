<template><span class="starter-status" :data-tone="tone">{{ label }}</span></template>
<script setup>
defineProps({ label: { type: String, required: true }, tone: { type: String, default: 'neutral', validator: (value) => ['neutral', 'info', 'success', 'warning', 'danger'].includes(value) } })
</script>
<style scoped>
.starter-status { display: inline-flex; max-inline-size: 100%; box-sizing: border-box; padding: .25em .7em; border: 1px solid transparent; border-radius: var(--starter-control-radius); background: color-mix(in srgb, currentColor 9%, var(--starter-surface)); color: var(--starter-muted); font-size: var(--starter-font-small); line-height: 1.5; overflow-wrap: anywhere; min-inline-size: 0; white-space: normal; }
[data-tone="info"] { color: var(--starter-accent); }
[data-tone="success"] { color: var(--starter-success); }
[data-tone="warning"] { color: var(--starter-warning); }
[data-tone="danger"] { color: var(--starter-danger); }
@media (forced-colors: active) { .starter-status { color: CanvasText; border-color: CanvasText; } }
</style>
