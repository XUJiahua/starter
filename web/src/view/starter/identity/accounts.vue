<template><PageContainer :title="t('identity.accounts.title')" :description="t('identity.accounts.description')" :notice="notice">
  <template #actions><el-button @click="refresh">{{ t('identity.common.refresh') }}</el-button><el-button v-if="canCreate" type="primary" @click="creating = true">{{ t('identity.accounts.newLocal') }}</el-button></template>
  <form class="identity-search" role="search" @submit.prevent="search"><label class="starter-control-label">{{ t('identity.accounts.searchLabel') }}<input v-model="query" class="starter-native-field" :placeholder="t('identity.accounts.searchPlaceholder')" maxlength="100"></label><el-button native-type="submit">{{ t('identity.common.search') }}</el-button></form>
  <p v-if="error && !opened" role="alert">{{ error }}</p>
  <IdentityTable
    :rows="rows"
    :busy="busy"
    :label="t('identity.accounts.title')"
    :empty="t('identity.accounts.empty')"
    interactive
    @row-click="rowClick"
    :headings="{ account: t('identity.accounts.account'), email: t('identity.common.email'), state: t('identity.common.status') }"
  >
    <template #account="{ row }">
      <button type="button" class="identity-cell-title identity-link" @click.stop="open(row)">{{ row.displayName || t('identity.common.noDisplayName') }}</button>
      <span v-if="row.username" class="identity-cell-sub">{{ t('identity.common.username') }} <bdi>{{ row.username }}</bdi></span>
      <span v-else-if="!row.email" class="identity-cell-sub">{{ t('identity.accounts.noUsernameEmail') }} · {{ t('identity.common.accountRef', { code: shortReference(row.id, accountIds) }) }}</span>
    </template>
    <template #email="{ row }">
      {{ row.email || '—' }}<span v-if="row.email && row.emailUnverified"> {{ t('identity.common.unverifiedParen') }}</span>
    </template>
    <template #state="{ row }">
      <StatusBadge :label="t(row.enabled ? 'identity.common.enabled' : 'identity.common.disabled')" :tone="row.enabled ? 'success' : 'danger'" /> <StatusBadge v-if="row.bare" :label="t('identity.accounts.bare')" />
    </template>
    <template #actions="{ row }"><el-button @click.stop="open(row)">{{ t('identity.accounts.detail') }}</el-button></template>
  </IdentityTable>
  <div class="identity-pager"><el-button :disabled="busy || !offset" @click="page(-25)">{{ t('common.previous') }}</el-button><el-button :disabled="busy || rows.length < 25" @click="page(25)">{{ t('common.next') }}</el-button></div>

  <IdentityDrawer v-model="opened" :title="t('identity.accounts.detail')" size="min(760px, 100vw)" class="identity-drawer" :close-on-click-modal="false">
    <template v-if="selected">
      <header class="identity-hero"><h2>{{ selected.displayName || t('identity.common.noDisplayName') }}</h2><div class="identity-badges"><StatusBadge :label="t(selected.enabled ? 'identity.accounts.accessEnabled' : 'identity.accounts.accessDisabled')" :tone="selected.enabled ? 'success' : 'danger'" /><StatusBadge v-if="selected.bare" :label="t('identity.accounts.bareDetail')" tone="warning" /><StatusBadge v-if="isSelf" :label="t('identity.accounts.you')" tone="info" /></div></header>
      <p v-if="error" role="alert" class="identity-alert">{{ error }}</p>
      <section v-if="detail?.handoverTenants?.length" class="identity-alert" role="alert"><p>{{ t('identity.accounts.handover') }}</p><ul><li v-for="tenant in detail.handoverTenants" :key="tenant.id"><router-link :to="{ path: '/starter/platform/tenants', query: { detail: tenant.id, space: 'platform' } }">{{ tenant.displayName }}</router-link></li></ul></section>

      <IdentitySection :title="t('identity.accounts.basic')">
        <dl class="identity-fields"><dt>{{ t('identity.common.displayName') }}</dt><dd>{{ selected.displayName || t('identity.common.notProvided') }}</dd><dt>{{ t('identity.common.email') }}</dt><dd>{{ selected.email || t('identity.common.notProvided') }} <StatusBadge v-if="selected.email && selected.emailUnverified" :label="t('identity.common.unverified')" tone="warning" /></dd><dt>{{ t('identity.common.username') }}</dt><dd>{{ selected.username || t('identity.common.noLocalLogin') }}</dd><dt>{{ t('identity.common.accountId') }}</dt><dd><EntityId :value="selected.id" :reveal-label="t('identity.common.viewId')" :copy-label="t('identity.common.copyAccountId')" /></dd><dt>{{ t('identity.common.createdAt') }}</dt><dd><RecordTime :value="selected.createdAt" /></dd></dl>
        <details v-if="canEditProfile" class="identity-disclosure"><summary>{{ t('identity.accounts.editProfile') }}</summary><form class="identity-form" @submit.prevent="saveProfile"><label class="starter-control-label">{{ t('identity.accounts.localName') }}<input v-model="profileName" class="starter-native-field" maxlength="100"></label><label class="starter-control-label">{{ t('identity.accounts.localEmail') }}<input v-model="profileEmail" type="email" class="starter-native-field" maxlength="320"></label><p class="identity-hint">{{ t('identity.accounts.profileLocked') }}</p><div class="identity-buttons"><el-button native-type="submit" :loading="busy">{{ t('identity.accounts.saveProfile') }}</el-button></div></form></details>
      </IdentitySection>

      <IdentitySection :title="t('identity.accounts.logins')" :description="t('identity.accounts.loginsSummary')">
        <template #detail><p>{{ t('identity.accounts.loginsDetail') }}</p></template>
        <ul class="identity-list">
          <li><div class="identity-row"><strong>{{ t('identity.common.localPassword') }}</strong><StatusBadge :label="t(selected.hasLocalPassword ? 'identity.common.set' : 'identity.common.notSet')" :tone="selected.hasLocalPassword ? 'success' : 'neutral'" /></div><p v-if="selected.username" class="identity-hint">{{ t('identity.accounts.usernameLine', { name: selected.username }) }}</p></li>
          <li v-for="item in identities" :key="item.id"><div class="identity-row"><strong>{{ providerName(item.providerId) }}</strong><StatusBadge :label="t('identity.common.linked')" tone="success" /></div><dl class="identity-fields"><dt>Issuer</dt><dd class="identity-mono">{{ item.issuer }}</dd><dt>{{ t('identity.common.sourceName') }}</dt><dd>{{ item.displayName || t('identity.common.notProvided') }}</dd><dt>{{ t('identity.common.sourceEmail') }}</dt><dd>{{ item.email || t('identity.common.notProvided') }} <StatusBadge v-if="item.email && item.emailVerified !== true" :label="t('identity.common.unverified')" tone="warning" /></dd><dt>{{ t('identity.common.snapshotAt') }}</dt><dd><RecordTime :value="item.profileSeenAt" /></dd></dl></li>
        </ul>
        <p v-if="!identities.length" class="identity-hint">{{ t('identity.accounts.noIdentities') }}</p>
      </IdentitySection>

      <IdentitySection :title="t('identity.accounts.tenants')" :description="t('identity.accounts.tenantsSummary')">
        <template #detail><p>{{ t('identity.accounts.tenantsDetail') }}</p></template>
        <ul v-if="joinedTenants.length" class="identity-list"><li v-for="item in joinedTenants" :key="item.tenantId"><div class="identity-row"><router-link :to="{ path: '/starter/platform/tenants', query: { detail: item.tenantId, space: 'platform' } }">{{ item.displayName }}</router-link><div class="identity-badges"><StatusBadge v-if="item.owner" :label="t('identity.accounts.owner')" tone="info" /><StatusBadge v-if="!item.memberEnabled" :label="t('identity.accounts.memberDisabled')" tone="danger" /><StatusBadge v-if="!item.tenantEnabled" :label="t('identity.accounts.tenantDisabled')" tone="danger" /><StatusBadge v-if="item.platformAppointed" :label="t('identity.accounts.appointed')" /></div></div><p class="identity-hint">{{ item.customRoles ? t('identity.accounts.customRoles', { n: item.customRoles }) : t('identity.accounts.noCustomRoles') }}</p></li></ul>
        <p v-else class="identity-hint">{{ t('identity.accounts.noTenants') }}</p>
        <h3 class="identity-subhead">{{ t('identity.accounts.platformRoles') }}</h3>
        <p v-if="isSelf" class="identity-hint">{{ t('identity.accounts.noSelfAssignment') }}</p>
        <fieldset class="identity-choices"><legend class="identity-sr">{{ t('identity.accounts.platformRoles') }}</legend><label v-for="role in platformRoles" :key="role.id" class="identity-choice"><input v-model="platformRoleIds" :value="role.id" type="checkbox" :disabled="isSelf">{{ platformRoleLabel(role) }}</label></fieldset>
        <div class="identity-buttons"><el-button :disabled="busy || isSelf" @click="savePlatformRoles">{{ t('identity.accounts.previewSave') }}</el-button></div>
        <h3 class="identity-subhead">{{ t('identity.accounts.joinTenant') }}</h3>
        <div class="identity-inline">
          <label class="starter-control-label">
            {{ t('identity.accounts.tenant') }}
            <select v-model="tenantId" class="starter-native-field" :disabled="busy">
              <option value="" disabled>{{ t('identity.common.choose') }}</option>
              <option v-for="tenant in tenants" :key="tenant.id" :value="tenant.id">{{ tenantLabel(tenant, tenants) }}</option>
            </select>
          </label>
          <div class="identity-buttons">
            <el-button :disabled="busy || !tenantId" @click="join(false)">{{ t('identity.accounts.joinZero') }}</el-button>
            <el-button :disabled="busy || !tenantId" @click="join(true)">{{ t('identity.accounts.joinOwner') }}</el-button>
          </div>
        </div>
        <EntityId v-if="tenantId.length > 18" :value="tenantId" :reveal-label="t('identity.common.viewId')" :copy-label="t('identity.tenants.copyId')" />
      </IdentitySection>

      <IdentitySection :title="t('identity.accounts.security')" :description="t('identity.accounts.securitySummary')">
        <template #detail><p>{{ t('identity.accounts.securityDetail') }}</p></template>
        <label class="starter-control-label identity-reason">{{ t('identity.accounts.reason') }}<input v-model="reason" class="starter-native-field" maxlength="500" :disabled="busy" required :placeholder="t('identity.accounts.reasonPlaceholder')"></label>
        <div class="identity-actions-grid">
          <div><strong>{{ t(selected.enabled ? 'identity.accounts.disableTitle' : 'identity.accounts.enableTitle') }}</strong><p class="identity-hint">{{ t(selected.enabled ? 'identity.accounts.disableHint' : 'identity.accounts.enableHint') }}</p><el-button :type="selected.enabled ? 'danger' : 'primary'" plain :loading="busy" :disabled="selfDisable" :aria-describedby="selfDisable ? 'self-disable-reason' : undefined" @click="toggleAccount">{{ t(selected.enabled ? 'identity.accounts.disableAction' : 'identity.accounts.enableAction') }}</el-button><p v-if="selfDisable" id="self-disable-reason" class="identity-hint identity-self-note">{{ t('identity.error.self_disable') }}</p></div>
          <div v-if="selected.hasLocalPassword && localProvision() && canReset && !isSelf"><strong>{{ t('identity.accounts.resetTitle') }}</strong><p class="identity-hint">{{ t('identity.accounts.resetHint') }}</p><el-button :loading="busy" @click="resetPassword">{{ t('identity.accounts.resetAction') }}</el-button></div>
          <div v-for="item in identities" :key="item.id"><strong>{{ t('identity.accounts.unlinkTitle', { name: providerName(item.providerId) }) }}</strong><p class="identity-hint">{{ t('identity.accounts.unlinkHint') }}</p><el-button type="danger" plain :disabled="busy" @click="unlink(item)">{{ t('identity.accounts.unlinkAction') }}</el-button></div>
        </div>
      </IdentitySection>
    </template>
  </IdentityDrawer>
  <el-dialog v-model="showPassword" :title="t('identity.once.heading')" width="min(35rem, calc(100vw - 1rem))" class="starter-application" :close-on-click-modal="false" @closed="oncePassword = ''"><OncePassword v-if="oncePassword" :password="oncePassword" :heading="false" :subject="t('identity.accounts.resetDone', { name: selected?.displayName || t('identity.accounts.thisAccount') })" /><template #footer><el-button @click="closePassword">{{ t('identity.once.saved') }}</el-button></template></el-dialog>
  <CreateLocalAccount v-model="creating" @created="created" />
</PageContainer></template>
<script setup>
import IdentityDrawer from '@/components/starter/identity/IdentityDrawer.vue'
import IdentityTable from '@/components/starter/identity/IdentityTable.vue'
import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import PageContainer from '@/components/starter/PageContainer.vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import EntityId from '@/components/starter/EntityId.vue'
import RecordTime from '@/components/starter/RecordTime.vue'
import IdentitySection from '@/components/starter/identity/IdentitySection.vue'
import OncePassword from '@/components/starter/identity/OncePassword.vue'
import CreateLocalAccount from '@/components/starter/identity/CreateLocalAccount.vue'
import { t } from '@/starter/locale'
import { shortReference } from '@/starter/identifiers'
import { accountLabel, tenantLabel, identityAPI, useIdentityTask, localProvision, ownAccountId, refreshIdentity, platformRoleLabel } from '@/starter/identity'
import { namespaceCapability } from '@/starter/permissions'
import { getStarterProviders } from '@/api/starter/auth'
import { confirmAction, useDirty } from '@/starter/page'
import { useModalPause } from '@/starter/presentation'
const rows = ref([]), query = ref(''), offset = ref(0), creating = ref(false), opened = ref(false), selected = ref(null), identities = ref([]), joinedTenants = ref([]), providers = ref([]), reason = ref(''), oncePassword = ref(''), showPassword = ref(false), tenants = ref([]), tenantId = ref(''), platformRoles = ref([]), platformRoleIds = ref([]), assignmentVersion = ref(0), profileName = ref(''), profileEmail = ref('')
const { error, busy, notice, detail, run } = useIdentityTask()
const isSelf = computed(() => selected.value?.id === ownAccountId()), selfDisable = computed(() => isSelf.value && !!selected.value?.enabled)
const platformPermission = key => !!namespaceCapability('')?.permissions[key]
const canCreate = computed(() => localProvision() && platformPermission('platform.accounts.create'))
const canReset = computed(() => platformPermission('platform.accounts.resetPassword'))
const canEditProfile = computed(() => selected.value?.hasLocalPassword && localProvision() && !identities.value.length && platformPermission('platform.accounts.update'))
useModalPause(opened); useModalPause(showPassword)
useDirty(() => creating.value || opened.value && !!reason.value || showPassword.value)
const providerName = id => providers.value.find(p => p.id === id)?.name || t('identity.common.externalProvider')
async function load() { rows.value = (await identityAPI(`/platform/accounts?limit=25&offset=${offset.value}&q=${encodeURIComponent(query.value)}`)).data }
const refresh = () => run(load)
function search() { if (query.value && [...query.value].length < 2) { error.value = t('identity.accounts.queryShort'); return } offset.value = 0; refresh() }
function rowClick(row, event) { if (event?.target?.closest?.('button, a, input, select, label')) return; if (window.getSelection?.().toString()) return; open(row) }
function page(delta) { offset.value += delta; refresh() }
const created = () => { notice.value = t('identity.accounts.noticeCreated'); refresh() }
async function loadSelected() {
  const id = selected.value.id
  const [account, links, joined] = await Promise.all([identityAPI(`/platform/accounts/${id}`), identityAPI(`/platform/accounts/${id}/identities`), identityAPI(`/platform/accounts/${id}/tenants`)])
  selected.value = account.data; identities.value = links.data; joinedTenants.value = joined.data
}
const open = row => run(async () => {
  selected.value = row; await loadSelected()
  const [assignments, roles, list, idps] = await Promise.all([identityAPI(`/platform/accounts/${row.id}/assignments`), identityAPI('/platform/roles'), identityAPI('/platform/tenants?limit=100&offset=0'), getStarterProviders().catch(() => ({ data: { providers: [] } }))])
  platformRoleIds.value = assignments.data.roleIds; assignmentVersion.value = assignments.data.assignmentVersion; platformRoles.value = roles.data; tenants.value = list.data; providers.value = idps.data.providers || []
  tenantId.value = ''; reason.value = ''; profileName.value = selected.value.displayName || ''; profileEmail.value = selected.value.email || ''; opened.value = true
})
const accountIds = computed(() => rows.value.map(row => row.id))
function confirmForAccount(message, title, options) {
  return confirmAction(accountLabel(selected.value, accountIds.value) + ' · ' + message, title, options)
}
function reasonOK() { if (!reason.value.trim()) { error.value = t('identity.accounts.needReason'); return false } return true }
async function toggleAccount() { if (selfDisable.value || !reasonOK()) return; try { await confirmForAccount(t(selected.value.enabled ? 'identity.accounts.confirmDisable' : 'identity.accounts.confirmEnable'), t('identity.accounts.confirmStateTitle'), { confirmButtonText: t('identity.common.confirm'), cancelButtonText: t('identity.common.back') }) } catch { return } return run(async () => { await identityAPI(`/platform/accounts/${selected.value.id}`, 'patch', { version: selected.value.version, enabled: !selected.value.enabled, reason: reason.value }); await loadSelected(); await load(); reason.value = ''; notice.value = t('identity.accounts.noticeState') }) }
async function resetPassword() { if (!reasonOK()) return; try { await confirmForAccount(t('identity.accounts.confirmReset'), t('identity.accounts.confirmResetTitle'), { confirmButtonText: t('identity.accounts.confirmResetButton'), cancelButtonText: t('identity.common.back') }) } catch { return } return run(async () => { oncePassword.value = (await identityAPI(`/platform/accounts/${selected.value.id}/reset-password`, 'post', { version: selected.value.version, reason: reason.value })).data.temporaryPassword; showPassword.value = true; await loadSelected(); reason.value = '' }) }
function closePassword() { oncePassword.value = ''; showPassword.value = false }
const saveProfile = () => run(async () => { if (!reasonOK()) return; await identityAPI(`/platform/accounts/${selected.value.id}`, 'patch', { version: selected.value.version, enabled: selected.value.enabled, displayName: profileName.value, email: profileEmail.value, reason: reason.value }); await loadSelected(); await load(); reason.value = ''; notice.value = t('identity.accounts.noticeProfile') })
async function unlink(item) { if (!reasonOK()) return; try { await confirmForAccount(t('identity.accounts.confirmUnlink'), t('identity.accounts.confirmUnlinkTitle'), { confirmButtonText: t('identity.accounts.unlinkButton'), cancelButtonText: t('identity.common.back') }) } catch { return } return run(async () => { await identityAPI(`/platform/accounts/${selected.value.id}/identities/${item.id}`, 'delete', { version: item.version, accountVersion: selected.value.version, reason: reason.value }); await loadSelected(); await load(); reason.value = ''; notice.value = t('identity.accounts.noticeUnlinked') }) }
async function savePlatformRoles() { if (!reasonOK()) return; const names = platformRoles.value.filter(r => platformRoleIds.value.includes(r.id)).map(platformRoleLabel).join(t('identity.common.listSeparator')) || t('identity.common.none'); try { await confirmForAccount(t('identity.accounts.confirmRoles', { names }), t('identity.accounts.confirmRolesTitle'), { confirmButtonText: t('identity.accounts.saveRoles'), cancelButtonText: t('identity.accounts.backEdit') }) } catch { return } return run(async () => { const result = await identityAPI(`/platform/accounts/${selected.value.id}/assignments`, 'put', { roleIds: platformRoleIds.value, assignmentVersion: assignmentVersion.value, reason: reason.value }); assignmentVersion.value = result.data.assignmentVersion; reason.value = ''; notice.value = t('identity.accounts.noticeRoles') }) }
async function join(owner) {
  const tenant = tenants.value.find(item => item.id === tenantId.value)
  if (!tenant || busy.value || !reasonOK()) return
  // The choice and the reason belong to the confirmation, including while the
  // version read is pending. Never rebuild the write URL from the live select.
  const path = `/platform/tenants/${encodeURIComponent(tenant.id)}`
  const accountId = selected.value.id, confirmedReason = reason.value
  const message = tenantLabel(tenant, tenants.value) + ' · ' + t(owner ? 'identity.tenants.confirmOwner' : 'identity.tenants.confirmMember')
  try {
    await confirmForAccount(message, t('identity.accounts.confirmJoinTitle'), {
      confirmButtonText: t('identity.common.confirmAppoint'), cancelButtonText: t('identity.common.back')
    })
  } catch { return }
  return run(async () => {
    const { data: current } = await identityAPI(path)
    if (!opened.value || selected.value.id !== accountId) return
    if (current.id !== tenant.id || current.displayName !== tenant.displayName) {
      error.value = t('identity.accounts.tenantChanged')
      return
    }
    await identityAPI(`${path}/${owner ? 'owners' : 'members'}`, 'post', { accountId, tenantVersion: current.version, reason: confirmedReason })
    await loadSelected()
    await load()
    await refreshIdentity()
    reason.value = ''
    notice.value = t('identity.accounts.noticeJoined')
  })
}
watch(opened, value => { if (!value) { reason.value = ''; closePassword() } })
onUnmounted(() => { oncePassword.value = '' })
onMounted(refresh)
</script>
<style scoped>
.identity-cell-title { display: block; font-weight: 600; }
.identity-link { padding: 0; border: 0; background: none; color: var(--starter-accent); font: inherit; font-weight: 600; text-align: start; cursor: pointer; min-block-size: 24px; overflow-wrap: anywhere; }
.identity-link:focus-visible { outline: 2px solid var(--starter-focus); outline-offset: 2px; }
.identity-self-note { margin: 0; }
.identity-cell-sub { display: block; color: var(--starter-muted); font-size: .875rem; overflow-wrap: anywhere; }
.identity-alert { margin-block-end: 1rem; color: var(--starter-danger); }
.identity-row { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .5rem; }
.identity-mono { font-family: monospace; font-size: .875rem; }
.identity-subhead { margin: 1.25rem 0 .5rem; font-size: .9375rem; font-weight: 650; }
.identity-choices { border: 0; margin: 0 0 .75rem; padding: 0; display: flex; flex-wrap: wrap; gap: .5rem 1.25rem; }
.identity-choice { display: inline-flex; align-items: center; gap: .5rem; min-block-size: 44px; }
.identity-sr { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); }
.identity-inline { display: flex; flex-wrap: wrap; align-items: end; gap: .75rem; }
.identity-inline .starter-control-label { flex: 1 1 14rem; }
.identity-disclosure { margin-block-start: 1rem; border-block-start: 1px solid var(--starter-border); padding-block-start: .5rem; }
.identity-disclosure summary { min-block-size: 44px; display: flex; align-items: center; cursor: pointer; font-weight: 600; color: var(--starter-accent); }
.identity-reason { max-inline-size: 32rem; margin-block-end: 1rem; }
.identity-actions-grid { container-type: inline-size; }
.identity-actions-grid > div { display: grid; grid-template-columns: minmax(0, 1fr) fit-content(40%); align-items: center; gap: var(--starter-space-xs) var(--starter-space-md); padding-block: var(--starter-space-md); overflow-wrap: anywhere; }
.identity-actions-grid > div + div { border-block-start: 1px solid var(--starter-border); }
.identity-actions-grid .el-button { grid-area: 1 / 2 / 3; margin: 0; }
@container (max-width: 25rem) {
  .identity-actions-grid > div { grid-template-columns: minmax(0, 1fr); }
  .identity-actions-grid .el-button { grid-area: auto; justify-self: start; margin-block-start: var(--starter-space); }
}
</style>
