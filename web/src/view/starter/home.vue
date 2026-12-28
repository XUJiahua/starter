<template>
  <PageContainer class="starter-home" :title="t('nav.home')" :description="subtitle">
    <template #actions><WorkspaceArtwork /></template>
    <section v-if="!application.context.capabilities.spaces.length" class="starter-home-welcome" :aria-label="t('home.noMembership')">
      <h2>{{ t('home.noMembershipTitle') }}</h2>
      <p>{{ t('home.noMembershipHint') }}</p>
      <p>
        {{ t('home.noMembershipDetails', { name: application.context.account.displayName || t('common.notProvided'), email: application.context.account.email || t('common.notProvided') }) }}
        <span v-if="application.context.account.email && application.context.account.emailUnverified"> {{ t('identity.common.unverifiedParen') }}</span>
      </p>
      <details :key="application.context.account.id" class="identity-account-id">
        <summary>{{ t('identity.common.viewAccountId') }}</summary>
        <code translate="no">{{ application.context.account.id }}</code>
      </details>
      <FormActions>
        <el-button @click="copyDetails">{{ t('home.copyDetails') }}</el-button>
        <el-button :loading="refreshing" @click="refreshMembership">{{ t('home.refreshMembership') }}</el-button>
      </FormActions>
      <p v-if="bareNotice" role="status">{{ bareNotice }}</p>
    </section>
    <section class="starter-home-welcome" v-else-if="!application.tenant && !application.context.capabilities.spaces.some(space => space.kind === 'platform')"><h2>{{ t('home.pickTenant') }}</h2><FormActions><el-button v-for="space in application.context.capabilities.spaces" :key="space.tenantId" @click="router.push({ path: '/starter', query: { tenant: space.tenantId } })">{{ space.displayName }}</el-button></FormActions></section>
    <section v-if="showFirstTenant" class="starter-home-first" aria-labelledby="home-first-tenant"><div><h2 id="home-first-tenant">{{ t('home.firstTenantTitle') }}</h2><p>{{ t('home.firstTenantHint') }}</p></div><router-link class="el-button el-button--primary starter-home-create" :to="{ name: 'StarterPlatformTenants', query: { create: '1' } }">{{ t('home.firstTenantAction') }}</router-link></section>
    <div class="home-sections">
      <section v-for="group in groups" :key="group.id" class="starter-home-group" :data-group="group.id" :aria-labelledby="`home-${group.id}`">
        <h2 :id="`home-${group.id}`">{{ t(group.id === 'business' ? 'home.shortcuts' : 'nav.group.admin') }}</h2>
        <ul class="starter-home-links">
          <li v-for="page in group.pages" :key="page.name" class="starter-home-item" :data-module="page.module">
            <el-icon class="starter-home-icon" aria-hidden="true"><component :is="page.icon" /></el-icon>
            <div class="starter-home-body">
              <router-link class="starter-home-link" :to="{ name: page.name, query: { tenant: application.tenant } }">{{ pageTitle(page) }}</router-link>
              <p v-if="page.descriptions">{{ page.descriptions[locale] }}</p>
            </div>
            <!-- Data pages offer a direct create entry when the effective actions allow it. -->
            <router-link v-if="canCreate(page)" class="el-button starter-home-create" :to="{ name: page.name, query: { tenant: application.tenant, create: '1' } }" :aria-label="t('home.createIn', { page: pageTitle(page) })"><el-icon aria-hidden="true"><Plus /></el-icon><span>{{ t('common.new') }}</span></router-link>
            <el-icon v-else class="starter-home-forward" aria-hidden="true"><ArrowRight /></el-icon>
          </li>
        </ul>
      </section>
    </div>
  </PageContainer>
</template>
<script setup>
import { ArrowRight, Plus } from '@element-plus/icons-vue'
import FormActions from '@/components/starter/FormActions.vue'
import WorkspaceArtwork from '@/components/starter/WorkspaceArtwork.vue'
import { locale, t } from '@/starter/locale'
import { pageTitle } from '@/starter/page-title'
import { computed, ref, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import { refreshContext } from '@/starter/context'
import { copy, identityAPI } from '@/starter/identity'
import PageContainer from '@/components/starter/PageContainer.vue'
import { pages } from '@/starter/modules'
import { application } from '@/starter/context'
import { navigationPages } from '@/starter/modules/registry'
import { canAct } from '@/starter/permissions'
const subtitle = computed(() => {
  const spaces = application.context.capabilities.spaces
  if (!application.tenant) return spaces.some(space => space.kind === 'platform') ? t('identity.common.platformSpace') : ''
  const tenant = spaces.find(space => space.tenantId === application.tenant)?.displayName || application.tenant
  return t('home.tenant', { tenant })
})
const router = useRouter(), refreshing = ref(false), bareNotice = ref('')
async function refreshMembership() {
  if (refreshing.value) return
  refreshing.value = true; bareNotice.value = ''
  try { const context = await refreshContext(); const spaces = context?.capabilities.spaces || []; if (spaces.length === 1 && spaces[0].kind === 'tenant') await router.replace({ path: '/starter', query: { tenant: spaces[0].tenantId } }); else bareNotice.value = t(spaces.length ? 'home.membershipUpdated' : 'home.stillNone') }
  catch { bareNotice.value = t('home.checkFailed') }
  finally { refreshing.value = false }
}
async function copyDetails() { try { const account = application.context.account; await copy(t('home.copyText', { name: account.displayName || t('common.notProvided'), email: `${account.email || t('common.notProvided')}${account.email && account.emailUnverified ? ' ' + t('identity.common.unverifiedParen') : ''}`, id: account.id })); bareNotice.value = t('home.copied') } catch { bareNotice.value = t('home.copyFailed') } }
function visible() { if (document.visibilityState === 'visible' && !application.context?.capabilities.spaces.length) refreshMembership() }
// Platform space only: with no tenant yet, the next step is creating the first one. A failed lookup just hides the prompt.
const noTenants = ref(false)
async function checkTenants() {
  if (application.tenant || !available.value.some(page => page.name === 'StarterPlatformTenants')) return
  try { noTenants.value = (await identityAPI('/platform/tenants?limit=1&offset=0')).data.length === 0 } catch { noTenants.value = false }
}
onMounted(() => { document.addEventListener('visibilitychange', visible); checkTenants() })
onUnmounted(() => document.removeEventListener('visibilitychange', visible))
const available = computed(() => navigationPages(pages, application.context, application.tenant))
const showFirstTenant = computed(() => noTenants.value && !application.tenant)
const groups = computed(() => ['business', 'admin'].map(id => ({ id, pages: available.value.filter(page => page.group === id) })).filter(group => group.pages.length))
const canCreate = page => page.group === 'business' && page.sharedView === true && page.createShortcut !== false && canAct(page.module, 'create')
</script>
<style scoped lang="scss">
.starter-home {
  container-type: inline-size;
  margin-inline: auto;
  max-inline-size: 74rem;
  padding-block-end: var(--starter-space-lg);
  :deep(.starter-page-header) {
    display: grid; grid-template-columns: minmax(0, 1fr) minmax(4rem, 7rem);
    align-items: center; gap: var(--starter-space-sm);
    margin-block-end: var(--starter-space-xl);
  }
  :deep(.starter-page-intro h1) { font-size: var(--starter-font-heading); }
  :deep(.starter-page-actions) { justify-content: end; }
  .starter-artwork { max-inline-size: 100%; height: 6rem; }
}
.home-sections {
  display: grid; grid-template-columns: minmax(0, 1.55fr) minmax(0, 1fr);
  gap: var(--starter-space-2xl) var(--starter-column-gap);
}
.starter-home-group:only-child { grid-column: 1 / -1; max-inline-size: 50rem; }
.starter-home-group h2 {
  font-size: var(--starter-font-group); font-weight: 650; margin: 0; padding-block-end: var(--starter-space-md);
  border-block-end: 1px solid var(--starter-border);
}
.starter-home-links { list-style: none; padding: 0; margin: 0; }
.starter-home-item {
  --tile: var(--starter-accent);
  position: relative; display: grid; align-items: center;
  grid-template-columns: auto minmax(0, 1fr) auto;
  gap: var(--starter-space-md); padding-block: var(--starter-space-lg);
  min-inline-size: 0;
  & + & { border-block-start: 1px solid var(--starter-border); }
  &:has(.starter-home-link:hover) .starter-home-link { color: var(--starter-accent); }
  &:has(.starter-home-link:focus-visible) { outline: 2px solid var(--starter-focus); outline-offset: 2px; }
  &[data-module="customers"] { --tile: var(--starter-mark-jade); }
  &[data-module="attachments"] { --tile: var(--starter-mark-blue); }
  &[data-module="workorders"] { --tile: var(--starter-mark-orange); }
}
.starter-home-item .starter-home-icon {
  inline-size: 3.125rem; block-size: 3.125rem; border-radius: var(--starter-radius);
  background: color-mix(in srgb, var(--tile) 10%, var(--starter-surface));
  color: var(--tile); font-size: var(--starter-font-icon);
}
.starter-home-body { min-inline-size: 0; overflow-wrap: anywhere; }
.starter-home-link { font-weight: 650; color: var(--starter-text); font-size: var(--starter-font-section); text-decoration: none; }
.starter-home-link::after { content: ''; position: absolute; inset: 0; }
.starter-home-link:focus-visible { outline: none; }
.starter-home-body p { margin: var(--starter-space-xs) 0 0; color: var(--starter-muted); font-size: var(--starter-font-support); line-height: 1.5; }
.starter-home-first, .starter-home-welcome { max-inline-size: 48rem; margin-block-end: var(--starter-group-gap); overflow-wrap: anywhere; }
.starter-home-first h2, .starter-home-welcome h2 { margin: 0; font-size: var(--starter-font-group); }
.starter-home-first p, .starter-home-welcome p { margin-block: var(--starter-space-sm); color: var(--starter-muted); line-height: 1.65; }
.identity-account-id summary { width: fit-content; cursor: pointer; color: var(--starter-accent); min-block-size: max(44px, var(--starter-control-height)); align-content: center; }
.identity-account-id code { display: block; user-select: all; margin-block-end: var(--starter-space); }
.starter-home-create { z-index: 1; position: relative; min-block-size: 44px; text-decoration: none; }
.starter-home-item .starter-home-create {
  color: var(--starter-accent); border-color: transparent; padding-inline: var(--starter-row-padding); background: var(--starter-tint);
  &:hover { border-color: var(--starter-accent); }
}
.starter-home-forward { color: var(--starter-muted); pointer-events: none; justify-self: end; }
[data-group="admin"] {
  .starter-home-item { gap: var(--starter-space-sm); padding-block: var(--starter-space-sm); border: 0; }
  .starter-home-link { font-size: var(--starter-control-font); font-weight: 600; }
  .starter-home-icon { inline-size: 1.5rem; block-size: 1.5rem; color: var(--starter-muted); background: none; font-size: var(--starter-font-icon); }
}
@container (max-width: 54rem) {
  .home-sections { grid-template-columns: minmax(0, 1fr); }
  .starter-home-item { gap: var(--starter-space-sm); padding-block: var(--starter-space-md); }
  .starter-home :deep(.starter-page-header) { margin-block-end: var(--starter-space-md); }
  .starter-home .starter-artwork { height: 4.75rem; }
}
@container (max-width: 22rem) {
  .starter-home-item .starter-home-icon { inline-size: 2.5rem; block-size: 2.5rem; font-size: var(--starter-font-icon); }
  .starter-home-item { gap: var(--starter-space); }
  .starter-home-item .starter-home-create { padding-inline: var(--starter-space); }
}
@container (max-width: 17rem) {
  .starter-home :deep(.starter-page-header), .starter-home-item { grid-template-columns: minmax(0, 1fr); }
  .starter-home :deep(.starter-page-actions), .starter-home-item .starter-home-icon, .starter-home-forward { display: none; }
  .starter-home-create { justify-self: start; }
}
@media (forced-colors: active) {
  .starter-home-item .starter-home-create { border-color: CanvasText; }
}
</style>
