<template>
  <span class="starter-record-mark" :data-mark="mark" aria-hidden="true">
    <svg viewBox="0 0 24 24" focusable="false">
      <path v-if="icon === 'folder'" d="M2 6a2 2 0 0 1 2-2h5l3 3h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2ZM2 10h20" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" />
      <path v-else-if="icon === 'file'" d="M6 2h8l5 5v15H5V2Zm7 1v6h5M9 13h6m-6 4h4" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" />
      <path v-else-if="icon === 'ticket'" d="M2 4h20v5a3 3 0 0 0 0 6v5H2v-5a3 3 0 0 0 0-6zm13 0v3m0 3v4m0 3v3" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" />
      <path v-else :d="shapes[mark]" fill="currentColor" />
    </svg>
  </span>
</template>
<script setup>
import { computed } from 'vue'
import { workspaceFor } from '@/starter/modules'
const props = defineProps({ id: { type: String, required: true }, module: { type: String, required: true } })
// Decorative geometric marks stay consistent between the directory, table and detail.
const shapes = [
  'M1 20 11 3h5L6 20zm8 0 8-14 2.5 4.5L14 20zm8 0 3.8-6.5L24 20z',
  'M12 0l2 7 6-4-3 7 7 2-7 2 3 7-6-4-2 7-2-7-6 4 3-7-7-2 7-2-3-7 6 4z',
  'M1 2h6v5q0 10 10 10h5v6h-5Q1 23 1 7zm9 0h6v6h6v6h-5q-7 0-7-7z',
  'M12 0q1 11 12 12-11 1-12 12Q11 13 0 12 11 11 12 0',
  'M1 13Q7 2 23 2 17 13 1 13zm0 9q7-10 22-10Q17 22 1 22',
  'M2 6.5 12 1l10 5.5L12 12zm0 6L5.5 11l6.5 3.5 6.5-3.5 3.5 1.5L12 18zM2 18l3-1.5 7 4 7-4 3 1.5-10 5.5z',
  'M2 4h5v17H2zm8 4h5v13h-5zm8-6h4v19h-4z'
]
const icon = computed(() => workspaceFor(props.module).mark)
const mark = computed(() => icon.value === 'ticket' ? 0 : (parseInt(props.id.slice(0, 6), 16) || 0) % shapes.length)
</script>
<style scoped>
.starter-record-mark { --ink: var(--starter-accent); display: inline-grid; place-items: center; flex: none; inline-size: 2.5rem; aspect-ratio: 1; color: var(--ink); background: color-mix(in srgb, var(--ink) 9%, var(--starter-surface)); border-radius: var(--starter-radius); }
.starter-record-mark svg { inline-size: 65%; }
[data-mark="1"] { --ink: var(--starter-mark-orange); }
[data-mark="2"] { --ink: var(--starter-mark-jade); }
[data-mark="3"] { --ink: var(--starter-mark-purple); }
[data-mark="4"] { --ink: var(--starter-mark-blue); }
[data-mark="5"] { --ink: var(--starter-mark-teal); }
[data-mark="6"] { --ink: var(--starter-mark-gold); }
</style>
