<template>
  <nav :aria-label="t('nav.business')" :class="{ collapsed }" class="application-nav">
    <router-link :to="{ path: '/starter', query: { tenant } }" :aria-label="t('nav.home')" :title="collapsed ? t('nav.home') : undefined" @click="emit('navigate')"><el-icon v-if="collapsed" aria-hidden="true"><House /></el-icon><template v-else>{{ t('nav.home') }}</template></router-link>
    <!-- Business and administration groups; a group heading names the list for assistive tech. -->
    <template v-for="group in groups" :key="group.id">
      <h2 :id="`${navId}-${group.id}`" class="application-nav-group">{{ t(`nav.group.${group.id}`) }}</h2>
      <ul :aria-labelledby="`${navId}-${group.id}`">
        <li v-for="page in group.pages" :key="page.name">
          <router-link :to="{ name: page.name, query: { tenant } }" custom v-slot="{ href, navigate }">
            <a :href="href" :aria-label="pageTitle(page)" :title="collapsed ? pageTitle(page) : undefined" :aria-current="activeName === page.name ? (route.name === page.name ? 'page' : 'location') : undefined" @click="(event) => { navigate(event); emit('navigate') }">
              <el-icon aria-hidden="true"><component :is="page.icon" /></el-icon><span>{{ pageTitle(page) }}</span></a>
          </router-link>
        </li>
      </ul>
    </template>
  </nav>
</template>
<script setup>
import { House } from '@element-plus/icons-vue'
import { t } from '@/starter/locale'
import { pageTitle } from '@/starter/page-title'
import { computed, useId } from 'vue'
import { useRoute } from 'vue-router'
const route = useRoute(), navId = useId()
const props = defineProps({ activeName: { type: String, default: '' }, pages: { type: Array, required: true }, collapsed: { type: Boolean, default: false }, tenant: { type: String, default: '' } })
const emit = defineEmits(['navigate'])
const groups = computed(() => ['business', 'admin'].map(id => ({ id, pages: props.pages.filter(page => (page.group || 'business') === id) })).filter(group => group.pages.length))
</script>
<style scoped>
.application-nav { display: grid; gap: .25rem; padding: .5rem; }
.application-nav ul { display: grid; gap: .25rem; list-style: none; margin: 0; padding: 0; }
.application-nav-group { margin: .75rem .9rem .25rem; font-size: .75rem; font-weight: 600; letter-spacing: .02em; color: var(--starter-muted); }
.collapsed .application-nav-group { inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); margin: 0; }
a { display: flex; align-items: center; gap: .75rem; padding: .9rem; color: var(--starter-muted); text-decoration: none; border-inline-start: 3px solid transparent; border-radius: .5rem; min-block-size: 2.75rem; box-sizing: border-box; }
a[aria-current] { border-inline-start-color: var(--el-color-primary); background: var(--starter-tint); color: var(--starter-text); font-weight: 650; }
.collapsed a span { display: none; }
a:hover { color: var(--starter-accent); background: var(--starter-raised); }
@media (forced-colors: active) { a[aria-current] { border-color: Highlight; } }
</style>
