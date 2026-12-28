<template>
  <LayoutFrame class="application-frame">
    <template #header>
    <a href="#starter-main" :inert="drawer" class="skip-navigation" @click.prevent="focusMain">{{ t('nav.skip') }}</a>
    <HeaderFrame :inert="drawer" class="application-header">
      <div class="application-header-main">
      <IconAction id="application-navigation-trigger" ref="menuButton" :icon="MenuIcon" :label="drawer ? t('nav.close') : t('nav.open')" aria-controls="application-drawer" class="mobile-menu" :aria-expanded="drawer" @click="drawer = !drawer" />
      <div class="application-identity-group"><router-link to="/starter" class="application-brand" :aria-label="applicationName" :title="applicationName"><ApplicationBrand /></router-link><PreviewVersion compact :paused="modalOpen || application.dirty || authBusy" /></div>
      <label class="starter-control-label is-inline tenant-label"><span>{{ t('shell.space') }}</span><select class="starter-native-field tenant-select" :value="application.tenant" :aria-label="t('shell.space')" :disabled="!spaceOptions().length" @change="selectTenant($event.target.value, $event.target)"><option v-if="!spaceOptions().length" value="">{{ t('identity.account.title') }}</option><option v-else-if="!application.tenant && !application.context.capabilities.spaces.some(space => space.kind === 'platform')" value="" disabled>{{ t('shell.chooseTenant') }}</option><option v-for="space in spaceOptions()" :key="space.value" :value="space.value">{{ space.label }}</option></select></label>
      <div class="application-tools">
        <IconAction :icon="Refresh" :label="t('shell.refresh')" @click="refresh" />
        <IconAction :icon="appStore.isDark ? Sunny : Moon" :label="appStore.isDark ? t('shell.light') : t('shell.dark')" @click="appStore.toggleTheme(!appStore.isDark)" />
        <AboutLicense />
      </div>
      <AccountMenu v-if="application.context" :name="accountName" :busy="authBusy" :unified-logout-available="Boolean(application.context.externalSession?.unifiedLogoutAvailable)" @logout="logout" @unified-logout="unifiedLogout"><router-link :to="{ path: '/starter/account', query: route.query }">{{ t('identity.account.title') }}</router-link><LanguagePicker /></AccountMenu>
      </div>
    </HeaderFrame>
    </template>
    <template #aside>
    <aside :inert="drawer" :class="{ collapsed }" class="application-sidebar"><ApplicationNav :active-name="location.activeName" :pages="visiblePages" :tenant="application.tenant" :collapsed="collapsed" /><IconAction class="collapse-navigation" :icon="collapsed ? Expand : Fold" :aria-expanded="!collapsed" :label="collapsed ? t('nav.expand') : t('nav.collapse')" @click="collapsed = !collapsed" /></aside>
    </template>
    <template v-if="openPageTabs" #tabs><ApplicationTabs :inert="drawer" :items="application.tabs" @close="(tab) => closeApplicationTab(router, tab)" /></template>
    <el-drawer id="application-drawer" v-model="drawer" :title="t('nav.business')" direction="ltr" size="85%" class="starter-application application-drawer" @closed="restoreNavigationFocus"><ApplicationNav :active-name="location.activeName" :pages="visiblePages" :tenant="application.tenant" @navigate="drawer = false" /></el-drawer>
    <main :inert="drawer" id="starter-main" ref="main" tabindex="-1" class="application-main">
      <p v-if="application.context?.externalSession?.checkMode === 'refresh' && !application.context.externalSession.renewalAvailable" role="status">{{ t('identity.account.noRenewal', { expiresAt: application.context.externalSession.expiresAt }) }}</p>
      <div v-if="application.notice" role="status"><Feedback kind="info" :message="application.notice" dismissible @dismiss="dismissNotice" /></div>
      <!-- Recovery must remain operable while the protected page is inert. -->
      <Feedback v-if="application.context && application.status === 'unavailable' && !error && ['shell.permissionUnavailable', 'shell.contextUnavailable'].includes(application.error?.key)" kind="error" :message="errorMessage">
        <template #actions><el-button ref="recovery" :disabled="authBusy" @click="refresh">{{ t('shell.refreshReview') }}</el-button></template>
      </Feedback>
      <el-alert v-else-if="application.error || error" :title="errorMessage" type="error" :closable="false" />
      <section v-if="!application.context || retrying" class="starter-shell-state">
        <el-icon aria-hidden="true"><Refresh /></el-icon>
        <h1>{{ t('nav.home') }}</h1>
        <p role="status">{{ retrying || application.status === 'loading' ? t('shell.loading') : t('shell.unavailable') }}</p>
        <el-button type="primary" :disabled="retrying" @click="refresh">{{ t('common.retry') }}</el-button>
        <router-link to="/login">{{ t('common.signIn') }}</router-link>
      </section>
      <section v-else-if="blocked" class="starter-shell-state">
        <el-icon aria-hidden="true"><Lock /></el-icon>
        <h1>{{ routeTitle(route) }}</h1>
        <p role="status">{{ blocked }}</p>
        <router-link to="/starter">{{ t('shell.return') }}</router-link>
      </section>
      <div v-else :inert="contentInert"><router-view v-slot="{ Component }"><component :is="Component" :key="epochs.viewEpoch" /></router-view></div>

    </main>
  </LayoutFrame>
</template>
<script setup>
import { t } from '@/starter/locale'
import { applicationName, openPageTabs } from '@/starter/branding'
import ApplicationBrand from '@/components/starter/ApplicationBrand.vue'
import { routeTitle } from '@/starter/page-title'
import AccountMenu from '@/components/starter/AccountMenu.vue'
import LanguagePicker from '@/components/starter/LanguagePicker.vue'
import { useAppStore } from '@/pinia'
import { computed, onMounted, onUnmounted, nextTick, provide, ref, shallowReactive, watch } from 'vue'
import { useEventListener, useMediaQuery } from '@vueuse/core'
import { useRoute, useRouter } from 'vue-router'
import LayoutFrame from './frame.vue'
import HeaderFrame from './header/frame.vue'
import PreviewVersion from '@/components/starter/PreviewVersion.vue'
import IconAction from '@/components/starter/IconAction.vue'
import AboutLicense from '@/components/starter/AboutLicense.vue'
import { Lock, Refresh, Sunny, Moon, Expand, Fold } from '@element-plus/icons-vue'
import MenuIcon from '@/components/starter/MenuIcon.vue'
import { modalOpen, useModalPause } from '@/starter/presentation'
import ApplicationTabs from './tabs/applicationTabs.vue'
import ApplicationNav from './aside/applicationNav.vue'
import { application, clearContext, refreshContext, spaceOptions } from '@/starter/context'
import Feedback from '@/components/starter/Feedback.vue'
import { pageStatus, requestNavigation, closeApplicationTab, cancelNavigationConfirmation } from '@/starter/navigation'
import { navigationPages, navigationLocation } from '@/starter/modules/registry'
import { pages } from '@/starter/modules'
import { epochs, session } from '@/starter/session'
import { canAct } from '@/starter/permissions'
import { endStarterSession, beginUnifiedLogout } from '@/api/starter/auth'
import { confirmAction } from '@/starter/page'
const appStore = useAppStore()
const route = useRoute(); const router = useRouter()
const drawer = ref(false); const menuButton = ref(); const main = ref(); const error = ref(''); const authBusy = ref(false)
const errorMessage = computed(() => {
  const key = error.value || application.error?.key
  if (route.name === 'StarterAccount' && ['shell.permissionUnavailable', 'shell.contextUnavailable'].includes(key)) return t('identity.account.unavailable')
  return key ? t(key) : ''
})
useModalPause(drawer)
const accountName = computed(() => application.context?.account?.displayName || application.context?.username || t('identity.account.title'))
const visiblePages = computed(() => navigationPages(pages, application.context, application.tenant))
const location = computed(() => navigationLocation(pages, route.name, application.context, application.tenant))
// An unresolved command must stay paused while the user follows review
// links. Keep anonymous progress by module, never its record names or IDs.
const interruptions = shallowReactive(new Map())
provide('workspaceInterruptions', interruptions)
provide('sessionActions', { busy: authBusy, logout, unifiedLogout })
watch([() => application.tenant, () => epochs.sessionEpoch], () => interruptions.clear(), { flush: 'sync' })
watch(() => route.fullPath, () => {
  for (const [module, report] of interruptions) {
    if (report.kind !== 'uncertain') interruptions.delete(module)
  }
}, { flush: 'sync' })
watch(() => application.context, () => {
  for (const module of interruptions.keys()) {
    if (!canAct(module, 'read')) interruptions.delete(module)
  }
})
const compact = useMediaQuery('(min-width: 50.0625rem) and (max-width: 73rem)')
const manualCollapse = ref(null)
const collapsed = computed({
  get: () => manualCollapse.value ?? compact.value,
  set: value => { manualCollapse.value = value }
})
const blocked = computed(() => pageStatus(route))
// Tunnel editors preserve focus during background refresh; their own guards lock writes.
const contentInert = computed(() => epochs.status !== 'ready' || authBusy.value || (application.status !== 'ready' && !(application.status === 'refreshing' && location.value.current?.module === 'tunnel')))
async function restoreNavigationFocus(event) {
  event?.preventDefault()
  drawer.value = false
  await nextTick()
  document.getElementById('application-navigation-trigger')?.focus()
}
const focusMain = () => main.value?.focus()
// The dismiss button is removed with the notice; keep keyboard users in the main region.
function dismissNotice() { application.notice = ''; focusMain() }
const retrying = ref(false), recovery = ref(null)
watch(recovery, button => {
  if (button && (document.activeElement === document.body || document.activeElement?.closest('[inert]'))) button.$el.focus()
}, { flush: 'post' })
async function refresh() {
  if (retrying.value) return
  try {
    if (application.context) await refreshContext()
    else {
      // Cold entry has no confirmed tenant or tab. Reuse the normal guard,
      // including canonicalization of an unavailable requested tenant.
      retrying.value = true
      await router.replace({ path: route.path, query: route.query, hash: route.hash, force: true })
    }
  } catch { /* Store presents retry. */ }
  finally { retrying.value = false }
}
// A cancelled switch (dirty draft kept) leaves the committed tenant in place; the native control is
// reset to it so it never shows a tenant that is not active.
async function selectTenant(tenant, control) {
  await requestNavigation(router, { path: '/starter', query: tenant ? { tenant } : { space: 'platform' } })
  if (control) control.value = application.tenant
}
async function logout() {
  if (authBusy.value) return
  if (application.dirty) { try { await confirmAction(t('shell.logoutConfirm'), t('shell.logout')) } catch { return } }
  authBusy.value = true; error.value = ''
  try {
    if (session.state.status === 'auth-unknown') await session.recoverLogout(endStarterSession)
    else await session.authenticate(endStarterSession)
    clearContext(); await router.replace('/login')
  } catch (err) { error.value = err.code === 'account_changed' ? 'shell.accountChanged' : 'shell.logoutUnknown' }
  finally { authBusy.value = false }
}
async function unifiedLogout() {
  if (authBusy.value || !application.context?.externalSession?.unifiedLogoutAvailable) return
  if (application.dirty) { try { await confirmAction(t('shell.unifiedLogoutConfirm'), t('shell.unifiedLogout')) } catch { return } }
  authBusy.value = true; error.value = ''
  try {
    const result = await beginUnifiedLogout()
    const target = result?.data?.redirectUrl
    if (typeof target !== 'string' || !target) throw new Error('统一退出去向缺失')
    window.location.assign(target)
  } catch (err) {
    authBusy.value = false
    if (err?.response?.status === 401) { clearContext(); await router.replace('/login'); return }
    error.value = err?.response?.data?.identityCode === 'unified_logout_unsupported' ? 'shell.unifiedLogoutUnsupported' : 'shell.unifiedLogoutUnknown'
  }
}
watch(() => epochs.status, (status, previous) => {
  if (status === 'expired') { cancelNavigationConfirmation(); clearContext(); router.replace('/login') }
  if (previous !== 'unavailable' || status !== 'ready') return
  // The shell already refreshed permissions. Only a stopped preflight is
  // resolved here. An uncertain write still needs the user's explicit review.
  for (const [module, report] of interruptions) {
    if (report.kind === 'interrupted') interruptions.set(module, { kind: 'recovered' })
  }
})
watch(() => epochs.viewEpoch, () => {
  cancelNavigationConfirmation()
  main.value?.scrollTo(0, 0)
  main.value?.closest('.starter-viewport')?.scrollTo(0, 0)
})
const refreshExistingSpace = () => { if (application.context?.capabilities.spaces.length) refresh() }
useEventListener(window, 'storage', event => {
  if ((event.key === 'token' || event.key === null) && !session.credentialsCurrent() && !authBusy.value && session.allowsRequests()) refresh()
})
const beforeUnload = (event) => { if (application.dirty) { event.preventDefault(); event.returnValue = '' } }
onMounted(() => { window.addEventListener('focus', refreshExistingSpace); window.addEventListener('beforeunload', beforeUnload) })
onUnmounted(() => { cancelNavigationConfirmation(); window.removeEventListener('focus', refreshExistingSpace); window.removeEventListener('beforeunload', beforeUnload) })
</script>
<style>
.application-sidebar { inline-size: 14rem; flex-shrink: 0; border-inline-end: 1px solid var(--starter-border); background: var(--starter-surface); }
.application-sidebar.collapsed { inline-size: 4.75rem; }
.collapse-navigation { margin: .75rem; }
.application-header { padding: .75rem 1.25rem; }
.application-header-main, .application-tools { display: flex; flex-wrap: wrap; align-items: center; gap: .75rem; min-inline-size: 0; }
.application-identity-group { display: flex; flex: 1 1 12rem; flex-wrap: wrap; align-items: center; gap: .5rem; min-inline-size: 0; }
.application-tools { gap: .5rem; }
.application-brand { display: flex; align-items: center; gap: .5rem; font-size: 1.125rem; font-weight: 700; color: inherit; text-decoration: none; min-inline-size: 0; max-inline-size: 100%; }
.tenant-label { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; min-inline-size: 0; max-inline-size: 100%; }
.tenant-select { inline-size: 9rem; max-inline-size: 100%; }
.application-main { min-inline-size: 0; flex: 1; }
.skip-navigation { position: fixed; inset-block-start: -100px; z-index: 3000; background: var(--starter-surface); padding: .75rem; }
.skip-navigation:focus { inset-block-start: 0; }
.application-header .starter-icon-action.mobile-menu { display: none; }
.application-drawer { max-inline-size: min(22rem, calc(100vw - 1rem)); }
@media (max-width: 50rem) {
  .application-sidebar { display: none; }
  .application-header { padding: .75rem; }
  .application-header-main { gap: .5rem; }
  .application-identity-group { flex: 1 1 calc(100% - 7rem); }
  .tenant-label { flex: 1 1 10rem; }
  .tenant-select { inline-size: 7.5rem; }
  .application-tools { gap: 0; }
  .application-header .starter-icon-action.mobile-menu { display: inline-flex; }
  .application-brand span { font-size: 1rem; }
}
</style>
