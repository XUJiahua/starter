<template><PageContainer title="我的账号" description="你在 Starter 中的身份、登录方式与所属空间。">
  <p v-if="error" role="alert" class="identity-alert">{{ error }}</p>
  <Feedback v-if="notice" kind="success" :message="notice" />
  <template v-if="me">
    <header class="identity-hero"><h2>{{ me.account.displayName || '未提供显示名' }}</h2><div class="identity-badges"><StatusBadge :label="me.authentication === 'oidc' ? '本次通过外部登录' : '本次通过本地密码登录'" tone="info" /><StatusBadge v-if="!(me.tenantRoles || []).length && !(me.platformRoles || []).length" label="尚未加入任何空间" tone="warning" /></div></header>
    <div class="identity-layout">
      <IdentitySection title="基本信息" description="显示名与邮箱只用于展示和查找，不作为身份或授权依据。">
        <dl class="identity-fields"><dt>显示名</dt><dd>{{ me.account.displayName || '未提供' }}</dd><dt>邮箱</dt><dd>{{ me.account.email || '未提供' }} <StatusBadge v-if="me.account.email && me.account.emailUnverified" label="未验证" tone="warning" /></dd><dt>本地用户名</dt><dd>{{ me.username || '无本地密码登录' }}</dd><dt>资料来源</dt><dd>{{ me.identities.length ? '最近一次外部登录的来源快照' : '本地资料（由平台管理员维护）' }}</dd><dt>账号 ID</dt><dd><EntityId :value="me.account.id" /></dd></dl>
      </IdentitySection>

      <IdentitySection title="登录方式与已关联外部身份" description="外部身份按 issuer 与 sub 精确识别；不会按邮箱或用户名自动合并账号。">
        <ul class="identity-list">
          <li v-if="me.authenticationMode !== 'oidc'"><div class="identity-row"><strong>本地密码</strong><StatusBadge :label="me.username ? '已设置' : '未设置'" :tone="me.username ? 'success' : 'neutral'" /></div></li>
          <li v-for="item in me.identities" :key="item.id"><div class="identity-row"><strong>{{ providerName(item.providerId) }}</strong><StatusBadge label="已关联" tone="success" /></div><dl class="identity-fields"><dt>Issuer</dt><dd class="identity-mono">{{ item.issuer }}</dd><dt>来源显示名</dt><dd>{{ item.displayName || '未提供' }}</dd><dt>来源邮箱</dt><dd>{{ item.email || '未提供' }} <StatusBadge v-if="item.email && item.emailVerified !== true" label="未验证" tone="warning" /></dd><dt>快照时间</dt><dd><RecordTime :value="item.profileSeenAt" /></dd></dl></li>
        </ul>
        <p v-if="!me.identities.length" class="identity-hint">尚未关联外部登录方式。</p>
        <p v-if="me.externalSession" class="identity-hint">本次外部会话{{ me.externalSession.checkMode === 'introspection' ? '每次请求向提供方核验' : '依赖短会话续期' }}，到期时间 <RecordTime class="identity-inline-time" :value="me.externalSession.expiresAt" />。<template v-if="me.externalSession.unifiedLogoutAvailable">右上角账号菜单提供“统一退出（退出身份提供方）”：它会在身份提供方原生页面结束该 Realm 的单点登录，其他应用按各自核验/到期失效，不提供反向退出。</template><template v-else>当前身份提供方未提供可用的统一退出端点，只能本地退出；本地退出不会结束身份提供方的全局登录。</template></p>
      </IdentitySection>

      <IdentitySection title="所属租户与角色" description="授权只来自租户成员资格与角色分配；平台角色不授予任何租户的业务访问。">
        <ul v-if="(me.tenantRoles || []).length" class="identity-list"><li v-for="item in me.tenantRoles" :key="item.tenantId"><div class="identity-row"><strong>{{ item.displayName }}</strong><div class="identity-badges"><StatusBadge v-if="!item.memberEnabled" label="成员已停用" tone="danger" /><StatusBadge v-if="!item.tenantEnabled" label="租户已停用" tone="danger" /><StatusBadge v-if="item.platformAppointed" label="由平台指派" /></div></div><p class="identity-hint">{{ item.roleNames?.length ? `角色：${item.roleNames.join('、')}` : '没有角色，暂无业务权限' }}</p></li></ul>
        <p v-else class="identity-hint">你还不是任何租户的成员。请把账号 ID 发给租户管理员，由其将你加入租户。</p>
        <p v-if="(me.platformRoles || []).length" class="identity-hint">平台角色：{{ me.platformRoles.join('、') }}</p>
      </IdentitySection>

      <IdentitySection title="安全操作">
        <div class="identity-actions-grid">
          <form v-if="canChangePassword" class="identity-form" @submit.prevent="changePassword"><h3>修改密码</h3><p class="identity-hint">新密码为 {{ passwordHint }}，不能与当前密码相同。修改后需要重新登录。</p><label class="starter-control-label">当前密码<PasswordField v-model="currentPassword" label="当前密码" required autocomplete="current-password" /></label><label class="starter-control-label">新密码<PasswordField v-model="newPassword" label="新密码" required /></label><div class="identity-buttons"><el-button native-type="submit" type="primary" :loading="busy">修改密码并重新登录</el-button></div></form>
          <form v-if="canLink" class="identity-form" @submit.prevent="link"><h3>添加外部登录</h3><p class="identity-hint">先重新验证本地密码，再前往所选提供方登录。关联后，你的显示名和邮箱将改为该外部登录提供的资料，租户成员列表中显示的名字也会随之变化。</p><label class="starter-control-label" :for="providerSelectId">身份提供方</label><select :id="providerSelectId" v-model="providerId" class="starter-native-field" required><option value="" disabled>请选择</option><option v-for="provider in providers" :key="provider.id" :value="provider.id">{{ provider.name }}</option></select><label class="starter-control-label">当前本地密码<PasswordField v-model="linkPassword" label="当前本地密码" required autocomplete="current-password" /></label><div class="identity-buttons"><el-button native-type="submit" :loading="busy" :disabled="!providers.length">添加外部登录</el-button></div><p v-if="!providers.length" class="identity-hint">当前没有启用的身份提供方。</p></form>
          <div class="identity-form"><h3>退出登录</h3><p class="identity-hint">本地退出只结束 Starter 当前会话，不会退出身份提供方的全局登录。统一退出会前往身份提供方原生页面结束该 Realm 的单点登录，且不会同步撤销其他应用的既有会话；请从右上角账号菜单选择。</p></div>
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
import { identityAPI, useIdentityTask, refreshIdentity, passwordBytes, passwordHint } from '@/starter/identity'
import { getStarterProviders, endStarterSession } from '@/api/starter/auth'
import { session } from '@/starter/session'
import { application, clearContext } from '@/starter/context'
const me = computed(() => application.context), providers = ref([]), providerId = ref(''), linkPassword = ref(''), currentPassword = ref(''), newPassword = ref(''), router = useRouter(), route = useRoute(), providerSelectId = useId()
const { error, busy, notice, run } = useIdentityTask()
const canChangePassword = computed(() => me.value?.username && me.value.authentication === 'local' && me.value.authenticationMode !== 'oidc')
const canLink = computed(() => me.value?.authentication === 'local' && me.value.authenticationMode === 'mixed')
const providerName = id => providers.value.find(provider => provider.id === id)?.name || '外部身份提供方'
const link = () => run(async () => { const result = await identityAPI('/account/external-login', 'post', { providerId: providerId.value, password: linkPassword.value }); linkPassword.value = ''; window.location.assign(result.data.authorizationUrl) })
const changePassword = () => run(async () => {
  if (passwordBytes(newPassword.value) < 12 || passwordBytes(newPassword.value) > 72) { error.value = `新密码须为 ${passwordHint}`; return }
  await identityAPI('/auth/change-password', 'post', { currentPassword: currentPassword.value, newPassword: newPassword.value }); clear(); await session.authenticate(endStarterSession); clearContext(); await router.replace('/login?password=changed')
})
function clear() { linkPassword.value = ''; currentPassword.value = ''; newPassword.value = '' }
onMounted(() => run(async () => { if (window.history.state?.linkedAccountId === me.value.account.id && me.value.identities.length) notice.value = '外部登录已关联，账号与授权保持不变'; const result = await getStarterProviders(); providers.value = result.data.providers; if (route.query.link === 'ready') { await identityAPI('/account/external-login/complete', 'post', {}); await refreshIdentity(); await router.replace({ path: '/starter/account', query: { tenant: application.tenant || undefined }, state: { linkedAccountId: me.value.account.id } }) } }))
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
.identity-actions-grid h3 { margin: 0; font-size: .9375rem; font-weight: 650; }
</style>
