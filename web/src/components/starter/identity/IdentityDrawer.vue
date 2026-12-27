<template>
  <el-drawer v-bind="$attrs" :title="title" class="starter-application" @opened="focusStart">
    <template #header="{ titleId, titleClass }">
      <h2 :id="titleId" ref="heading" :class="titleClass" tabindex="-1">{{ title }}</h2>
    </template>
    <div ref="content" class="identity-drawer-content" @focusin="revealFocus">
      <slot />
    </div>
  </el-drawer>
</template>

<script setup>
import { ref } from 'vue'

defineOptions({ inheritAttrs: false })
defineProps({ title: { type: String, required: true } })
const heading = ref(null)
const content = ref(null)

function focusStart() {
  // A retained drawer can reopen on a different account or role. Show the
  // context first, unless the user already entered a field during the animation.
  if (!content.value || content.value.contains(document.activeElement)) return
  const body = content.value.closest('.el-drawer__body')
  if (body) body.scrollTop = 0
  heading.value?.focus({ preventScroll: true })
}

function revealFocus({ target }) {
  // Focus wrapping can move to the last action with scrolling suppressed.
  if (target === document.activeElement) target.scrollIntoView({ block: 'nearest', inline: 'nearest' })
}
</script>

<style scoped>
h2 { margin: 0; overflow-wrap: anywhere; }
h2:focus-visible { outline: 2px solid var(--starter-focus); outline-offset: 2px; }
</style>
