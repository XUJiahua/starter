<template><PageContainer :title="t('identity.account.title')" :description="t('identity.account.description')">
  <p v-if="error" role="alert" class="identity-alert">{{ error }}</p>
  <Feedback v-if="notice" kind="success" :message="notice" />
  <template v-if="me">
    <header class="identity-hero"><h2>{{ me.account.displayName || t('identity.common.noDisplayName') }}</h2><div class="identity-badges"><StatusBadge :label="t(me.authentication === 'oidc' ? 'identity.account.viaExternal' : 'identity.account.viaLocal')" tone="info" /><StatusBadge v-if="!(me.tenantRoles || []).length && !(me.platformRoles || []).length" :label="t('identity.account.noSpace')" tone="warning" /></div></header>
    <div class="identity-layout">
      <IdentitySection :title="t('identity.accounts.basic')" :description="t('identity.account.basicSummary')">
        <dl class="identity-fields"><dt>{{ t('identity.common.displayName') }}</dt><dd>{{ me.account.displayName || t('identity.common.notProvided') }}</dd><dt>{{ t('identity.common.email') }}</dt><dd>{{ me.account.email || t('identity.common.notProvided') }} <StatusBadge v-if="me.account.email && me.account.emailUnverified" :label="t('identity.common.unverified')" tone="warning" /></dd><dt>{{ t('identity.common.username') }}</dt><dd>{{ me.username || t('identity.common.noLocalLogin') }}</dd><dt>{{ t('identity.account.profileSource') }}</dt><dd>{{ t(me.identities.length ? 'identity.account.sourceExternal' : 'identity.account.sourceLocal') }}</dd><dt>{{ t('identity.common.accountId') }}</dt><dd><EntityId :value="me.account.id" /></dd></dl>
      </IdentitySection>

      <IdentitySection :title="t('identity.account.logins')" :description="t('identity.account.loginsSummary')">
        <template #detail><p>{{ t('identity.account.loginsDetail') }}</p><p v-if="me.externalSession">{{ t(me.externalSession.checkMode === 'introspection' ? 'identity.account.sessionIntrospection' : 'identity.account.sessionRefresh') }} <RecordTime class="identity-inline-time" :value="me.externalSession.expiresAt" /></p><p v-if="me.externalSession">{{ t(me.externalSession.unifiedLogoutAvailable ? 'identity.account.unifiedYes' : 'identity.account.unifiedNo') }}</p></template>
        <ul class="identity-list">
          <li v-if="me.authenticationMode !== 'oidc'"><div class="identity-row"><strong>{{ t('identity.common.localPassword') }}</strong><StatusBadge :label="t(me.username ? 'identity.common.set' : 'identity.common.notSet')" :tone="me.username ? 'success' : 'neutral'" /></div></li>
          <li v-for="item in me.identities" :key="item.id"><div class="identity-row"><strong>{{ providerName(item.providerId) }}</strong><StatusBadge :label="t('identity.common.linked')" tone="success" /></div><dl class="identity-fields"><dt>Issuer</dt><dd class="identity-mono">{{ item.issuer }}</dd><dt>{{ t('identity.common.sourceName') }}</dt><dd>{{ item.displayName || t('identity.common.notProvided') }}</dd><dt>{{ t('identity.common.sourceEmail') }}</dt><dd>{{ item.email || t('identity.common.notProvided') }} <StatusBadge v-if="item.email && item.emailVerified !== true" :label="t('identity.common.unverified')" tone="warning" /></dd><dt>{{ t('identity.common.snapshotAt') }}</dt><dd><RecordTime :value="item.profileSeenAt" /></dd></dl></li>
        </ul>
        <p v-if="!me.identities.length" class="identity-hint">{{ t('identity.account.noIdentities') }}</p>
      </IdentitySection>

      <IdentitySection :title="t('identity.accounts.tenants')" :description="t('identity.account.tenantsSummary')">
        <ul v-if="(me.tenantRoles || []).length" class="identity-list"><li v-for="item in me.tenantRoles" :key="item.tenantId"><div class="identity-row"><strong>{{ item.displayName }}</strong><div class="identity-badges"><StatusBadge v-if="!item.memberEnabled" :label="t('identity.accounts.memberDisabled')" tone="danger" /><StatusBadge v-if="!item.tenantEnabled" :label="t('identity.accounts.tenantDisabled')" tone="danger" /><StatusBadge v-if="item.platformAppointed" :label="t('identity.accounts.appointed')" /></div></div><p class="identity-hint">{{ item.roleNames?.length ? t('identity.account.roles', { names: item.roleNames.join(t('identity.common.listSeparator')) }) : t('identity.account.noRoles') }}</p></li></ul>
        <p v-else class="identity-hint">{{ t('identity.account.notMember') }}</p>
        <p v-if="(me.platformRoles || []).length" class="identity-hint">{{ t('identity.account.platformRoles', { names: me.platformRoles.map(platformRoleLabel).join(t('identity.common.listSeparator')) }) }}</p>
      </IdentitySection>

      <IdentitySection :title="t('identity.accounts.security')">
        <div class="identity-actions-grid">
          <form v-if="canChangePassword" class="identity-form" @submit.prevent="changePassword"><h3>{{ t('identity.account.changePassword') }}</h3><p class="identity-hint">{{ t('identity.account.changeHint') }}</p><label class="starter-control-label">{{ t('identity.account.currentPassword') }}<PasswordField v-model="currentPassword" :label="t('identity.account.currentPassword')" required autocomplete="current-password" /></label><label class="starter-control-label">{{ t('identity.account.newPassword') }}<PasswordField v-model="newPassword" :label="t('identity.account.newPassword')" required rules /></label><div class="identity-buttons"><el-button native-type="submit" type="primary" :loading="busy">{{ t('identity.account.changeSubmit') }}</el-button></div></form>
          <form v-if="canLink" class="identity-form" @submit.prevent="link"><h3>{{ t('identity.account.addExternal') }}</h3><p class="identity-hint">{{ t('identity.account.addExternalSummary') }}</p><label class="starter-control-label" :for="providerSelectId">{{ t('identity.account.provider') }}</label><select :id="providerSelectId" v-model="providerId" class="starter-native-field" required><option value="" disabled>{{ t('identity.common.choose') }}</option><option v-for="provider in providers" :key="provider.id" :value="provider.id">{{ provider.name }}</option></select><label class="starter-control-label">{{ t('identity.account.localPassword') }}<PasswordField v-model="linkPassword" :label="t('identity.account.localPassword')" required autocomplete="current-password" /></label><div class="identity-buttons"><el-button native-type="submit" :loading="busy" :disabled="!providers.length">{{ t('identity.account.addExternal') }}</el-button></div><p v-if="!providers.length" class="identity-hint">{{ t('identity.account.noProviders') }}</p><details class="identity-more"><summary>{{ t('identity.common.learnMore') }}</summary><p class="identity-hint">{{ t('identity.account.addExternalDetail') }}</p></details></form>
          <div class="identity-form"><h3>{{ t('identity.account.signOut') }}</h3><p class="identity-hint">{{ t('identity.account.signOutSummary') }}</p><details class="identity-more"><summary>{{ t('identity.common.learnMore') }}</summary><p class="identity-hint">{{ t('identity.account.signOutDetail') }}</p></details></div>
        </div>
      </IdentitySection>
    </div>
  </template>
</PageContainer></template>
<script setup>
import { ref, computed, onMounted, onUnmounted, useId } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import PageContainer from '@/components/starter/PageContainer.vue'
import Feedback from '@/components/starter/Feedback.vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import EntityId from '@/components/starter/EntityId.vue'
import RecordTime from '@/components/starter/RecordTime.vue'
import PasswordField from '@/components/starter/identity/PasswordField.vue'
import IdentitySection from '@/components/starter/identity/IdentitySection.vue'
import { t } from '@/starter/locale'
import { identityAPI, useIdentityTask, refreshIdentity, passwordValid, platformRoleLabel } from '@/starter/identity'
import { getStarterProviders, endStarterSession } from '@/api/starter/auth'
import { session } from '@/starter/session'
import { application, clearContext } from '@/starter/context'
const me = computed(() => application.context), providers = ref([]), providerId = ref(''), linkPassword = ref(''), currentPassword = ref(''), newPassword = ref(''), router = useRouter(), route = useRoute(), providerSelectId = useId()
const { error, busy, notice, run } = useIdentityTask()
const canChangePassword = computed(() => me.value?.username && me.value.authentication === 'local' && me.value.authenticationMode !== 'oidc')
const canLink = computed(() => me.value?.authentication === 'local' && me.value.authenticationMode === 'mixed')
const providerName = id => providers.value.find(provider => provider.id === id)?.name || t('identity.common.externalProvider')
const link = () => run(async () => { const result = await identityAPI('/account/external-login', 'post', { providerId: providerId.value, password: linkPassword.value }); linkPassword.value = ''; window.location.assign(result.data.authorizationUrl) })
const changePassword = () => run(async () => {
  if (!passwordValid(newPassword.value)) { error.value = t('identity.error.password_policy'); return }
  await identityAPI('/auth/change-password', 'post', { currentPassword: currentPassword.value, newPassword: newPassword.value }); clear(); await session.authenticate(endStarterSession); clearContext(); await router.replace('/login?password=changed')
})
function clear() { linkPassword.value = ''; currentPassword.value = ''; newPassword.value = '' }
onMounted(() => run(async () => { if (window.history.state?.linkedAccountId === me.value.account.id && me.value.identities.length) notice.value = t('identity.account.noticeLinked'); const result = await getStarterProviders(); providers.value = result.data.providers; if (route.query.link === 'ready') { await identityAPI('/account/external-login/complete', 'post', {}); await refreshIdentity(); await router.replace({ path: '/starter/account', query: { tenant: application.tenant || undefined }, state: { linkedAccountId: me.value.account.id } }) } }))
onUnmounted(clear)
</script>
<style scoped>
.identity-alert { color: var(--starter-danger); }
.identity-hero { display: grid; gap: .5rem; margin-block-end: 1rem; }
.identity-hero h2 { margin: 0; font-size: 1.5rem; line-height: 1.35; font-weight: 650; overflow-wrap: anywhere; }
.identity-badges { display: flex; flex-wrap: wrap; gap: .5rem; }
.identity-layout { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 30rem), 1fr)); gap: 1rem; align-items: start; }
.identity-layout > .identity-section + .identity-section { margin-block-start: 0; }
.identity-layout > :last-child { grid-column: 1 / -1; }
.identity-row { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .5rem; }
.identity-mono { font-family: monospace; font-size: .875rem; }
.identity-inline-time { display: inline; }
.identity-actions-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr)); gap: 1.5rem; align-items: start; }
.identity-more summary { cursor: pointer; color: var(--starter-accent); font-size: .875rem; min-block-size: 24px; }
.identity-actions-grid h3 { margin: 0; font-size: .9375rem; font-weight: 650; }
</style>
