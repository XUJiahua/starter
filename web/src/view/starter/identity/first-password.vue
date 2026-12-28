<template>
  <StarterEntry class="identity-first-password" :title="t('identity.first.title')" :description="t('identity.first.hint')">
    <form @submit.prevent="submit">
      <label class="starter-control-label">{{ t('identity.first.current') }}<PasswordField v-model="currentPassword" :label="t('identity.first.current')" autocomplete="current-password" required /></label>
      <label class="starter-control-label">{{ t('identity.account.newPassword') }}<PasswordField v-model="newPassword" :label="t('identity.account.newPassword')" required rules /></label>
      <label class="starter-control-label">{{ t('identity.first.confirm') }}<PasswordField v-model="confirmation" :label="t('identity.first.confirm')" required /></label>
      <p v-if="error" role="alert">{{ error }}</p>
      <el-button native-type="submit" type="primary" :loading="busy" :disabled="unknown">{{ t('identity.account.changeSubmit') }}</el-button>
      <el-button :disabled="busy" @click="logout">{{ t('identity.first.logout') }}</el-button>
    </form>
  </StarterEntry>
</template>
<script setup>
import StarterEntry from '@/components/starter/StarterEntry.vue'
import { ref, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import request from '@/api/starter/client'
import { endStarterSession } from '@/api/starter/auth'
import { session } from '@/starter/session'
import { t } from '@/starter/locale'
import { finishPasswordChange, identityErrorText, passwordValid } from '@/starter/identity'
import { isUnknownMutation } from '@/starter/errors'
import { clearContext } from '@/starter/context'
import PasswordField from '@/components/starter/identity/PasswordField.vue'
const currentPassword = ref(''), newPassword = ref(''), confirmation = ref(''), error = ref(''), busy = ref(false), unknown = ref(false), router = useRouter()
function clear() { currentPassword.value = ''; newPassword.value = ''; confirmation.value = '' }
async function returnToLogin() {
  clear()
  clearContext()
  await router.replace('/login')
}
async function logout() {
  if (busy.value) return
  busy.value = true
  try { await session.authenticate(endStarterSession); await returnToLogin() }
  catch (err) {
    if (err.code === 'account_changed') return returnToLogin()
    error.value = t('identity.first.logoutUnknown')
    session.retryAuthentication()
  } finally { busy.value = false }
}
async function submit() {
  if (busy.value || unknown.value) return
  if (newPassword.value !== confirmation.value) { error.value = t('identity.first.mismatch'); return }
  if (!passwordValid(newPassword.value)) { error.value = t('identity.error.password_policy'); return }
  busy.value = true; error.value = ''
  try {
    await request({ url: '/starter/auth/change-password', method: 'post', publicRequest: true, sessionOnly: true, accountMatch: session.loginCondition(), data: { currentPassword: currentPassword.value, newPassword: newPassword.value } })
    clear()
    await finishPasswordChange(router)
  }
  catch (err) {
    if (err.code === 'account_changed') return returnToLogin()
    unknown.value = isUnknownMutation(err)
    error.value = unknown.value ? t('identity.first.changeUnknown') : identityErrorText(err)
  }
  finally { busy.value = false }
}
onUnmounted(clear)
</script>
<style scoped>
form { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--starter-space-md); }
[role=alert] { color: var(--starter-danger); }
</style>
