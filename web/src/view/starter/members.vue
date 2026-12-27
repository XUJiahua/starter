<template>
  <PageContainer title="成员" :notice="notice">
    <template #actions><el-button @click="refresh">刷新</el-button><el-button v-if="canManage" type="primary" @click="openAdd">添加成员</el-button></template>
    <p v-if="error" role="alert">{{ error }}</p>
    <IdentityTable
      :rows="rows"
      :busy="busy"
      label="成员"
      empty="当前没有成员"
      row-key="accountId"
      :headings="{ member: '成员', email: '邮箱', roles: '角色', state: '状态与来源' }"
    >
      <template #member="{ row }">{{ row.displayName || '未提供显示名' }}{{ row.accountId === ownAccountId() ? '（你）' : '' }}</template>
      <template #email="{ row }">{{ row.email || '—' }}<span v-if="row.email && row.emailUnverified">（未验证）</span></template>
      <template #roles="{ row }">{{ canReadAssignments ? roleNames(row.roleIds) : '无权查看分配' }}</template>
      <template #state="{ row }">
        <StatusBadge :label="row.enabled ? '启用' : '停用'" :tone="row.enabled ? 'success' : 'danger'" />
        <p v-if="row.platformAppointedBy">由平台指派</p>
      </template>
      <template #actions="{ row }"><el-button @click="openMember(row)">成员详情</el-button></template>
    </IdentityTable>
    <div class="identity-pager"><el-button :disabled="busy || !offset" @click="page(-25)">上一页</el-button><el-button :disabled="busy || rows.length < 25" @click="page(25)">下一页</el-button></div>
    <el-dialog v-model="adding" title="添加成员" width="min(42rem, calc(100vw - 1rem))" class="starter-application" :close-on-click-modal="false"><form @submit.prevent="add"><AccountPicker v-model="account" /><p>目录仅展示显示名、邮箱与是否在本租户。加入会再次检查账号状态与权限。</p><el-button v-if="canCreateAccount && localProvision()" @click="creating = true">新建本地账号并选择</el-button><p v-if="createdBare">账号已创建为全局裸账号；取消加入或加入失败，账号仍会保留。</p><fieldset v-if="canAssign"><legend>加入时分配角色（可不选）</legend><label v-for="role in roles" :key="role.id" class="identity-role-choice"><input v-model="addRoleIds" type="checkbox" :value="role.id" :disabled="!grantable(role) || !role.enabled"><span>{{ role.name }}</span><small v-if="!grantable(role)">超出你的可授范围</small><small v-if="!role.enabled">角色已停用</small></label></fieldset><label class="starter-control-label">加入原因<input v-model="addReason" class="starter-native-field" required maxlength="500"></label><p v-if="error" role="alert">{{ error }}</p><el-button @click="adding = false">取消加入{{ createdBare ? '（保留裸账号）' : '' }}</el-button><el-button native-type="submit" type="primary" :disabled="busy || !account" :loading="busy">添加成员</el-button></form></el-dialog><IdentityDrawer v-model="opened" title="成员详情" size="min(700px, 100vw)" :close-on-click-modal="false"><template v-if="selected"><h2>{{ selected.displayName || '未提供显示名' }}{{ own ? '（你）' : '' }}</h2><p>{{ selected.email || '未提供邮箱' }}<span v-if="selected.email && selected.emailUnverified">（未验证）</span></p><p>成员状态：{{ selected.enabled ? '启用' : '停用，角色分配已暂停' }}</p><section v-if="selected.platformAppointedBy"><h3>由平台指派</h3><p>指派者：{{ selected.platformAppointedByLabel ? personText(selected.platformAppointedByLabel) : '平台管理员（不在本租户目录中）' }}</p><EntityId :value="selected.platformAppointedBy" /><p>时间：<RecordTime class="identity-inline-time" :value="selected.platformAppointedAt" /></p><p>原因：{{ selected.platformAppointmentReason }}</p><p>之后的普通编辑不会擦掉此来源。</p></section><p v-if="own">不能修改自己的分配，也不能停用或移除自己。</p><h3>角色分配</h3><p v-if="!canReadAssignments">你没有查看角色分配的权限。</p><fieldset v-else><legend>当前角色</legend><label v-for="role in roles" :key="role.id" class="identity-role-choice"><input v-model="roleIds" type="checkbox" :value="role.id" :disabled="own || !canAssign || !grantable(role) || !role.enabled && !roleIds.includes(role.id)"><span>{{ role.name }}</span><small v-if="!grantable(role)">完整角色超出你的可授范围，此项不能变更。</small><small v-if="!role.enabled">已停用</small></label></fieldset><label v-if="canManage || canAssign" class="starter-control-label">变更原因<input v-model="reason" class="starter-native-field" maxlength="500" :disabled="busy"></label><el-button :disabled="own || !canAssign || busy" type="primary" @click="preview">预览分配影响</el-button><el-button v-if="canManage" :disabled="own || busy || !canChangeMember" @click="setState(false)">{{ selected.enabled ? '停用成员' : '启用成员' }}</el-button><el-button v-if="canManage" type="danger" :disabled="own || busy || !canChangeMember" @click="setState(true)">移除成员</el-button><p v-if="!canChangeMember && !own">此成员保留的角色超出你的可授范围，不能改变成员状态或移除分配。</p><p v-if="error" role="alert">{{ error }}</p><p v-if="notice" role="status">{{ notice }}</p></template></IdentityDrawer><el-dialog v-model="previewing" title="分配变更影响预览" width="min(40rem, calc(100vw - 1rem))" class="starter-application" :close-on-click-modal="false"><template v-if="selected"><p>受影响成员：{{ selected.displayName || '未提供显示名' }} · {{ selected.email || '未提供邮箱' }}<span v-if="selected.email && selected.emailUnverified">（未验证）</span></p><p>当前角色：{{ roleNames(selected.roleIds) }}</p><p>目标角色：{{ roleNames(roleIds) }}</p><p v-if="!selected.enabled">成员当前停用，保存的角色仍暂停，启用时重新检查后恢复。</p><p>保存会重新检查操作者权限、成员版本与分配版本。不能撤尽最后一位所有者。</p><p v-if="error" role="alert">{{ error }}</p><el-button @click="previewing = false">返回修改</el-button><el-button type="primary" :loading="busy" @click="saveAssignments">确认保存分配</el-button></template></el-dialog><CreateLocalAccount v-model="creating" :endpoint="tenantURL('/accounts')" @created="accountCreated" /></PageContainer></template>
<script setup>
import IdentityDrawer from '@/components/starter/identity/IdentityDrawer.vue'
import IdentityTable from '@/components/starter/identity/IdentityTable.vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import { ref, computed, onMounted } from 'vue'
import PageContainer from '@/components/starter/PageContainer.vue'
import AccountPicker from '@/components/starter/identity/AccountPicker.vue'
import CreateLocalAccount from '@/components/starter/identity/CreateLocalAccount.vue'
import EntityId from '@/components/starter/EntityId.vue'
import RecordTime from '@/components/starter/RecordTime.vue'
import { identityAPI, tenantURL, useIdentityTask, ownAccountId, localProvision, refreshIdentity, personText } from '@/starter/identity'
import { canAct, namespaceCapability } from '@/starter/permissions'
import { confirmAction, useDirty } from '@/starter/page'
import { useModalPause } from '@/starter/presentation'
const rows = ref([]), roles = ref([]), offset = ref(0), adding = ref(false), creating = ref(false), account = ref(null), createdBare = ref(false), addRoleIds = ref([]), addReason = ref(''), opened = ref(false), selected = ref(null), roleIds = ref([]), reason = ref(''), previewing = ref(false)
const { error, busy, notice, run } = useIdentityTask()
const canManage = computed(() => canAct('members', 'manage')), canAssign = computed(() => canAct('assignments', 'manage')), canReadAssignments = computed(() => canAct('assignments', 'read')), canCreateAccount = computed(() => canAct('accounts', 'create')), own = computed(() => selected.value?.accountId === ownAccountId())
const rank = scope => ({ own: 1, tenant: 2 })[scope] || 0
const grantable = role => Object.entries(role.permissions).every(([key, scope]) => rank(scope) <= rank(namespaceCapability()?.permissions[key]))
const canChangeMember = computed(() => selected.value?.canChangeState === true)
function roleNames(ids = []) { return ids.length ? ids.map(id => roles.value.find(role => role.id === id)?.name || '无权查看的角色').join('、') : '无角色' }
useDirty(() => adding.value || creating.value || opened.value && (!!reason.value || JSON.stringify(roleIds.value.slice().sort()) !== JSON.stringify(selected.value?.roleIds.slice().sort() || [])))
useModalPause(adding); useModalPause(opened); useModalPause(previewing)
async function load() { rows.value = (await identityAPI(tenantURL(`/members?limit=25&offset=${offset.value}`))).data; if (canAct('roles', 'read')) roles.value = (await identityAPI(tenantURL('/roles'))).data }
const refresh = () => run(load)
function page(value) { offset.value += value; refresh() }
function openAdd() { account.value = null; addRoleIds.value = []; addReason.value = ''; error.value = ''; createdBare.value = false; adding.value = true }
function accountCreated(row) { account.value = { id: row.id, displayName: row.displayName, email: row.email, emailUnverified: row.emailUnverified }; createdBare.value = true }
const add = () => run(async () => { if (!account.value) return; await identityAPI(tenantURL('/members'), 'post', { accountId: account.value.id, roleIds: addRoleIds.value, reason: addReason.value }); adding.value = false; notice.value = '成员及初始分配已一并保存'; await load() })
function openMember(row) { selected.value = row; roleIds.value = [...row.roleIds]; reason.value = ''; error.value = ''; opened.value = true }
function preview() { if (!reason.value.trim()) { error.value = '请填写变更原因'; return } previewing.value = true }
const saveAssignments = () => run(async () => { const result = await identityAPI(tenantURL(`/members/${selected.value.id}/assignments`), 'put', { roleIds: roleIds.value, memberVersion: selected.value.version, assignmentVersion: selected.value.assignmentVersion, reason: reason.value }); selected.value = { ...selected.value, ...result.data.member, roleIds: result.data.roleIds }; reason.value = ''; previewing.value = false; notice.value = '分配已保存'; await load(); await refreshIdentity() })
async function setState(remove) {
  if (!reason.value.trim()) { error.value = '请填写变更原因'; return }
  try { await confirmAction(remove ? '移除将删除此成员的全部分配，重新加入不会恢复；账号与业务记录保留。' : selected.value.enabled ? '停用将暂停该成员的分配；启用时重新检查后恢复。' : '启用会重新检查保留的全部角色，再恢复分配。', remove ? '移除成员' : selected.value.enabled ? '停用成员' : '启用成员', { confirmButtonText: '确认', cancelButtonText: '返回' }) } catch { return }
  return run(async () => { const result = await identityAPI(tenantURL(`/members/${selected.value.id}`), remove ? 'delete' : 'patch', { enabled: !selected.value.enabled, version: selected.value.version, assignmentVersion: selected.value.assignmentVersion, reason: reason.value }); if (remove) opened.value = false; else selected.value = { ...selected.value, ...result.data }; reason.value = ''; notice.value = remove ? '成员已移除，分配已删除' : '成员状态已更新'; await load(); await refreshIdentity() })
}
onMounted(refresh)
</script>
<style scoped>.identity-inline-time { display: inline; }form { display: grid; gap: var(--starter-space-md); }.identity-role-choice { display: grid; grid-template-columns: auto minmax(0,1fr); gap: var(--starter-space-xs) var(--starter-row-padding); align-items: baseline; padding-block: var(--starter-row-padding); overflow-wrap: anywhere; min-block-size: var(--starter-control-height); }.identity-role-choice input { align-self: start; margin-block-start: .3em; }.identity-role-choice small { grid-column: 2; }small { color: var(--starter-muted); }.identity-break { overflow-wrap: anywhere; }h3 { margin-block-start: var(--starter-space-xl); }fieldset { border: 1px solid var(--starter-border); }</style>
