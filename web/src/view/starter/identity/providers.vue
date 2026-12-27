<template>
  <PageContainer :title="t('identity.providers.title')" :notice="notice">
    <template #actions><el-button @click="reload">{{ t('identity.common.refresh') }}</el-button><el-button type="primary" @click="open()">{{ t('identity.providers.add') }}</el-button></template>
    <p v-if="error && !opened" role="alert">{{ error }}</p>
    <IdentityTable
      :rows="rows"
      :busy="busy"
      :label="t('identity.providers.title')"
      :empty="t('identity.providers.empty')"
      :headings="{ name: t('identity.tenants.name'), issuer: 'Issuer', state: t('identity.common.status'), verification: t('identity.providers.sessionCheck'), renewal: t('identity.providers.renewal') }"
    >
      <template #name="{ row }">{{ row.name }}</template>
      <template #issuer="{ row }">{{ row.issuer }}</template>
      <template #state="{ row }">
        <StatusBadge :label="t(row.enabled ? 'identity.common.enabled' : 'identity.common.disabled')" :tone="row.enabled ? 'success' : 'danger'" />
      </template>
      <template #verification="{ row }">
        {{ t(row.sessionCheckMode === 'introspection' ? 'identity.providers.perRequest' : 'identity.providers.shortSession') }}
      </template>
      <template #renewal="{ row }">
        {{ row.sessionCheckMode === 'introspection' ? t('identity.providers.notApplicable') : renewalText(row) }}
      </template>
      <template #actions="{ row }"><el-button @click="open(row)">{{ t('common.edit') }}</el-button></template>
    </IdentityTable>
    <IdentityDrawer v-model="opened" :title="t('identity.providers.config')" size="min(720px, 100vw)" :close-on-click-modal="false" @closed="clearSecret">
      <form @submit.prevent="save(false)">
        <p>{{ t('identity.providers.summary') }}</p>
        <label class="starter-control-label">{{ t('identity.tenants.name') }}<input v-model="form.name" class="starter-native-field" required maxlength="100"></label>
        <label class="starter-control-label">Issuer<input v-model="connection.issuer" :class="['starter-native-field', { 'identity-readonly': selected }]" :readonly="!!selected" required maxlength="2000"><small v-if="selected">{{ t('identity.providers.issuerReadonly') }}</small></label>
        <label class="starter-control-label">Client ID<input v-model="connection.clientId" class="starter-native-field" required maxlength="200"></label>
        <label class="starter-control-label"><span class="identity-label-row">Client secret<span class="identity-secret-state" :data-set="!!selected?.secretConfigured">{{ t(selected?.secretConfigured ? 'identity.common.set' : 'identity.common.notSet') }}</span></span><PasswordField v-model="connection.clientSecret" :label="t(selected?.secretConfigured ? 'identity.providers.secretKeep' : 'identity.providers.secret')" :required="false" autocomplete="off" /><small>{{ t('identity.providers.secretHint') }}{{ selected?.secretConfigured ? ' ' + t('identity.providers.secretKeepHint') : '' }}</small></label>
        <label><input v-model="form.allowJit" type="checkbox">{{ t('identity.providers.allowJit') }}</label>
        <p class="identity-note">{{ t('identity.providers.jitHint') }}</p>
        <label class="starter-control-label">{{ t('identity.providers.nameClaim') }}<input v-model="form.displayNameClaim" class="starter-native-field" maxlength="100" :placeholder="t('identity.providers.claimPlaceholder', { claim: 'name' })"></label>
        <label class="starter-control-label">{{ t('identity.providers.emailClaim') }}<input v-model="form.emailClaim" class="starter-native-field" maxlength="100" :placeholder="t('identity.providers.claimPlaceholder', { claim: 'email' })"></label>
        <label class="starter-control-label">{{ t('identity.providers.verifiedClaim') }}<input v-model="form.emailVerifiedClaim" class="starter-native-field" maxlength="100" placeholder="email_verified"></label>
        <details><summary>{{ t('identity.providers.options') }}</summary>
          <p>{{ t('identity.providers.optionsHint') }}</p><label class="starter-control-label">{{ t('identity.providers.scopes') }}<input v-model="scopeText" @input="scopeCustomized = true" class="starter-native-field" required></label>
          <label class="starter-control-label">{{ t('identity.providers.tokenAuth') }}<select v-model="connection.tokenAuthMethod" class="starter-native-field"><option value="client_secret_basic">client_secret_basic</option><option value="client_secret_post">client_secret_post</option></select></label>
          <label class="starter-control-label">{{ t('identity.providers.algs') }}<input v-model="algText" class="starter-native-field" required></label>
          <label class="starter-control-label">{{ t('identity.providers.offline') }}<select v-model="offline" class="starter-native-field"><option value="">{{ t('identity.providers.none') }}</option><option value="offline">access_type=offline</option></select></label>
          <label class="starter-control-label">{{ t('identity.providers.prompt') }}<select v-model="prompt" class="starter-native-field"><option value="">{{ t('identity.providers.none') }}</option><option value="consent">consent</option><option value="select_account">select_account</option></select></label>
        </details>
        <div v-if="(check?.sessionCheckMode || selected?.sessionCheckMode) === 'refresh'" role="status"><p class="identity-note">{{ t('identity.providers.refreshSummary') }}</p><details><summary>{{ t('identity.common.learnMore') }}</summary><p>{{ t('identity.providers.refreshDetail') }}</p></details></div>
        <p v-if="selected?.sessionCheckMode === 'refresh'" role="status">{{ t('identity.providers.observed', { renewal: renewalText(selected), at: selected.renewalObservedAt ? localTime(selected.renewalObservedAt) : t('identity.providers.notVerified') }) }}</p><label class="starter-control-label">{{ t('identity.common.changeReason') }}<input v-model="form.reason" class="starter-native-field" required maxlength="500"></label>
        <el-button :loading="testing" :disabled="busy" @click="test">{{ testing ? t('identity.providers.testing') : t('identity.providers.test') }}</el-button>
        <p v-if="check" role="status">{{ t('identity.providers.testOk', { until: localTime(check.expiresAt), mode: t(check.sessionCheckMode === 'introspection' ? 'identity.providers.modeIntrospection' : 'identity.providers.modeShort') }) }}</p>
        <p v-else-if="connectionChanged">{{ t('identity.providers.retest') }}</p>
        <p v-if="error" role="alert">{{ error }}</p>
        <div class="identity-actions"><el-button @click="opened = false">{{ t('identity.common.close') }}</el-button><el-button native-type="submit" type="primary" :disabled="busy || requiresCheck && !check">{{ t('common.save') }}</el-button><el-button v-if="selected && !selected.enabled" :disabled="busy || !check" @click="save(true)">{{ t('identity.providers.saveEnable') }}</el-button><el-button v-if="selected?.enabled" type="danger" :disabled="busy" @click="disable">{{ t('identity.providers.disable') }}</el-button></div>
      </form>
    </IdentityDrawer>
  </PageContainer>
</template>
<script setup>
import IdentityDrawer from '@/components/starter/identity/IdentityDrawer.vue'
import IdentityTable from '@/components/starter/identity/IdentityTable.vue'
import { ref, reactive, computed, watch, onMounted, onUnmounted } from 'vue'
import PageContainer from '@/components/starter/PageContainer.vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import PasswordField from '@/components/starter/identity/PasswordField.vue'
import { identityAPI, useIdentityTask, refreshIdentity } from '@/starter/identity'
import { formatTimestamp } from '@/starter/format'
import { locale, t } from '@/starter/locale'
import { confirmAction, useDirty } from '@/starter/page'
import { useModalPause } from '@/starter/presentation'
const rows = ref([]), opened = ref(false), selected = ref(null), testing = ref(false), check = ref(null), baseline = ref(''), scopeCustomized = ref(false), scopeText = ref('openid profile email'), algText = ref('RS256'), offline = ref(''), prompt = ref('')
const form = reactive({ name: '', allowJit: true, displayNameClaim: 'name', emailClaim: 'email', emailVerifiedClaim: 'email_verified', reason: '' }), connection = reactive({ issuer: '', clientId: '', clientSecret: '', tokenAuthMethod: 'client_secret_basic' })
const { error, busy, notice, run } = useIdentityTask()
const localTime = value => formatTimestamp(value, locale.value) || value
function renewalText(row) { return t(row.renewalStatus === 'unavailable' ? 'identity.providers.renewUnavailable' : row.renewalStatus === 'available' ? 'identity.providers.renewAvailable' : 'identity.providers.renewUnverified') }
function payload() { const authParams = {}; if (offline.value) authParams.access_type = 'offline'; if (prompt.value) authParams.prompt = prompt.value; return { ...connection, scopes: scopeText.value.trim().split(/\s+/), signingAlgs: algText.value.trim().split(/\s+/), authParams } }
const fingerprint = computed(() => JSON.stringify(payload())), connectionChanged = computed(() => fingerprint.value !== baseline.value), requiresCheck = computed(() => !selected.value || connectionChanged.value)
watch(fingerprint, () => { check.value = null }, { flush: 'sync' })
useModalPause(opened); useDirty(() => opened.value && (!!form.reason || connectionChanged.value)); onUnmounted(clearSecret)
function clearSecret() { connection.clientSecret = ''; check.value = null }
async function load() { rows.value = (await identityAPI('/platform/providers')).data }
const reload = () => run(load)
function open(row) {
  selected.value = row || null; Object.assign(form, { name: row?.name || '', allowJit: row?.allowJit ?? true, displayNameClaim: row?.displayNameClaim ?? 'name', emailClaim: row?.emailClaim ?? 'email', emailVerifiedClaim: row?.emailVerifiedClaim ?? 'email_verified', reason: '' })
  Object.assign(connection, { issuer: row?.issuer || '', clientId: row?.clientId || '', clientSecret: '', tokenAuthMethod: row?.tokenAuthMethod || 'client_secret_basic' }); scopeText.value = (row?.scopes || ['openid', 'profile', 'email']).join(' '); algText.value = (row?.signingAlgs || ['RS256']).join(' '); offline.value = row?.authParams?.access_type === 'offline' ? 'offline' : ''; prompt.value = row?.authParams?.prompt || ''; baseline.value = fingerprint.value; scopeCustomized.value = !!row; check.value = null; error.value = ''; opened.value = true
}
const test = () => run(async () => {
  testing.value = true
  try { const result = await identityAPI('/platform/providers/test', 'post', { id: selected.value?.id || '', expectedVersion: selected.value?.version || 0, ...payload(), scopes: scopeCustomized.value ? payload().scopes : undefined }); connection.clientSecret = ''; scopeText.value = result.data.scopes.join(' '); scopeCustomized.value = true; check.value = result.data } finally { testing.value = false }
})
const save = enable => run(async () => {
  if (!form.reason.trim()) { error.value = t('identity.common.needChangeReason'); return }
  if ((requiresCheck.value || enable) && !check.value) { error.value = t('identity.providers.needTest'); return }
  const path = selected.value ? `/platform/providers/${selected.value.id}${enable ? '/enable' : ''}` : '/platform/providers'
  const data = { ...form, expectedVersion: selected.value?.version || 0, checkId: check.value?.checkId || '' }
  if (!selected.value) data.id = check.value.providerId
  // A checked candidate is authoritative; never send the now-cleared secret.
  if (!check.value && connectionChanged.value) data.connection = payload()
  const result = await identityAPI(path, selected.value && !enable ? 'patch' : 'post', data)
  notice.value = t('identity.providers.saved'); open(result.data); await load(); await refreshIdentity()
})
async function disable() {
  if (!form.reason.trim()) { error.value = t('identity.providers.needDisableReason'); return }
  try { await confirmAction(t('identity.providers.confirmDisable'), t('identity.providers.confirmDisableTitle'), { confirmButtonText: t('identity.providers.disable'), cancelButtonText: t('identity.common.back') }) } catch { return }
  return run(async () => { await identityAPI(`/platform/providers/${selected.value.id}/disable`, 'post', { version: selected.value.version, reason: form.reason }); notice.value = t('identity.providers.disabled'); opened.value = false; clearSecret(); await load(); await refreshIdentity() })
}
onMounted(reload)
</script>
<style scoped>form { display: grid; gap: 1rem; }details { display: grid; }details label { margin-block: 1rem; }.identity-actions { display: flex; gap: .5rem; flex-wrap: wrap; }small, .identity-note { color: var(--starter-muted); }.identity-note { margin: 0; font-size: .875rem; line-height: 1.6; }.identity-readonly { background: var(--starter-raised); border-style: dashed; color: var(--starter-muted); cursor: default; }.identity-label-row { display: flex; align-items: center; gap: .5rem; }.identity-secret-state { font-size: .75rem; padding: 0 .5rem; border: 1px solid currentColor; border-radius: .375rem; color: var(--starter-muted); }.identity-secret-state[data-set="true"] { color: var(--starter-success); }</style>
