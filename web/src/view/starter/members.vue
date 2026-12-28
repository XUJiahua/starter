<template>
  <PageContainer :title="t('identity.members.title')" :notice="notice">
    <template #actions>
      <el-button @click="refresh">{{ t('identity.common.refresh') }}</el-button>
      <el-button v-if="canManage" type="primary" @click="openAdd">{{ t('identity.members.add') }}</el-button>
    </template>
    <p v-if="error && !opened && !adding" role="alert">{{ error }}</p>
    <IdentityTable
      :rows="rows"
      :busy="busy"
      :label="t('identity.members.title')"
      :empty="t('identity.members.empty')"
      row-key="accountId"
      :headings="{ member: t('identity.members.title'), email: t('identity.common.email'), roles: t('identity.members.role'), state: t('identity.members.state') }"
    >
      <template #member="{ row }">{{ row.displayName || t('identity.common.noDisplayName') }}{{ row.accountId === ownAccountId() ? t('identity.members.you') : '' }}</template>
      <template #email="{ row }">{{ row.email || '—' }}<span v-if="row.email && row.emailUnverified">{{ t('identity.common.unverifiedParen') }}</span></template>
      <template #roles="{ row }">{{ canReadAssignments ? roleNames(row.roleIds, true) : t('identity.members.hidden') }}</template>
      <template #state="{ row }">
        <StatusBadge :label="t(row.enabled ? 'identity.common.enabled' : 'identity.common.disabled')" :tone="row.enabled ? 'success' : 'danger'" />
        <p v-if="row.platformAppointedBy">{{ t('identity.accounts.appointed') }}</p>
      </template>
      <template #actions="{ row }"><el-button @click="openMember(row)">{{ t('identity.members.detail') }}</el-button></template>
    </IdentityTable>
    <div class="identity-pager">
      <el-button :disabled="busy || !offset" @click="page(-25)">{{ t('common.previous') }}</el-button>
      <el-button :disabled="busy || rows.length < 25" @click="page(25)">{{ t('common.next') }}</el-button>
    </div>

    <el-dialog v-model="adding" :title="t('identity.members.add')" width="min(42rem, calc(100vw - 1rem))" class="starter-application" :close-on-click-modal="false" destroy-on-close>
      <!-- Searching is optional when the account was just created here. -->
      <AccountPicker v-model="account" />
      <form @submit.prevent="add">
        <p>{{ t('identity.members.directory') }}</p>
        <el-button v-if="canCreateAccount && localProvision()" @click="creating = true">{{ t('identity.members.create') }}</el-button>
        <p v-if="createdBare">{{ t('identity.members.created') }}</p>
        <fieldset v-if="canAssign">
          <legend>{{ t('identity.members.initial') }}</legend>
          <RoleChoice
            v-for="role in roles" :key="role.id" v-model="addRoleIds" :role="role" :roles="roles"
            :disabled="!grantable(role) || !role.enabled"
            :locked="!grantable(role) ? t('identity.members.beyond') : ''"
            :paused="!role.enabled ? t('identity.members.paused') : ''"
          />
        </fieldset>
        <label class="starter-control-label">{{ t('identity.members.reason') }}<input v-model="addReason" class="starter-native-field" required maxlength="500"></label>
        <p v-if="error" role="alert">{{ error }}</p>
        <div class="identity-form-buttons">
          <el-button @click="adding = false">{{ t(createdBare ? 'identity.members.cancelKeep' : 'identity.members.cancel') }}</el-button>
          <el-button native-type="submit" type="primary" :disabled="busy || !account" :loading="busy">{{ t('identity.members.add') }}</el-button>
        </div>
      </form>
    </el-dialog>

    <IdentityDrawer v-model="opened" :title="t('identity.members.detail')" size="min(700px, 100vw)" :close-on-click-modal="false">
      <template v-if="selected">
        <header class="identity-hero">
          <h2>{{ selected.displayName || t('identity.common.noDisplayName') }}{{ own ? t('identity.members.you') : '' }}</h2>
          <p>{{ selected.email || t('identity.common.noEmail') }}<span v-if="selected.email && selected.emailUnverified">{{ t('identity.common.unverifiedParen') }}</span></p>
          <p>{{ t('identity.members.status', { state: t(selected.enabled ? 'identity.common.enabled' : 'identity.members.disabled') }) }}</p>
          <AccountReference :value="selected.accountId" :peers="accountIds" />
        </header>
        <section v-if="selected.platformAppointedBy">
          <h3>{{ t('identity.accounts.appointed') }}</h3>
          <p>{{ t('identity.members.by', { person: selected.platformAppointedByLabel ? personText(selected.platformAppointedByLabel) : t('identity.members.outside') }) }}</p>
          <EntityId :value="selected.platformAppointedBy" :reveal-label="t('identity.common.viewAccountId')" :copy-label="t('identity.common.copyAccountId')" />
          <p>{{ t('identity.members.at') }}<RecordTime class="identity-inline-time" :value="selected.platformAppointedAt" /></p>
          <p>{{ t('identity.members.why', { reason: selected.platformAppointmentReason }) }}</p>
          <p>{{ t('identity.members.retained') }}</p>
        </section>
        <p v-if="own">{{ t('identity.members.self') }}</p>
        <h3>{{ t('identity.members.assignments') }}</h3>
        <p v-if="!canReadAssignments">{{ t('identity.members.noRead') }}</p>
        <fieldset v-else :key="selected.accountId">
          <legend>{{ t('identity.members.current') }}</legend>
          <RoleChoice
            v-for="role in roles" :key="role.id" v-model="roleIds" :role="role" :roles="roles"
            :disabled="own || !canAssign || !grantable(role) || !role.enabled && !roleIds.includes(role.id)"
            :locked="!grantable(role) ? t('identity.members.locked') : ''"
            :paused="!role.enabled ? t('identity.members.disabledRole') : ''"
          />
        </fieldset>
        <label v-if="canManage || canAssign" class="starter-control-label">{{ t('identity.common.changeReason') }}
          <input v-model="reason" class="starter-native-field" maxlength="500" :disabled="busy">
        </label>
        <div class="identity-form-buttons">
          <el-button :disabled="own || !canAssign || busy" type="primary" @click="preview">{{ t('identity.members.preview') }}</el-button>
          <el-button v-if="canManage" :disabled="own || busy || !canChangeMember" @click="setState(false)">{{ t(selected.enabled ? 'identity.members.disable' : 'identity.members.enable') }}</el-button>
          <el-button v-if="canManage" type="danger" :disabled="own || busy || !canChangeMember" @click="setState(true)">{{ t('identity.members.remove') }}</el-button>
        </div>
        <p v-if="!canChangeMember && !own">{{ t('identity.members.blocked') }}</p>
        <p v-if="error && !previewing" role="alert">{{ error }}</p>
        <p v-if="notice" role="status">{{ notice }}</p>
      </template>
    </IdentityDrawer>

    <el-dialog v-model="previewing" :title="t('identity.members.impact')" width="min(40rem, calc(100vw - 1rem))" class="starter-application" :close-on-click-modal="false">
      <template v-if="selected">
        <p>{{ t('identity.members.affected', { name: selected.displayName || t('identity.common.noDisplayName'), email: selected.email || t('identity.common.noEmail') }) }}<span v-if="selected.email && selected.emailUnverified">{{ t('identity.common.unverifiedParen') }}</span></p>
        <AccountReference :value="selected.accountId" :peers="accountIds" />
        <p>{{ t('identity.members.previous', { names: roleNames(selected.roleIds) }) }}</p>
        <p>{{ t('identity.members.target', { names: roleNames(roleIds) }) }}</p>
        <details v-if="reviewRoles.length" :key="selected.accountId" class="review-roles">
          <summary>{{ t('identity.common.checkRoles') }}</summary>
          <div v-for="role in reviewRoles" :key="role.id">
            <strong>{{ roleLabel(role, roles) }}</strong>
            <RoleReference :role="role" />
          </div>
        </details>
        <p v-if="!selected.enabled">{{ t('identity.members.pausedHint') }}</p>
        <p>{{ t('identity.members.saveHint') }}</p>
        <p v-if="error" role="alert">{{ error }}</p>
        <div class="identity-form-buttons">
          <el-button @click="previewing = false">{{ t('identity.roles.back') }}</el-button>
          <el-button type="primary" :loading="busy" @click="saveAssignments">{{ t('identity.members.confirm') }}</el-button>
        </div>
      </template>
    </el-dialog>
    <CreateLocalAccount v-model="creating" :endpoint="tenantURL('/accounts')" @created="accountCreated" />
  </PageContainer>
</template>
<script setup>
import { t } from '@/starter/locale'
import AccountReference from '@/components/starter/identity/AccountReference.vue'
import RoleChoice from '@/components/starter/identity/RoleChoice.vue'
import RoleReference from '@/components/starter/identity/RoleReference.vue'
import IdentityDrawer from '@/components/starter/identity/IdentityDrawer.vue'
import IdentityTable from '@/components/starter/identity/IdentityTable.vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import { ref, computed, onMounted } from 'vue'
import PageContainer from '@/components/starter/PageContainer.vue'
import AccountPicker from '@/components/starter/identity/AccountPicker.vue'
import CreateLocalAccount from '@/components/starter/identity/CreateLocalAccount.vue'
import EntityId from '@/components/starter/EntityId.vue'
import RecordTime from '@/components/starter/RecordTime.vue'
import { identityAPI, tenantURL, useIdentityTask, ownAccountId, localProvision, refreshIdentity, personText, roleLabel, roleSummary, accountLabel } from '@/starter/identity'
import { canAct, namespaceCapability, scopeRank } from '@/starter/permissions'
import { confirmAction, useDirty } from '@/starter/page'
import { useModalPause } from '@/starter/presentation'
const rows = ref([]), roles = ref([]), offset = ref(0), adding = ref(false), creating = ref(false), account = ref(null), createdBare = ref(false), addRoleIds = ref([]), addReason = ref(''), opened = ref(false), selected = ref(null), roleIds = ref([]), reason = ref(''), previewing = ref(false)
const { error, busy, notice, run } = useIdentityTask()
const canManage = computed(() => canAct('members', 'manage')), canAssign = computed(() => canAct('assignments', 'manage')), canReadAssignments = computed(() => canAct('assignments', 'read')), canCreateAccount = computed(() => canAct('accounts', 'create')), own = computed(() => selected.value?.accountId === ownAccountId())
const grantable = role => Object.entries(role.permissions).every(([key, scope]) => scopeRank(scope) <= scopeRank(namespaceCapability()?.permissions[key]))
const canChangeMember = computed(() => selected.value?.canChangeState === true)
const accountIds = computed(() => rows.value.map(item => item.accountId))
const reviewRoles = computed(() => {
  if (!selected.value || !canReadAssignments.value) return []
  const ids = new Set([...selected.value.roleIds, ...roleIds.value])
  return roles.value.filter(role => ids.has(role.id))
})
function roleNames(ids = [], summary = false) {
  if (!ids.length) return t('identity.members.noRoles')
  const assigned = ids.map(id => roles.value.find(role => role.id === id))
  const names = assigned.map(role => {
    if (!role) return t('identity.members.privateRole')
    return summary ? role.name : roleLabel(role, roles.value)
  })
  return summary ? roleSummary(names, assigned.filter(role => role && !role.builtinKey).length) : names.join(t('identity.common.listSeparator'))
}
useDirty(() => adding.value || creating.value || opened.value && (!!reason.value || JSON.stringify(roleIds.value.slice().sort()) !== JSON.stringify(selected.value?.roleIds.slice().sort() || [])))
useModalPause(adding); useModalPause(opened); useModalPause(previewing)
async function load() { rows.value = (await identityAPI(tenantURL(`/members?limit=25&offset=${offset.value}`))).data; if (canAct('roles', 'read')) roles.value = (await identityAPI(tenantURL('/roles'))).data }
const refresh = () => run(load)
function page(value) { offset.value += value; refresh() }
function openAdd() { account.value = null; addRoleIds.value = []; addReason.value = ''; error.value = ''; createdBare.value = false; adding.value = true }
function accountCreated(row) { account.value = { id: row.id, username: row.username, displayName: row.displayName, email: row.email, emailUnverified: row.emailUnverified }; createdBare.value = true }
const add = () => run(async () => { if (!account.value) return; await identityAPI(tenantURL('/members'), 'post', { accountId: account.value.id, roleIds: addRoleIds.value, reason: addReason.value }); adding.value = false; notice.value = t('identity.members.added'); await load() })
function openMember(row) { selected.value = row; roleIds.value = [...row.roleIds]; reason.value = ''; error.value = ''; opened.value = true }
function preview() { if (!reason.value.trim()) { error.value = t('identity.common.needChangeReason'); return } previewing.value = true }
const saveAssignments = () => run(async () => { const result = await identityAPI(tenantURL(`/members/${selected.value.id}/assignments`), 'put', { roleIds: roleIds.value, memberVersion: selected.value.version, assignmentVersion: selected.value.assignmentVersion, reason: reason.value }); selected.value = { ...selected.value, ...result.data.member, roleIds: result.data.roleIds }; reason.value = ''; previewing.value = false; notice.value = t('identity.members.saved'); await load(); await refreshIdentity() })
async function setState(remove) {
  if (!reason.value.trim()) { error.value = t('identity.common.needChangeReason'); return }
  const operation = remove ? 'remove' : selected.value.enabled ? 'disable' : 'enable'
  try {
    const target = accountLabel(selected.value, accountIds.value)
    await confirmAction(target + ' · ' + t(`identity.members.${operation}Hint`), t(`identity.members.${operation}`), {
      confirmButtonText: t('identity.common.confirm'), cancelButtonText: t('identity.common.back')
    })
  } catch { return }
  return run(async () => { const result = await identityAPI(tenantURL(`/members/${selected.value.id}`), remove ? 'delete' : 'patch', { enabled: !selected.value.enabled, version: selected.value.version, assignmentVersion: selected.value.assignmentVersion, reason: reason.value }); if (remove) opened.value = false; else selected.value = { ...selected.value, ...result.data }; reason.value = ''; notice.value = t(remove ? 'identity.members.removed' : 'identity.members.updated'); await load(); await refreshIdentity() })
}
onMounted(refresh)
</script>
<style scoped>
.identity-inline-time { display: inline; }
form { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--starter-space-md); margin-block-start: var(--starter-space-md); }

.identity-hero p, form p { margin: 0; color: var(--starter-muted); }
.review-roles { overflow-wrap: anywhere; }
.review-roles summary { cursor: pointer; width: fit-content; color: var(--starter-accent); min-block-size: max(44px, var(--starter-control-height)); align-content: center; }
.review-roles > div { padding-block: var(--starter-space); border-block-start: 1px solid var(--starter-border); }
p { overflow-wrap: anywhere; line-height: 1.6; }
p[role="alert"] { color: var(--starter-danger); }
h3 { margin-block: var(--starter-space-lg) var(--starter-space); font-size: var(--starter-font-section); }
fieldset { border: 0; padding: 0; margin: 0 0 var(--starter-space-sm); }
legend { font-size: var(--starter-font-small); color: var(--starter-muted); padding: 0; }
</style>
