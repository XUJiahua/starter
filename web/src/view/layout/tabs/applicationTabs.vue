<template>
  <nav v-if="items.length" :aria-label="t('nav.tabs')" class="application-tabs" ref="scroller">
    <div v-for="item in items" :key="item.fullPath" class="application-tab">
      <router-link :to="item.fullPath" custom v-slot="{ href, navigate }"><a :href="href" :aria-current="currentPath === item.fullPath ? 'page' : undefined" @click="navigate">{{ tabTitle(item) }}</a></router-link>
      <IconAction :icon="Close" :label="t('nav.closeTab', { title: tabTitle(item) })" @click="emit('close', item)" />
    </div>
  </nav>
</template>
<script setup>
import { t } from '@/starter/locale'
import { computed, nextTick, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { applicationTabPath } from '@/starter/navigation'
import { routeTitle } from '@/starter/page-title'
const router = useRouter()
const tabTitle = item => routeTitle(router.resolve(item.fullPath))
const route = useRoute()
const currentPath = computed(() => applicationTabPath(router, route))
const scroller = ref()
watch(currentPath, async () => {
  await nextTick()
  const list = scroller.value, active = list?.querySelector('[aria-current="page"]')
  if (!active) return
  const box = list.getBoundingClientRect(), tab = active.getBoundingClientRect()
  const delta = tab.left < box.left ? tab.left - box.left - 8 : tab.right > box.right ? tab.right - box.right + 8 : 0
  if (delta) list.scrollBy({ left: delta })
}, { flush: 'post' })
import IconAction from '@/components/starter/IconAction.vue'
import { Close } from '@element-plus/icons-vue'
defineProps({ items: { type: Array, required: true } })
const emit = defineEmits(['close'])
</script>
<style scoped>
.application-tabs { display: flex; gap: .25rem; overflow-x: auto; flex-shrink: 0; padding: .25rem .5rem; border-bottom: 1px solid var(--starter-border); background: var(--starter-surface); scroll-padding-inline: .5rem; }
.application-tab { display: flex; align-items: center; flex: none; max-inline-size: min(100%, 24rem); }
a { position: relative; display: flex; align-items: center; box-sizing: border-box; color: inherit; text-decoration: none; padding: .625rem .5rem; min-block-size: max(44px, 2.75rem); min-inline-size: 0; font-weight: 600; scroll-margin-inline: .5rem; }
a[aria-current="page"] { color: var(--starter-accent); }
a[aria-current="page"]::after { content: ""; position: absolute; inset-inline: .5rem; inset-block-end: 0; border-block-end: 3px solid var(--starter-accent); }
@media (forced-colors: active) { a[aria-current="page"]::after { border-color: Highlight; } }
</style>
