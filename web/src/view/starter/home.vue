<template>
  <PageContainer class="starter-home" :title="t('nav.home')" :description="t('home.tenant', { tenant: application.tenant ? (application.context?.capabilities.spaces.find(space => space.tenantId === application.tenant)?.displayName || application.tenant) : t('home.noTenant') })">
    <template #actions><WorkspaceArtwork /></template>
    <section class="starter-panel" v-if="!application.context.capabilities.spaces.length" :aria-label="t('home.noMembership')"><h2>{{ t('home.noMembershipTitle') }}</h2><p>{{ t('home.noMembershipHint') }}</p><p>{{ t('home.noMembershipDetails', { name: application.context.account.displayName || t('common.notProvided'), email: application.context.account.email || t('common.notProvided') }) }}<span v-if="application.context.account.email && application.context.account.emailUnverified"> {{ t('identity.common.unverifiedParen') }}</span></p><p class="identity-account-id">{{ t('home.accountId', { id: application.context.account.id }) }}</p><FormActions><el-button @click="copyDetails">{{ t('home.copyDetails') }}</el-button><el-button :loading="refreshing" @click="refreshMembership">{{ t('home.refreshMembership') }}</el-button></FormActions><p v-if="bareNotice" role="status">{{ bareNotice }}</p></section>
    <section class="starter-panel" v-else-if="!application.tenant && !application.context.capabilities.spaces.some(space => space.kind === 'platform')"><h2>{{ t('home.pickTenant') }}</h2><FormActions><el-button v-for="space in application.context.capabilities.spaces" :key="space.tenantId" @click="router.push({ path: '/starter', query: { tenant: space.tenantId } })">{{ space.displayName }}</el-button></FormActions></section>
    <section v-if="showFirstTenant" class="starter-home-first" aria-labelledby="home-first-tenant"><div><h2 id="home-first-tenant">{{ t('home.firstTenantTitle') }}</h2><p>{{ t('home.firstTenantHint') }}</p></div><router-link class="el-button el-button--primary starter-home-create" :to="{ name: 'StarterPlatformTenants', query: { create: '1' } }">{{ t('home.firstTenantAction') }}</router-link></section>
    <section v-for="group in groups" :key="group.id" class="starter-home-group" :data-group="group.id" :aria-labelledby="`home-${group.id}`">
      <h2 :id="`home-${group.id}`">{{ t(`nav.group.${group.id}`) }}</h2>
      <ul class="starter-home-cards">
        <li v-for="page in group.pages" :key="page.name" class="starter-home-card" :data-module="page.module">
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
  margin-inline: auto;
  max-inline-size: var(--starter-content-max);
  :deep(.starter-page-header) {
    display: grid; grid-template-columns: minmax(0, 1fr) minmax(4rem, 24%);
    align-items: center; gap: 0; padding-inline: clamp(1.25rem, 3vw, 2.75rem);
    background: linear-gradient(110deg, var(--starter-tint) 40%, color-mix(in srgb, var(--starter-action) 18%, var(--starter-surface)));
    border-radius: calc(var(--starter-radius) * 1.5); border: 1px solid transparent;
  }
  :deep(.starter-page-intro) { padding-block: 1.5rem; overflow-wrap: anywhere; }
  :deep(.starter-page-intro h1) { font-size: 1.75rem; }
  :deep(.starter-page-actions) { justify-content: center; }
  .starter-artwork { height: clamp(7rem, 11vw, 10rem); }
}
.starter-home-group { margin-block: 2rem; }
.starter-home-group h2 { font-size: 1.125rem; font-weight: 650; margin: 0 0 1rem; }
.starter-home-cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 16rem), 1fr)); gap: 1rem; list-style: none; padding: 0; margin: 0; }
.starter-home-card {
  --tile: var(--starter-accent);
  position: relative; display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center;
  gap: .875rem; padding: 1.125rem; border: 1px solid var(--starter-border); border-radius: var(--starter-radius);
  background: var(--starter-surface); min-inline-size: 0; box-shadow: var(--starter-shadow);
  &:hover { border-color: var(--starter-accent); }
  &[data-module="customers"] { --tile: var(--starter-mark-jade); }
  &[data-module="attachments"] { --tile: var(--starter-mark-blue); }
  &[data-module="workorders"] { --tile: var(--starter-mark-orange); }
}
.starter-home-card .starter-home-icon {
  inline-size: max(44px, 2.875rem); block-size: max(44px, 2.875rem); border-radius: var(--starter-radius);
  background: color-mix(in srgb, var(--tile) 10%, var(--starter-surface)); color: var(--tile); font-size: 1.375rem;
}
.starter-home-body { min-inline-size: 0; overflow-wrap: anywhere; }
.starter-home-link { font-weight: 650; color: var(--starter-text); text-decoration: none; display: inline-flex; min-block-size: 1.5rem; align-items: center; }
/* The card links to its page. A separate shortcut sits above its hit area. */
.starter-home-link::after { content: ''; position: absolute; inset: 0; border-radius: var(--starter-radius); }
.starter-home-link:focus-visible { outline: none; }
.starter-home-card:has(.starter-home-link:focus-visible) { outline: 2px solid var(--starter-focus); outline-offset: 2px; }
.starter-home-body p { margin: .25rem 0 0; color: var(--starter-muted); font-size: .875rem; line-height: 1.5; }
.starter-home-first { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 1rem; margin-block-end: 1.5rem; padding: 1.25rem; border: 1px solid var(--starter-accent); border-radius: var(--starter-radius); background: var(--starter-surface); }
.starter-home-first h2 { margin: 0 0 .25rem; font-size: 1.0625rem; color: var(--starter-text); }
.starter-home-first p { margin: 0; color: var(--starter-muted); }
.starter-home-create { z-index: 1; position: relative; min-block-size: 44px; text-decoration: none; }
.starter-home-card .starter-home-create { color: var(--starter-accent); border-color: transparent; padding-inline: .625rem; background: var(--starter-raised); }
.starter-home-card .starter-home-create:hover { background: var(--starter-tint); }
.starter-home-forward { color: var(--starter-muted); pointer-events: none; justify-self: end; }
[data-group="admin"] {
  .starter-home-cards { grid-template-columns: repeat(auto-fit, minmax(min(100%, 21rem), 1fr)); gap: .75rem 1rem; }
  .starter-home-card { box-shadow: none; }
  .starter-home-icon { color: var(--starter-muted); background: var(--starter-page); }
}
@media (min-width: 50.0625rem) {
  [data-group="business"] {
    .starter-home-card { grid-template-columns: 1fr auto; align-content: start; padding: 1.375rem; gap: 1.25rem; }
    .starter-home-body { grid-row: 2; grid-column: 1 / -1; }
    .starter-home-link { font-size: 1.125rem; }
  }
}
@media (max-width: 50rem) {
  .starter-home-card { gap: .625rem; padding: .875rem; }
  .starter-home-group { margin-block: 1.25rem; }
}
@media (forced-colors: active) {
  .starter-home :deep(.starter-page-header), .starter-home-card .starter-home-create { border-color: CanvasText; }
}
.identity-account-id { overflow-wrap: anywhere; }
</style>
