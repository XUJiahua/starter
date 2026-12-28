<template>
  <PageContainer :title="t('nav.access')" :notice="notice">
    <template #actions>
      <el-button @click="refresh">{{ t('identity.common.refresh') }}</el-button>
      <el-button v-if="canManage" type="primary" @click="edit(null)">{{ t('identity.roles.create') }}</el-button>
    </template>
    <p v-if="error && !opened" role="alert">{{ error }}</p>
    <IdentityTable
      :rows="roles"
      :busy="busy"
      :label="t('identity.roles.list')"
      :empty="t('identity.roles.empty')"
      :headings="{ name: t('identity.roles.role'), kind: t('identity.roles.type'), state: t('identity.common.status') }"
    >
      <template #name="{ row }">
        {{ roleLabel(row, roles) }}
        <small v-if="hasRoleReference(row.name)" class="role-context">{{ roleContext(row) }}</small>
      </template>
      <template #kind="{ row }">{{ t(row.builtinKey ? 'identity.roles.owner' : 'identity.roles.custom') }}</template>
      <template #state="{ row }"><StatusBadge :label="t(row.enabled ? 'identity.common.enabled' : 'identity.common.disabled')" :tone="row.enabled ? 'success' : 'danger'" /></template>
      <template #actions="{ row }"><el-button @click="edit(row)">{{ t('identity.roles.edit') }}</el-button></template>
    </IdentityTable>

    <IdentityDrawer v-model="opened" :title="t(current ? 'identity.roles.detail' : 'identity.roles.create')" size="min(1000px, 100vw)" :close-on-click-modal="false">
      <form @submit.prevent="preview">
        <div v-if="hasRoleReference(current?.name)" class="role-original">
          <strong>{{ roleLabel(current, roles) }}</strong>
          <el-button v-if="!showName" text type="primary" @click="revealName">
            {{ t(canManage && !builtin ? 'identity.common.roleNameEdit' : 'identity.common.roleOriginal') }}
          </el-button>
          <template v-else>
            <EntityId :value="current.name" :copy-label="t('identity.account.copyRole')" />
            <EntityId :value="current.id" :copy-label="t('identity.common.copyRoleId')" />
          </template>
        </div>
        <label v-if="showName" class="starter-control-label">{{ t('identity.roles.name') }}
          <input ref="nameInput" v-model="form.name" class="starter-native-field" required maxlength="100" :readonly="builtin || !canManage">
        </label>
        <label class="starter-control-label">{{ t('identity.roles.description') }}
          <textarea v-model="form.description" class="starter-native-field" maxlength="500" :readonly="builtin || !canManage" />
        </label>
        <label class="role-enabled"><input v-model="form.enabled" type="checkbox" :disabled="readonlyMatrix">{{ t('identity.roles.enable') }}</label>
        <RoleMatrix
          v-model="form.permissions" :catalog="catalog" :ceilings="ceilings" :readonly="readonlyMatrix"
          :readonly-reason="builtin ? t('identity.roles.builtinHint') : current?.heldByMe ? t('identity.roles.heldHint') : ''"
        />
        <label v-if="!builtin && canManage" class="starter-control-label">{{ t('identity.common.changeReason') }}
          <input v-model="form.reason" class="starter-native-field" required maxlength="500">
        </label>
        <p v-if="error && !previewing" role="alert">{{ error }}</p>
        <div class="identity-form-buttons">
          <el-button @click="opened = false">{{ t('identity.common.close') }}</el-button>
          <el-button v-if="!builtin && canManage" native-type="submit" type="primary" :loading="busy">{{ t('identity.roles.preview') }}</el-button>
          <el-button v-if="current && !builtin && canManage" type="danger" :disabled="busy || current.heldByMe" @click="remove">{{ t('identity.roles.remove') }}</el-button>
        </div>
      </form>
    </IdentityDrawer>

    <el-dialog v-model="previewing" :title="t('identity.roles.impact')" width="min(45rem, calc(100vw - 1rem))" class="starter-application" :close-on-click-modal="false">
      <template v-if="impact">
        <p>{{ t('identity.roles.summary', { before: previousName, after: impact.before.name === impact.after.name ? previousName : impact.after.name, state: t(impact.after.enabled ? 'identity.common.enabled' : 'identity.common.disabled') }) }}</p>
        <EntityId v-if="hasRoleReference(impact.before.name)" :value="impact.before.name" :reveal-label="t('identity.common.roleOriginal')" :copy-label="t('identity.account.copyRole')" />
        <ul class="role-changes">
          <li v-for="change in changes" :key="change.key">
            <span>
              {{ change.label }}
              <code v-if="change.label !== change.key" translate="no">{{ change.key }}</code>
            </span>
            <span>{{ change.before }} → {{ change.after }}</span>
          </li>
        </ul>
        <div v-if="impact.unusableKeys?.length" class="identity-warning" role="alert">
          <strong>{{ t(impact.unusableKeys.length === Object.keys(impact.after.permissions || {}).length ? 'identity.roles.noneEffective' : 'identity.roles.partial') }}</strong>
          <p>{{ t('identity.roles.missing', { keys: impact.unusableKeys.map(permissionName).join(t('identity.common.listSeparator')) }) }}</p>
        </div>
        <h3>{{ t('identity.roles.affected') }}</h3>
        <p>{{ t('identity.roles.count', { count: impact.memberCount }) }}</p>
        <p v-if="!impact.memberDetailsVisible">{{ t('identity.roles.cannotView') }}</p>
        <p v-else-if="!impact.memberCount">{{ t('identity.roles.unassigned') }}</p>
        <ul>
          <li v-for="member in impact.members" :key="member.id">
            {{ member.displayName || t('identity.common.noDisplayName') }} · {{ t(member.enabled ? 'identity.common.enabled' : 'identity.roles.paused') }}
            <AccountReference :value="member.accountId" :peers="affectedIds" />
          </li>
        </ul>
        <p>{{ t('identity.roles.saveHint') }}</p>
        <p v-if="error" role="alert">{{ error }}</p>
        <div class="identity-form-buttons">
          <el-button @click="previewing = false">{{ t('identity.roles.back') }}</el-button>
          <el-button type="primary" :loading="busy" @click="save">{{ t('identity.roles.confirm') }}</el-button>
        </div>
      </template>
    </el-dialog>
  </PageContainer>
</template>
<script setup>
import { t } from '@/starter/locale'
import IdentityDrawer from '@/components/starter/identity/IdentityDrawer.vue'
import IdentityTable from '@/components/starter/identity/IdentityTable.vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import AccountReference from '@/components/starter/identity/AccountReference.vue'
import EntityId from '@/components/starter/EntityId.vue'
import { hasRoleReference } from '@/starter/identifiers'
import { reactive, ref, computed, nextTick, onMounted } from 'vue'
import PageContainer from '@/components/starter/PageContainer.vue'
import RoleMatrix from '@/components/starter/identity/RoleMatrix.vue'
import { identityAPI, tenantURL, useIdentityTask, refreshIdentity, permissionName, rangeName, roleLabel, roleContext } from '@/starter/identity'
import { namespaceCapability, canAct } from '@/starter/permissions'
import { confirmAction, useDirty } from '@/starter/page'
import { useModalPause } from '@/starter/presentation'
const roles = ref([]), catalog = ref({ modules: [] }), current = ref(null), opened = ref(false), previewing = ref(false), impact = ref(null)
const form = reactive({ name: '', description: '', enabled: true, permissions: {}, reason: '', version: 0 })
const { error, busy, notice, run } = useIdentityTask()
const builtin = computed(() => !!current.value?.builtinKey), canManage = computed(() => canAct('roles', 'manage')), readonlyMatrix = computed(() => builtin.value || !!current.value?.heldByMe || !canManage.value), ceilings = computed(() => namespaceCapability()?.permissions || {})
const nameInput = ref(null), showName = ref(true)
const previousName = computed(() => impact.value.before.name ? roleLabel(impact.value.before, roles.value) : t('identity.roles.newRole'))
const affectedIds = computed(() => (impact.value.members || []).map(member => member.accountId))
async function revealName() {
  showName.value = true
  await nextTick()
  nameInput.value?.focus()
}
const changes = computed(() => {
  const before = impact.value.before.permissions || {}, after = impact.value.after.permissions || {}
  return [...new Set([...Object.keys(before), ...Object.keys(after)])].sort()
    .filter(key => before[key] !== after[key])
    .map(key => ({ key, label: permissionName(key), before: rangeName(before[key]), after: rangeName(after[key]) }))
})
// An edit while the preview is in flight invalidates that confirmation, even
// if a different role is opened in the same drawer before the response arrives.
const draft = computed(() => ({
  id: current.value?.id || '',
  data: { ...form, permissions: { ...form.permissions } }
}))
let reviewed
useDirty(() => opened.value && !builtin.value); useModalPause(opened); useModalPause(previewing)
async function load() { roles.value = (await identityAPI(tenantURL('/roles'))).data; catalog.value = (await identityAPI('/identity-catalog')).data }
const refresh = () => run(load)
function edit(role) {
  current.value = role
  showName.value = !hasRoleReference(role?.name)
  Object.assign(form, { name: role?.name || '', description: role?.description || '', enabled: role?.enabled ?? true, permissions: { ...(role?.permissions || {}) }, reason: '', version: role?.version || 0 })
  error.value = ''
  opened.value = true
}
function stillCurrent(snapshot) {
  if (!opened.value || !canManage.value || builtin.value) return false
  if (snapshot === draft.value) return true
  previewing.value = false
  error.value = t('identity.roles.changed')
  return false
}
const preview = () => run(async () => {
  const snapshot = draft.value
  if (!stillCurrent(snapshot)) return
  const result = await identityAPI(tenantURL('/role-preview'), 'post', { ...snapshot.data, id: snapshot.id })
  if (!stillCurrent(snapshot)) return
  reviewed = snapshot
  impact.value = result.data
  previewing.value = true
})
const save = () => run(async () => {
  if (!previewing.value || !stillCurrent(reviewed)) return
  const { id, data } = reviewed
  await identityAPI(tenantURL(id ? `/roles/${id}` : '/roles'), id ? 'patch' : 'post', data)
  previewing.value = false
  opened.value = false
  notice.value = t('identity.roles.saved')
  await load()
  await refreshIdentity()
})
async function remove() { try { await confirmAction(roleLabel(current.value, roles.value) + ' · ' + t('identity.roles.removeHint'), t('identity.roles.remove'), { confirmButtonText: t('common.delete'), cancelButtonText: t('identity.common.back') }) } catch { return } return run(async () => { await identityAPI(tenantURL(`/roles/${current.value.id}`), 'delete', { ...form, reason: form.reason || '删除无分配角色' }); opened.value = false; notice.value = t('identity.roles.removed'); await load(); await refreshIdentity() }) }
onMounted(refresh)
</script>
<style scoped>
.role-context { display: block; margin-block-start: var(--starter-space-xs); color: var(--starter-muted); font-size: var(--starter-font-support); }
.role-original { overflow-wrap: anywhere; }
.role-original strong { margin-inline-end: var(--starter-space); }
.role-changes { margin-block: var(--starter-space-md); padding: 0; list-style: none; }
.role-changes li {
  display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center;
  gap: var(--starter-space-xs) var(--starter-space-md); padding-block: var(--starter-space);
  border-block-start: 1px solid var(--starter-border);
}
.role-changes code { display: block; color: var(--starter-muted); font-size: var(--starter-font-small); }
.identity-warning { border-inline-start: .25rem solid var(--starter-warning); padding: var(--starter-space-sm) var(--starter-space-md); margin-block: var(--starter-space-sm); }
.identity-warning strong { color: var(--starter-warning); }
.identity-warning p { margin: var(--starter-space-xs) 0 0; }
form { display: grid; grid-template-columns: minmax(0, 1fr); min-inline-size: 0; gap: var(--starter-space-md); }
.role-enabled { display: flex; gap: var(--starter-space); align-items: center; min-block-size: max(44px, var(--starter-control-height)); }
.role-enabled input { inline-size: 1.125rem; block-size: 1.125rem; }
li, p { overflow-wrap: anywhere; line-height: 1.6; }
li { padding-block: var(--starter-space-xs); }
</style>
