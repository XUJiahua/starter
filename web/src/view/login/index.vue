<template>
  <StarterEntry id="userLayout" class="starter-login" :title="t('common.signIn')" :description="applicationSubtitle">
    <p v-if="epochs.accountChanged && !replacedSession" role="alert" class="starter-entry-notice">{{ t('login.accountChanged') }}</p>
    <div v-if="replacedSession" role="alert" class="starter-entry-notice">
      <p>{{ t(passwordChanged ? 'identity.account.passwordChangedElsewhere' : 'login.accountChanged') }}</p>
      <el-button native-type="button" @click="reload">{{ t('identity.common.refresh') }}</el-button>
    </div>
    <div v-else-if="epochs.status === 'auth-unknown' || recoveryBusy" role="alert" class="starter-entry-notice">
      <p id="login-auth-recovery-hint" class="mb-3">{{ t(passwordChanged ? 'identity.account.passwordChangedPending' : 'login.recovery') }}</p>
      <el-button native-type="button" :loading="recoveryBusy" :disabled="recoveryBusy" aria-describedby="login-auth-recovery-hint" @click="retryEndSession">{{ t('login.endSession') }}</el-button>
    </div>
    <p v-else-if="passwordChanged" role="status" class="starter-entry-notice">{{ t('identity.account.passwordChanged') }}</p>
    <p v-else-if="recoveryMessage" role="status" class="starter-entry-notice">{{ recoveryMessage }}</p>
    <p v-if="logoutMessage" role="status" class="starter-entry-notice">{{ logoutMessage }}</p>
    <p v-if="!replacedSession && loadingProviders" role="status">{{ t('shell.loading') }}</p>
    <div v-else-if="!replacedSession && !allowLocal && !starterProviders.length" class="starter-entry-notice">
      <p role="alert">{{ t('login.unavailable') }}</p>
      <el-button @click="loadProviders">{{ t('common.retry') }}</el-button>
    </div>
    <p v-if="!replacedSession && !allowLocal && loginError" role="alert" class="starter-login-error">{{ loginError }}</p>
    <el-form
      v-if="!replacedSession && allowLocal" ref="loginForm"
      label-position="top"
      :model="loginFormData"
      :rules="rules"
      :validate-on-rule-change="false"
      @submit.prevent="submitForm"
    >
      <el-form-item prop="username" :label="t('login.username')" class="mb-6">
        <el-input class="starter-control"
          v-model="loginFormData.username"
          autocomplete="username" autocapitalize="none" autocorrect="off" :spellcheck="false"
          size="large"
          :placeholder="t('login.usernameHint')"
          :prefix-icon="User"
        />
      </el-form-item>
      <el-form-item prop="password" :label="t('login.password')" class="mb-6">
        <el-input class="starter-control"
          v-model="loginFormData.password"
          autocomplete="current-password"
          :prefix-icon="Lock"
          show-password
          size="large"
          type="password"
          :placeholder="t('login.passwordHint')"
        />
      </el-form-item>
      <el-form-item
        v-if="loginFormData.openCaptcha"
        prop="captcha"
        class="mb-6"
      >
        <div class="starter-captcha">
          <el-input
            v-model="loginFormData.captcha"
            :placeholder="t('login.captcha')"
            size="large"
            class="starter-control"
          />
          <button type="button" :aria-label="t('login.refreshCaptcha')" @click="loginVerify">
            <img v-if="picPath" :src="picPath" :alt="t('login.captcha')">
            <span v-else>{{ t('common.retry') }}</span>
          </button>
        </div>
      </el-form-item>
      <el-form-item class="mb-6">
        <!-- One message for the whole attempt, next to the action that produced it. -->
        <p v-if="loginError || captchaError" id="login-error" role="alert" class="starter-login-error">{{ loginError || captchaError }}</p>
        <el-button v-if="captchaError && !loginFormData.openCaptcha" native-type="button" @click="loginVerify">{{ t('common.retry') }}</el-button>
        <el-button
          class="starter-login-submit"
          type="primary"
          size="large"
          :disabled="loginLocked"
          native-type="submit"
        >{{ t('login.submit') }}</el-button>
      </el-form-item>
    </el-form>
    <div v-if="!replacedSession && starterProviders.length" class="starter-login-providers">
      <el-divider>{{ t('login.sso') }}</el-divider>
      <el-button v-for="provider in starterProviders" :key="provider.id" :disabled="loginLocked" @click="startSSO(provider)">
        {{ t('login.provider', { provider: provider.name }) }}
      </el-button>
    </div>
  </StarterEntry>
</template>
<script setup>
  import { Lock, User } from '@element-plus/icons-vue'
  import { locale, t } from '@/starter/locale'
  import { applicationSubtitle } from '@/starter/branding'
  import { errorText } from '@/starter/page'
  import StarterEntry from '@/components/starter/StarterEntry.vue'
  import request from '@/api/starter/client'
  import { epochs, session } from '@/starter/session'
  import { clearContext } from '@/starter/context'
  import { computed, reactive, ref, onMounted, watch } from 'vue'
  import { getStarterProviders, passwordLogin, endStarterSession } from '@/api/starter/auth'
  import { useRouter } from 'vue-router'

  defineOptions({
    name: 'Login'
  })

  const router = useRouter()
  const captcha = () => request({ url: '/base/captcha', method: 'post', publicRequest: true, sessionOnly: true })
  const starterProviders = ref([])
  const allowLocal = ref(false)
  const recoveryBusy = ref(false)
  const recoveryMessage = ref('')
  const passwordChanged = window.history.state?.passwordChanged === true && router.currentRoute.value.query.password === 'changed'
  // Another tab can replace the session before first-password exit or cleanup.
  // Public login requests are blocked in that stale tab until a fresh document.
  const replacedSession = ref(!session.credentialsCurrent())
  const reload = () => window.location.reload()
  const logoutMessage = computed(() => router.currentRoute.value.query.loggedOut === '1' ? t('login.unifiedLoggedOut') : router.currentRoute.value.query.logout === 'failed' ? t('login.unifiedLogoutFailed') : '')
  const loginLocked = computed(() => replacedSession.value || recoveryBusy.value || ['auth-unknown', 'redirecting'].includes(epochs.status))
  const retryEndSession = async () => {
    if (recoveryBusy.value || epochs.status !== 'auth-unknown') return
    recoveryBusy.value = true
    recoveryMessage.value = ''
    loginError.value = ''
    try {
      await session.recoverLogout(endStarterSession)
      clearContext()
      recoveryMessage.value = t('login.recovered')
    } catch (err) {
      if (err.code === 'account_changed') replacedSession.value = true
      else loginError.value = err.response?.status === 401 ? credentialsMessage() : errorText(err)
    }
    finally { recoveryBusy.value = false }
  }
  const loadingProviders = ref(true)
  async function loadProviders() {
    loadingProviders.value = true
    try {
      const result = await getStarterProviders()
      starterProviders.value = result.data.providers || []
      allowLocal.value = result.data.allowLocalPasswordLogin === true
      if (allowLocal.value) loginVerify()
    }
    catch { starterProviders.value = []; allowLocal.value = false }
    finally { loadingProviders.value = false }
  }
  onMounted(() => { if (!replacedSession.value) loadProviders() })
  const startSSO = async (provider) => {
    if (loginLocked.value) return
    recoveryMessage.value = ''
    try {
      await session.authenticate(async signal => { await endStarterSession(signal); signal.logoutConfirmed(); return { external: true } })
      clearContext()
      window.location.assign(provider.loginUrl)
    }
    catch (err) { loginError.value = err.response?.status === 401 ? credentialsMessage() : errorText(err) }
  }
  const captchaRequiredLength = ref(6)
  const loginError = ref('')
  // Only mention the verification code when the form actually asks for one.
  const credentialsMessage = () => t(loginFormData.openCaptcha ? 'login.invalidCredentials' : 'login.invalidPassword2')
  // 验证函数
  const checkUsername = (rule, value, callback) => {
    if (value.length < 5) {
      return callback(new Error(t('login.invalidUsername')))
    } else {
      callback()
    }
  }
  const checkPassword = (rule, value, callback) => {
    if (value.length < 6) {
      return callback(new Error(t('login.invalidPassword')))
    } else {
      callback()
    }
  }
  const checkCaptcha = (rule, value, callback) => {
    if (!loginFormData.openCaptcha) {
      return callback()
    }
    const sanitizedValue = (value || '').replace(/\s+/g, '')
    if (!sanitizedValue) {
      return callback(new Error(t('login.captcha')))
    }
    if (!/^\d+$/.test(sanitizedValue)) {
      return callback(new Error(t('login.captchaDigits')))
    }
    if (sanitizedValue.length < captchaRequiredLength.value) {
      return callback(
        new Error(t('login.captchaLength', { length: captchaRequiredLength.value }))
      )
    }
    if (sanitizedValue !== value) {
      loginFormData.captcha = sanitizedValue
    }
    callback()
  }

  // Captcha replies belong to the current auth attempt and latest refresh only.
  let captchaSeq = 0
  const captchaError = ref('')
  const loginVerify = async () => {
    const current = ++captchaSeq
    captchaError.value = ''
    try {
      const ele = await captcha()
      if (current !== captchaSeq) return
      captchaRequiredLength.value = Number(ele.data?.captchaLength) || 0
      picPath.value = ele.data?.picPath
      loginFormData.captchaId = ele.data?.captchaId
      loginFormData.openCaptcha = ele.data?.openCaptcha
    } catch (err) {
      if (err.stale || current !== captchaSeq) return
      // Preparing a challenge does not submit credentials. Keep the safe
      // server reference when present and offer a local refresh otherwise.
      captchaError.value = err.response ? errorText(err) : t('login.verificationUnavailable')
    }
  }

  // 登录相关操作
  const loginForm = ref(null)
  const picPath = ref('')
  const loginFormData = reactive({
    username: '',
    password: '',
    captcha: '',
    captchaId: '',
    openCaptcha: false
  })
  const rules = reactive({
    username: [{ validator: checkUsername, trigger: 'blur' }],
    password: [{ validator: checkPassword, trigger: 'blur' }],
    captcha: [{ validator: checkCaptcha, trigger: 'blur' }]
  })

  watch(locale, () => {
    const invalid = loginForm.value?.fields?.filter(field => field.validateState === 'error').map(field => field.prop) || []
    if (invalid.length) loginForm.value.validateField(invalid).catch(() => {})
  })
  const login = async () => {
    try {
      const result = await passwordLogin(loginFormData)
      loginFormData.password = ''
      if (result.nextAction === 'changePassword') { clearContext(); await router.replace('/change-password'); return true }
      clearContext()
      const redirect = router.currentRoute.value.query.redirect
      await router.replace(typeof redirect === 'string' && (redirect === '/starter' || redirect.startsWith('/starter/') || redirect.startsWith('/starter?')) && router.resolve(redirect).name !== 'StarterNotFound' ? redirect : '/starter')
      return true
    } catch (err) { loginError.value = err.response?.status === 401 || (err.response?.status === 200 && err.response.data?.code === 7) ? credentialsMessage() : errorText(err); return false }
  }
  const submitForm = () => {
    if (loginLocked.value) return
    recoveryMessage.value = ''
    loginError.value = ''
    loginForm.value.validate(async (v) => {
      if (!v) {
        // 未通过前端静态验证
        // Field errors are already shown at each field; no extra global message.
        return false
      }

      // 通过验证，请求登陆
      const flag = await login()

      // 登陆失败，刷新验证码
      if (!flag) {
        await loginVerify()
        return false
      }

      // 登陆成功
      return true
    })
  }

</script>
<style scoped>
.starter-captcha { display: flex; align-items: center; gap: var(--starter-space-sm); inline-size: 100%; flex-wrap: wrap; }
.starter-captcha .starter-control { flex: 1 1 9rem; }
.starter-captcha button { border: 1px solid var(--starter-input-border); background: var(--starter-raised); border-radius: var(--starter-control-radius); overflow: hidden; cursor: pointer; }
.starter-captcha img { display: block; max-inline-size: 100%; }
.starter-login-submit { inline-size: 100%; min-block-size: var(--el-component-size-large); margin-block-start: var(--starter-space); }
.starter-login-providers { display: grid; gap: var(--starter-space-sm); }
.starter-entry-notice, .starter-login-error { flex-basis: 100%; margin-block-end: var(--starter-space-md); padding: var(--starter-space-sm); border-radius: var(--starter-control-radius); line-height: 1.5; background: var(--starter-raised); }
.starter-login-error, [role=alert] { color: var(--starter-danger); }
.el-form-item:last-child { margin-block-end: 0; }
</style>
