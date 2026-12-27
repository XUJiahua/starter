<template>
  <el-drawer v-if="drawer" :model-value="true" :title="title" :with-header="false" size="min(42rem, 100vw)"
    :before-close="close" @opened="focusHeading">
    <slot />
  </el-drawer>
  <slot v-else />
</template>
<script setup>
import { computed } from 'vue'
import { useModalPause } from '@/starter/presentation'
const props = defineProps({ drawer: Boolean, title: String, close: Function })
const emit = defineEmits(['opened'])
useModalPause(computed(() => props.drawer))
function focusHeading() { emit('opened') }
</script>
