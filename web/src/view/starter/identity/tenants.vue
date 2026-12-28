<template>
  <PageContainer :title="t('identity.tenants.title')" :notice="notice">
    <template #actions><el-button @click="refresh">{{ t('identity.common.refresh') }}</el-button><el-button type="primary" @click="openCreate">{{ t('identity.tenants.new') }}</el-button></template>
    <p v-if="error && !creating" role="alert">{{ error }}</p>
    <IdentityTable
      :rows="rows"
      :busy="busy"
      :label="t('identity.tenants.title')"
      :empty="t('identity.tenants.empty')"
      :headings="{ name: t('identity.tenants.name'), members: t('identity.tenants.members'), state: t('identity.common.status') }"
    >
      <template #empty><el-button type="primary" @click="openCreate">{{ t('identity.tenants.createFirst') }}</el-button></template>
      <template #name="{ row }">{{ rows.some(other => other.id !== row.id && other.displayName === row.displayName) ? tenantLabel(row, rows) : row.displayName }}</template>
      <template #members="{ row }">{{ row.memberCount }}</template>
      <template #state="{ row }">
        <StatusBadge :label="t(row.enabled ? 'identity.common.enabled' : 'identity.common.disabled')" :tone="row.enabled ? 'success' : 'danger'" />
      </template>
      <template #actions="{ row }"><el-button @click="openDetail(row)">{{ t('identity.tenants.detail') }}</el-button></template>
    </IdentityTable>
    <div class="identity-actions identity-pager"><el-button :disabled="busy || !offset" @click="changePage(-25)">{{ t('common.previous') }}</el-button><el-button :disabled="busy || rows.length < 25" @click="changePage(25)">{{ t('common.next') }}</el-button></div>

    <el-dialog v-model="creating" :title="t('identity.tenants.new')" width="min(42rem, calc(100vw - 1rem))" class="starter-application" :close-on-click-modal="false">
      <section v-if="createdTenant" class="identity-created" aria-live="polite">
        <h2>{{ t('identity.tenants.created') }}</h2><p>{{ t('identity.tenants.createdHint') }}</p>
        <EntityId :value="createdTenant.id" :label="createdTenant.displayName" />
        <div class="identity-actions"><el-button @click="creating = false">{{ t('identity.common.done') }}</el-button><el-button type="primary" @click="openCreated">{{ t('identity.tenants.openDetail') }}</el-button></div>
      </section>
      <form v-else novalidate @submit.prevent="create">
        <div class="identity-field">
          <label class="starter-control-label" for="tenant-name"><span>{{ t('identity.tenants.displayName') }}<span class="identity-required" aria-hidden="true"> *</span><span class="identity-sr"> {{ t('identity.common.required') }}</span></span></label>
          <input id="tenant-name" ref="nameInput" v-model="form.displayName" class="starter-native-field" maxlength="100" required :aria-invalid="!!errors.displayName || undefined" :aria-describedby="errors.displayName ? 'tenant-name-error' : undefined">
          <p v-if="errors.displayName" id="tenant-name-error" class="identity-field-error">{{ errors.displayName }}</p>
        </div>
        <div class="identity-generated" aria-live="polite"><span class="starter-control-label">{{ t('identity.tenants.idLabel') }}</span><output class="identity-generated-value" :aria-busy="previewing">{{ preview?.id || t('identity.tenants.idPending') }}</output><p class="identity-hint">{{ t('identity.tenants.idHint') }}<template v-if="preview?.suffixed"> {{ t('identity.tenants.idSuffixed') }}</template></p></div>
        <h2>{{ t('identity.tenants.firstOwner') }}</h2>
        <div class="identity-field">
          <OwnerCombobox ref="ownerInput" v-model="owner" :invalid="!!errors.owner" :describedby="errors.owner ? 'tenant-owner-error' : undefined" />
          <p v-if="errors.owner" id="tenant-owner-error" class="identity-field-error">{{ errors.owner }}</p>
        </div>
        <el-button v-if="localProvision()" class="identity-self" @click="creatingAccount = true">{{ t('identity.tenants.createLocal') }}</el-button>
        <p v-if="newBare" class="identity-hint">{{ t('identity.tenants.bareKept') }}</p>
        <div class="identity-field">
          <label class="starter-control-label" for="tenant-reason"><span>{{ t('identity.common.createReason') }}<span class="identity-required" aria-hidden="true"> *</span><span class="identity-sr"> {{ t('identity.common.required') }}</span></span></label>
          <input id="tenant-reason" ref="reasonInput" v-model="form.reason" class="starter-native-field" required maxlength="500" :aria-invalid="!!errors.reason || undefined" aria-describedby="tenant-reason-hint tenant-reason-error">
          <p id="tenant-reason-hint" class="identity-hint">{{ t('identity.tenants.reasonHint') }}</p>
          <p v-if="errors.reason" id="tenant-reason-error" class="identity-field-error">{{ errors.reason }}</p>
        </div>
        <p v-if="error" role="alert" class="identity-field-error">{{ error }}</p>
        <div class="identity-actions"><el-button :disabled="busy" @click="creating = false">{{ t('common.cancel') }}</el-button><el-button native-type="submit" type="primary" :loading="busy">{{ t('identity.tenants.submit') }}</el-button></div>
      </form>
    </el-dialog>

    <IdentityDrawer v-model="showDetail" :title="t('identity.tenants.detail')" size="min(700px, 100vw)" :close-on-click-modal="false">
      <template v-if="selected">
        <h2>{{ selected.displayName }}</h2><p>{{ t('identity.tenants.idImmutable') }}</p>
        <EntityId :value="selected.id" :reveal-label="isOpaqueName(selected.id) ? t('identity.common.viewId') : ''" :copy-label="t('identity.tenants.copyId')" />
        <form @submit.prevent="saveDetail">
          <label class="starter-control-label">{{ t('identity.tenants.displayName') }}<input v-model="detailName" class="starter-native-field" :disabled="busy" required maxlength="100"></label>
          <label><input v-model="detailEnabled" type="checkbox" :disabled="busy">{{ t('identity.tenants.enable') }}</label>
          <label class="starter-control-label">{{ t('identity.common.changeReason') }}<input v-model="reason" class="starter-native-field" :disabled="busy" required maxlength="500"></label>
          <el-button native-type="submit" :loading="busy">{{ t('identity.tenants.save') }}</el-button>
        </form>
        <h2>{{ t('identity.tenants.appoint') }}</h2>
        <p>{{ t('identity.tenants.appointHint') }}</p>
        <AccountPicker ref="appointeePicker" v-model="appointee" :disabled="busy" platform />
        <el-button :disabled="busy || !appointee" @click="appoint(false, false)">{{ t('identity.tenants.addSelected') }}</el-button>
        <el-button :disabled="busy || !appointee" @click="appoint(true, false)">{{ t('identity.tenants.ownerSelected') }}</el-button>
        <h3>{{ t('identity.tenants.self') }}</h3>
        <el-button :disabled="busy" @click="appoint(false, true)">{{ t('identity.tenants.addSelf') }}</el-button>
        <el-button :disabled="busy" @click="appoint(true, true)">{{ t('identity.tenants.ownerSelf') }}</el-button>
        <p v-if="error" role="alert">{{ error }}</p><p v-if="notice" role="status">{{ notice }}</p>
      </template>
    </IdentityDrawer>
    <CreateLocalAccount v-model="creatingAccount" @created="accountCreated" />
  </PageContainer>
</template>
<script>
// Survives a remount of the view caused by the navigation that clears ?create=1.
let pendingCreate = false
</script>
<script setup>
import IdentityDrawer from '@/components/starter/identity/IdentityDrawer.vue'
import IdentityTable from '@/components/starter/identity/IdentityTable.vue'
import { ref, reactive, watch, nextTick, onMounted, onUnmounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import PageContainer from '@/components/starter/PageContainer.vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import AccountPicker from '@/components/starter/identity/AccountPicker.vue'
import OwnerCombobox from '@/components/starter/identity/OwnerCombobox.vue'
import CreateLocalAccount from '@/components/starter/identity/CreateLocalAccount.vue'
import EntityId from '@/components/starter/EntityId.vue'
import { t } from '@/starter/locale'
import { isOpaqueName } from '@/starter/identifiers'
import { application } from '@/starter/context'
import { identityAPI, useIdentityTask, accountLabel, tenantLabel, localProvision, ownAccountId, refreshIdentity } from '@/starter/identity'
import { confirmAction, useDirty } from '@/starter/page'
import { useModalPause } from '@/starter/presentation'
const rows = ref([]), offset = ref(0), creating = ref(false), creatingAccount = ref(false), owner = ref(null), newBare = ref(false), showDetail = ref(false), selected = ref(null), detailName = ref(''), detailEnabled = ref(true), reason = ref(''), appointee = ref(null)
const form = reactive({ displayName: '', reason: '' }), errors = reactive({ displayName: '', reason: '', owner: '' }), preview = ref(null), previewing = ref(false), createdTenant = ref(null)
const nameInput = ref(null), reasonInput = ref(null), ownerInput = ref(null)
let previewTimer, previewSeq = 0
const { error, busy, notice, detail, run } = useIdentityTask()
useDirty(() => creating.value || creatingAccount.value || showDetail.value && (detailName.value !== selected.value?.displayName || reason.value !== ''))
useModalPause(creating); useModalPause(showDetail)
// The server owns the ID; this preview reserves nothing and failures only hide it.
watch(() => form.displayName, name => {
  clearTimeout(previewTimer); preview.value = null; if (name.trim()) errors.displayName = ''
  const seq = ++previewSeq, value = name.trim()
  if (!value || value !== name) return
  previewTimer = setTimeout(async () => { previewing.value = true; try { const result = (await identityAPI(`/platform/tenant-id-preview?displayName=${encodeURIComponent(value)}`)).data; if (seq === previewSeq) preview.value = result } catch { /* preview is optional */ } finally { if (seq === previewSeq) previewing.value = false } }, 250)
})
watch(() => form.reason, value => { if (value.trim()) errors.reason = '' })
watch(owner, value => { if (value) errors.owner = '' })
async function load() { rows.value = (await identityAPI(`/platform/tenants?limit=25&offset=${offset.value}`)).data }
const refresh = () => run(load)
function changePage(value) { offset.value += value; refresh() }
function openCreate() { Object.assign(form, { displayName: '', reason: '' }); Object.assign(errors, { displayName: '', reason: '', owner: '' }); preview.value = null; createdTenant.value = null; owner.value = null; newBare.value = false; error.value = ''; detail.value = null; creating.value = true }
function accountCreated(account) { owner.value = { id: account.id, username: account.username, displayName: account.displayName, email: account.email, emailUnverified: account.emailUnverified }; newBare.value = true }
// Missing fields are explained next to the field instead of leaving the submit button disabled.
function validate() {
  errors.displayName = form.displayName.trim() ? '' : t('identity.tenants.errorName')
  errors.owner = owner.value ? '' : t('identity.tenants.errorOwner')
  errors.reason = form.reason.trim() ? '' : t('identity.tenants.errorReason')
  const first = errors.displayName ? nameInput.value : errors.owner ? ownerInput.value : errors.reason ? reasonInput.value : null
  if (first) nextTick(() => first.focus?.())
  return !first
}
const create = () => { if (!validate()) return; return run(async () => { createdTenant.value = (await identityAPI('/platform/tenants', 'post', { ...form, initialOwnerAccountId: owner.value.id })).data; notice.value = t('identity.tenants.noticeCreated', { name: createdTenant.value.displayName }); await load(); await refreshIdentity() }) }
function openCreated() { const tenant = createdTenant.value; creating.value = false; openDetail(tenant) }
const openDetail = row => run(async () => { selected.value = (await identityAPI(`/platform/tenants/${encodeURIComponent(row.id)}`)).data; detailName.value = selected.value.displayName; detailEnabled.value = selected.value.enabled; reason.value = ''; appointee.value = null; showDetail.value = true })
const saveDetail = () => run(async () => { selected.value = (await identityAPI(`/platform/tenants/${encodeURIComponent(selected.value.id)}`, 'patch', { displayName: detailName.value, enabled: detailEnabled.value, version: selected.value.version, reason: reason.value })).data; reason.value = ''; notice.value = t('identity.tenants.updated'); await load(); await refreshIdentity() })
const appointeePicker = ref(null)
async function appoint(ownerRole, self) {
  if (!reason.value.trim()) { error.value = t('identity.common.needChangeReason'); return }
  const recipient = self ? accountLabel(application.context.account, []) : appointeePicker.value?.selectedLabel
  if (!recipient) return
  const { id, version } = selected.value
  const data = { accountId: self ? ownAccountId() : appointee.value.id, tenantVersion: version, reason: reason.value }
  const message = [recipient, tenantLabel(selected.value, rows.value), t(ownerRole ? 'identity.tenants.confirmOwner' : 'identity.tenants.confirmMember')].join(' · ')
  try {
    await confirmAction(message, t(ownerRole ? 'identity.tenants.confirmOwnerTitle' : 'identity.tenants.confirmMemberTitle'), {
      confirmButtonText: t('identity.common.confirmAppoint'), cancelButtonText: t('identity.common.back')
    })
  } catch { return }
  return run(async () => {
    const path = `/platform/tenants/${encodeURIComponent(id)}`
    await identityAPI(`${path}/${ownerRole ? 'owners' : 'members'}`, 'post', data)
    selected.value = (await identityAPI(path)).data
    reason.value = ''
    notice.value = t('identity.tenants.appointed')
    await load()
    await refreshIdentity()
  })
}
let alive = true
onUnmounted(() => { alive = false })
const route = useRoute(), router = useRouter()
onMounted(async () => {
  await refresh()
  if (typeof route.query.detail === 'string') await openDetail({ id: route.query.detail })
  // The home page's "Create first tenant" lands here. Drop the flag so reload or back does not reopen the
  // dialog; do it before opening, because an open dialog makes the leave-page guard ask. The view may be
  // remounted by that navigation, so the pending request outlives this instance.
  if (route.query.create === '1' || pendingCreate) {
    pendingCreate = true
    if (route.query.create === '1') { const query = { ...route.query }; delete query.create; await router.replace({ query }) }
    await nextTick()
    if (pendingCreate && alive) { pendingCreate = false; openCreate() }
  }
})
</script>
<style scoped>
form, .identity-created { display: grid; gap: .9rem; margin-block-end: 1.5rem; }
.identity-field { display: grid; gap: .35rem; min-inline-size: 0; }
.identity-field-error { margin: 0; color: var(--starter-danger); font-size: .875rem; }
.identity-required { color: var(--starter-danger); }
.identity-sr { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); }
.identity-self { justify-self: start; margin: 0; }
.identity-generated { display: grid; gap: .25rem; }
.identity-generated-value { min-block-size: var(--starter-control-height); display: flex; align-items: center; padding: 0 var(--starter-control-padding-inline); border: 1px dashed var(--starter-border); border-radius: var(--starter-control-radius); background: var(--starter-raised); font-family: monospace; overflow-wrap: anywhere; }
.identity-hint { margin: 0; color: var(--starter-muted); font-size: .875rem; line-height: 1.6; }
.identity-actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: .75rem; }
.identity-actions .el-button { margin: 0; }
h2 { margin-block-start: 1.5rem; }
.identity-break { overflow-wrap: anywhere; }
</style>
