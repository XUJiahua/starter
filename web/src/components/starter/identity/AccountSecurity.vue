<template>
  <Feedback v-if="notice" kind="success" :message="notice" />
  <p v-if="error && !opened" role="alert" class="security-error">{{ unknown ? t(unknownMessage) : error }}</p>

  <AccountRow v-if="me.authenticationMode !== 'oidc'" :label="t('identity.common.localPassword')">
    <span v-if="me.username" class="security-set"><el-icon aria-hidden="true"><CircleCheck /></el-icon>{{ t('identity.common.set') }}</span>
    <span v-else>{{ t('identity.common.notSet') }}</span>
    <template v-if="canChangePassword" #actions>
      <el-button type="primary" :disabled="busy" @click="openForm('password')">{{ t('identity.account.changePassword') }}</el-button>
    </template>
  </AccountRow>

  <AccountRow
    :label="t('identity.account.external')" :description="t('identity.account.loginsSummary')"
    :more="t(me.identities.length ? 'identity.account.linkedProfiles' : 'identity.account.linking')"
  >
    <span v-if="me.identities.length">{{ me.identities.map(item => providerName(item.providerId)).join(t('identity.common.listSeparator')) }}</span>
    <span v-else>{{ t('identity.account.noIdentities') }}</span>
    <p v-if="providerError" class="security-error" role="alert">{{ providerError }}</p>
    <p v-else-if="canLink && !providers.length && !loadingProviders && !busy" class="login-hint">{{ t('identity.account.noProviders') }}</p>
    <template v-if="canLink && providers.length" #actions>
      <el-button :disabled="busy" @click="openForm('link')">{{ t('identity.account.addExternal') }}</el-button>
    </template>
    <template v-else-if="providerError" #actions>
      <el-button :disabled="loadingProviders" @click="loadProviders">{{ t('common.retry') }}</el-button>
    </template>
    <template #detail>
      <p v-if="me.identities.length">{{ t('identity.account.loginsDetail') }}</p>
      <ul v-if="me.identities.length" class="linked-profiles">
        <li v-for="item in me.identities" :key="item.id">
          <strong>{{ providerName(item.providerId) }}</strong>
          <StatusBadge :label="t('identity.common.linked')" tone="success" />
          <dl>
            <dt>Issuer</dt><dd><code>{{ item.issuer }}</code></dd>
            <dt>{{ t('identity.common.sourceName') }}</dt><dd>{{ item.displayName || t('identity.common.notProvided') }}</dd>
            <dt>{{ t('identity.common.sourceEmail') }}</dt>
            <dd>{{ item.email || t('identity.common.notProvided') }} <StatusBadge v-if="item.email && item.emailVerified !== true" :label="t('identity.common.unverified')" tone="warning" /></dd>
            <dt>{{ t('identity.common.snapshotAt') }}</dt><dd><RecordTime :value="item.profileSeenAt" /></dd>
          </dl>
        </li>
      </ul>
    </template>
  </AccountRow>

  <AccountRow :label="t('identity.account.session')" :wide="!!me.externalSession">
    {{ t('identity.account.signOutSummary') }}
    <template v-if="me.externalSession">
      <p class="login-hint">
        {{ t(me.externalSession.checkMode === 'introspection' ? 'identity.account.sessionIntrospection' : 'identity.account.sessionRefresh') }}
        <RecordTime :value="me.externalSession.expiresAt" class="session-time" />
      </p>
      <p class="login-hint">{{ t(me.externalSession.unifiedLogoutAvailable ? 'identity.account.signOutDetail' : 'identity.account.unifiedNo') }}</p>
    </template>
    <template #actions>
      <button type="button" class="security-logout" :disabled="authBusy || working" @click="openForm('logout')">
        {{ t('shell.logout') }}<el-icon aria-hidden="true"><SwitchButton /></el-icon>
      </button>
      <button v-if="me.externalSession?.unifiedLogoutAvailable" type="button" class="security-logout" :disabled="authBusy || working" @click="openForm('unified')">
        {{ t('shell.unifiedLogout') }}
      </button>
    </template>
  </AccountRow>

  <el-dialog
    :model-value="opened" class="starter-application" width="min(30rem, calc(100vw - 1.5rem))" align-center
    :title="t(titles[action])"
    :close-on-click-modal="false" :close-on-press-escape="!working" :show-close="!working"
    destroy-on-close @close="closeForm" @opened="focusInput"
  >
    <form :key="formId" ref="form" class="security-form" @submit.prevent="submit">
      <p v-if="leaving">{{ t(action === 'unified' ? 'identity.account.signOutDetail' : 'identity.account.signOutConfirm') }}</p>
      <template v-else-if="action === 'password'">
        <p>{{ t('identity.account.changeHint') }}</p>
        <label class="starter-control-label">{{ t('identity.account.currentPassword') }}
          <PasswordField v-model="currentPassword" :label="t('identity.account.currentPassword')" required autocomplete="current-password" />
        </label>
        <label class="starter-control-label">{{ t('identity.account.newPassword') }}
          <PasswordField v-model="newPassword" :label="t('identity.account.newPassword')" required rules />
        </label>
      </template>
      <template v-else>
        <p>{{ t('identity.account.addExternalSummary') }} {{ t('identity.account.addExternalDetail') }}</p>
        <label class="starter-control-label">{{ t('identity.account.provider') }}
          <select v-model="providerId" class="starter-native-field" required>
            <option value="" disabled>{{ t('identity.common.choose') }}</option>
            <option v-for="provider in providers" :key="provider.id" :value="provider.id">{{ provider.name }}</option>
          </select>
        </label>
        <label class="starter-control-label">{{ t('identity.account.localPassword') }}
          <PasswordField v-model="currentPassword" :label="t('identity.account.localPassword')" required autocomplete="current-password" />
        </label>
      </template>
      <p v-if="error && !leaving" role="alert" class="security-error">{{ error }}</p>
      <div class="security-buttons">
        <el-button :disabled="working" @click="closeForm">{{ t('common.cancel') }}</el-button>
        <el-button v-if="leaving" type="danger" plain :disabled="authBusy" @click="signOut">
          {{ t(action === 'unified' ? 'identity.account.confirmUnified' : 'identity.account.confirmLogout') }}
        </el-button>
        <el-button v-else type="primary" native-type="submit" :loading="working" :disabled="busy">{{ t(action === 'password' ? 'identity.account.changeSubmit' : 'identity.account.addExternal') }}</el-button>
      </div>
    </form>
  </el-dialog>
</template>

<script setup>
import { ref, computed, inject, onMounted, onUnmounted, watch } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { CircleCheck, SwitchButton } from '@element-plus/icons-vue'
import Feedback from '../Feedback.vue'
import StatusBadge from '../StatusBadge.vue'
import RecordTime from '../RecordTime.vue'
import PasswordField from './PasswordField.vue'
import AccountRow from './AccountRow.vue'
import { t } from '@/starter/locale'
import { finishPasswordChange, identityAPI, useIdentityTask, refreshIdentity, passwordValid } from '@/starter/identity'
import { getStarterProviders } from '@/api/starter/auth'
import { session } from '@/starter/session'
import { application } from '@/starter/context'
import { useModalPause } from '@/starter/presentation'

const props = defineProps({ me: { type: Object, required: true } })
const { busy: authBusy, logout, unifiedLogout } = inject('sessionActions')
const { error, busy, working, unknown, notice, run } = useIdentityTask()
const { error: providerError, working: loadingProviders, run: readProviders } = useIdentityTask()
const router = useRouter(), route = useRoute()
const providers = ref([]), providerId = ref(''), form = ref(), formId = ref(0)
const currentPassword = ref(''), newPassword = ref(''), opened = ref(false)
const titles = { password: 'identity.account.changePassword', link: 'identity.account.addExternal', logout: 'shell.logout', unified: 'shell.unifiedLogout' }
const action = ref('password')
const leaving = computed(() => action.value === 'logout' || action.value === 'unified')
const unknownMessage = ref('identity.account.linkUnknown')
let stamp
useModalPause(opened)
const canChangePassword = computed(() => props.me.username && props.me.authentication === 'local' && props.me.authenticationMode !== 'oidc')
const canLink = computed(() => props.me.authentication === 'local' && props.me.authenticationMode === 'mixed')
const providerName = id => providers.value.find(provider => provider.id === id)?.name || t('identity.common.externalProvider')
const loadProviders = () => readProviders(async () => { providers.value = (await getStarterProviders()).data.providers })

function openForm(next) {
  if (opened.value || working.value || authBusy.value) return
  action.value = next
  if (!leaving.value && unknown.value) return
  if (!leaving.value) unknownMessage.value = next === 'password' ? 'identity.account.passwordUnknown' : 'identity.account.linkUnknown'
  stamp = session.capture()
  // Reopening during the leave animation must also reset each visibility toggle.
  formId.value++
  opened.value = true
}

function focusInput() {
  // Leave a control alone if the user has already tabbed during the animation.
  if (opened.value && form.value?.closest('.el-dialog') === document.activeElement) {
    form.value.querySelector(leaving.value ? 'button' : 'select, input')?.focus()
  }
}

// Focus can return to the trigger before the leave transition finishes.
// Commit the close now, so an immediate Enter can start a fresh form.
function closeForm() {
  opened.value = false
  clear()
}

function clear() {
  currentPassword.value = ''
  newPassword.value = ''
  providerId.value = ''
  if (!unknown.value) error.value = ''
}

// A failed connection also makes the page inert until permissions recover.
// Clear credentials and dismiss the overlay without requiring another click.
watch([unknown, () => application.status], ([locked, status]) => {
  if (opened.value && (locked || status === 'unavailable')) closeForm()
})

async function changePassword() {
  if (!canChangePassword.value) return
  if (!passwordValid(newPassword.value)) { error.value = t('identity.error.password_policy'); return }
  await identityAPI('/auth/change-password', 'post', { currentPassword: currentPassword.value, newPassword: newPassword.value })
  clear()
  await finishPasswordChange(router)
}

async function link() {
  if (!canLink.value || !providers.value.some(provider => provider.id === providerId.value)) return
  const result = await identityAPI('/account/external-login', 'post', { providerId: providerId.value, password: currentPassword.value })
  clear()
  window.location.assign(result.data.authorizationUrl)
}

function submit() {
  if (opened.value && !leaving.value && session.current(stamp)) return run(action.value === 'password' ? changePassword : link)
}

function signOut() {
  if (!opened.value || !leaving.value || authBusy.value || !session.current(stamp)) return
  closeForm()
  return action.value === 'unified' ? unifiedLogout() : logout()
}

onMounted(async () => {
  const accountId = props.me.account.id
  if (canLink.value || props.me.identities.length) loadProviders()
  const state = window.history.state
  if (route.query.link !== 'ready') {
    const result = state?.linkResult
    if (result?.accountId !== accountId) return
    if (result.linked && props.me.identities.length) notice.value = t('identity.account.noticeLinked')
    else if (result.linked) error.value = t('identity.account.linkReload')
    else {
      unknown.value = result.unknown
      error.value = result.error || t('identity.account.linkUnknown')
    }
    return
  }
  // Mark this history entry before the request. A reload or permission change
  // can remount this component even before the identity read has completed.
  if (state?.linkAttempted || !canLink.value) {
    unknown.value = true
    error.value = t('identity.account.linkUnknown')
    return
  }
  window.history.replaceState({ ...state, linkAttempted: true }, '')
  const stamp = session.capture(), callback = router.currentRoute.value
  let linked = false
  await run(async () => {
    await identityAPI('/account/external-login/complete', 'post', {})
    linked = true
    await refreshIdentity()
  })
  if (!session.sameSession(stamp) || router.currentRoute.value !== callback) return
  // A permission change can dispose the task and discard a late response.
  // Without an explicit success or refusal the replacement view stays locked.
  const unconfirmed = !linked && (unknown.value || !error.value)
  await router.replace({
    path: '/starter/account',
    query: { tenant: application.tenant || undefined },
    state: { linkAttempted: false, linkResult: { accountId, linked, unknown: unconfirmed, error: error.value } }
  })
})
onUnmounted(clear)
</script>

<style scoped lang="scss">
.security-set, .security-logout { display: inline-flex; gap: var(--starter-space); align-items: center; }
.security-set { color: var(--starter-success); }
.security-error, .security-logout { color: var(--starter-danger); }
.security-logout {
  min-block-size: max(44px, var(--starter-control-height)); font: inherit;
  cursor: pointer; border: 0; background: none; padding: 0;
}
.security-logout:hover { text-decoration: underline; }
.security-logout:disabled { color: var(--starter-muted); }
.login-hint { font-size: var(--starter-font-small); margin: var(--starter-space-xs) 0 0; }
.session-time { display: inline; }
.linked-profiles {
  padding: 0; margin: 0; list-style: none;
  li { margin-block-start: var(--starter-space-md); }
  strong { color: var(--starter-text); margin-inline-end: var(--starter-space); }
  dl { display: grid; grid-template-columns: 25% minmax(0, 1fr); gap: var(--starter-space) var(--starter-space-md); margin: var(--starter-space) 0; }
  dd { margin: 0; color: var(--starter-text); }
}
@container (max-width: 30rem) {
  .linked-profiles dl { grid-template-columns: minmax(0, 1fr); gap: var(--starter-space-xs); }
  .linked-profiles dd { margin-block-end: var(--starter-space); }
}
.security-form {
  display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--starter-space-md); line-height: 1.6;
  p { margin: 0; }
}
.security-buttons { display: flex; align-items: center; flex-wrap: wrap; justify-content: end; gap: var(--starter-space); }
</style>
