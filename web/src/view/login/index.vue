<template>
  <StarterViewport><div id="userLayout" class="starter-application starter-login">
    <header class="starter-login-header">
      <div class="starter-login-brand"><ApplicationBrand /></div>
      <ToolsDisclosure :label="t('shell.tools')"><div class="starter-login-tools"><LanguagePicker /><IconAction :icon="appStore.isDark ? Sunny : Moon" :label="appStore.isDark ? t('shell.light') : t('shell.dark')" @click="appStore.toggleTheme(!appStore.isDark)" /><AboutLicense /></div></ToolsDisclosure>
    </header>
    <main class="starter-login-main"><section class="starter-login-panel">
      <h1>{{ t('common.signIn') }}</h1><p v-if="applicationSubtitle" class="starter-login-description">{{ applicationSubtitle }}</p>
            <p v-if="epochs.accountChanged" role="alert" class="mb-6">{{ t('login.accountChanged') }}</p>
            <div v-if="epochs.status === 'auth-unknown' || recoveryBusy" role="alert" class="mb-6">
              <p id="login-auth-recovery-hint" class="mb-3">{{ t('login.recovery') }}</p>
              <el-button native-type="button" :loading="recoveryBusy" :disabled="recoveryBusy" aria-describedby="login-auth-recovery-hint" @click="retryEndSession">{{ t('login.endSession') }}</el-button>
            </div>
            <p v-if="recoveryMessage" role="status" class="mb-6">{{ recoveryMessage }}</p>
            <p v-if="logoutMessage" role="status" class="mb-6">{{ logoutMessage }}</p>
            <el-form
              v-if="allowLocal" ref="loginForm"
              label-position="top"
              :model="loginFormData"
              :rules="rules"
              :validate-on-rule-change="false"
              @keyup.enter="submitForm"
            >
              <el-form-item prop="username" :label="t('login.username')" class="mb-6">
                <el-input class="starter-control"
                  v-model="loginFormData.username"
                  autocomplete="username" autocapitalize="none" autocorrect="off" :spellcheck="false"
                  size="large"
                  :placeholder="t('login.usernameHint')"
                  suffix-icon="user"
                />
              </el-form-item>
              <el-form-item prop="password" :label="t('login.password')" class="mb-6">
                <el-input class="starter-control"
                  v-model="loginFormData.password"
                  autocomplete="current-password"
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
                <div class="flex w-full justify-between">
                  <el-input
                    v-model="loginFormData.captcha"
                    :placeholder="t('login.captcha')"
                    size="large"
                    class="starter-control flex-1 mr-5"
                  />
                  <div class="w-1/3 h-11 bg-[#c3d4f2] rounded">
                    <img
                      v-if="picPath"
                      class="w-full h-full"
                      :src="picPath"
                      :alt="t('login.captcha')"
                      @click="loginVerify()"
                    />
                  </div>
                </div>
              </el-form-item>
              <el-form-item class="mb-6">
                <!-- One message for the whole attempt, next to the action that produced it. -->
                <p v-if="loginError" id="login-error" role="alert" class="starter-login-error">{{ loginError }}</p>
                <el-button
                  class="shadow shadow-active h-11 w-full"
                  type="primary"
                  size="large"
                  :disabled="loginLocked"
                  @click="submitForm"
                  >{{ t('login.submit') }}</el-button
                >
              </el-form-item>

            </el-form>
            <div v-if="starterProviders.length" class="flex flex-col gap-3 mb-4">
              <el-divider>{{ t('login.sso') }}</el-divider>
              <el-button v-for="provider in starterProviders" :key="provider.id" :disabled="loginLocked" @click="startSSO(provider)">
                {{ t('login.provider', { provider: provider.name }) }}
              </el-button>
            </div>
    </section></main>
  </div></StarterViewport>
</template>
<script setup>
import { locale, t } from '@/starter/locale'
import { applicationSubtitle } from '@/starter/branding'
import ApplicationBrand from '@/components/starter/ApplicationBrand.vue'
import { errorText } from '@/starter/page'
import ToolsDisclosure from '@/components/starter/ToolsDisclosure.vue'
import LanguagePicker from '@/components/starter/LanguagePicker.vue'
import StarterViewport from '@/components/starter/StarterViewport.vue'
  import request from '@/api/starter/client'
  import { epochs, session } from '@/starter/session'
  import { clearContext } from '@/starter/context'
  const captcha = () => request({ url: '/base/captcha', method: 'post', publicRequest: true, sessionOnly: true })
  import AboutLicense from '@/components/starter/AboutLicense.vue'
  import IconAction from '@/components/starter/IconAction.vue'
  import { Sunny, Moon } from '@element-plus/icons-vue'
  import { useAppStore } from '@/pinia'
  const appStore = useAppStore()
  import { computed, reactive, ref, onMounted, watch } from 'vue'
  import { getStarterProviders, passwordLogin, endStarterSession } from '@/api/starter/auth'
  import { useRouter } from 'vue-router'

  defineOptions({
    name: 'Login'
  })

  const router = useRouter()
  const starterProviders = ref([])
  const allowLocal = ref(false)
  const recoveryBusy = ref(false)
  const recoveryMessage = ref('')
  const logoutMessage = computed(() => router.currentRoute.value.query.loggedOut === '1' ? t('login.unifiedLoggedOut') : router.currentRoute.value.query.logout === 'failed' ? t('login.unifiedLogoutFailed') : '')
  const loginLocked = computed(() => recoveryBusy.value || ['auth-unknown', 'redirecting'].includes(epochs.status))
  const retryEndSession = async () => {
    if (recoveryBusy.value || epochs.status !== 'auth-unknown') return
    recoveryBusy.value = true
    recoveryMessage.value = ''
    try {
      await session.recoverLogout(endStarterSession)
      clearContext()
      recoveryMessage.value = t('login.recovered')
    } catch (err) { loginError.value = err.response?.status === 401 ? credentialsMessage() : errorText(err) }
    finally { recoveryBusy.value = false }
  }
  onMounted(async () => {
    try { const result = await getStarterProviders(); starterProviders.value = result.data.providers || []; allowLocal.value = result.data.allowLocalPasswordLogin === true }
    catch { starterProviders.value = [] }
  })
  const startSSO = async (provider) => {
    if (loginLocked.value) return
    recoveryMessage.value = ''
    try {
      await session.authenticate(async ({ logoutConfirmed }) => { await endStarterSession(); logoutConfirmed(); return { external: true } })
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
  const loginVerify = async () => {
    const current = ++captchaSeq
    try {
    const ele = await captcha()
    if (current !== captchaSeq) return
    captchaRequiredLength.value = Number(ele.data?.captchaLength) || 0
    picPath.value = ele.data?.picPath
    loginFormData.captchaId = ele.data?.captchaId
    loginFormData.openCaptcha = ele.data?.openCaptcha
    } catch (err) { if (!err.stale && current === captchaSeq) loginError.value = errorText(err) }
  }
  loginVerify()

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
.starter-login { min-block-size: 100%; }
.starter-login-header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .75rem; padding: 1rem 1.5rem; border-block-end: 1px solid var(--starter-border); background: var(--starter-surface); }
.starter-login-brand, .starter-login-tools { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; max-inline-size: 100%; }
.starter-login-brand { font-weight: 700; font-size: 1.125rem; min-inline-size: 0; }
.starter-login-main { display: grid; justify-items: center; padding: clamp(1rem, 5vw, 4rem) .75rem; }
.starter-login-panel { inline-size: min(100%, 28rem); box-sizing: border-box; padding: clamp(1rem, 4vw, 2rem); border: 1px solid var(--starter-border); border-radius: var(--starter-radius); background: var(--starter-surface); }
h1 { font-size: 1.75rem; font-weight: 700; margin-block: 0 .5rem; }
.starter-login-description { color: var(--starter-muted); margin-block-end: 1.5rem; }
.starter-login-error { flex-basis: 100%; margin: 0 0 .75rem; padding: .5rem .75rem; border-inline-start: .25rem solid var(--starter-danger); background: var(--starter-surface); color: var(--starter-danger); line-height: 1.5; }
</style>
