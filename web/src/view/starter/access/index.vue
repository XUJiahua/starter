<template>
  <PageContainer title="角色与授权" :notice="notice">
    <template #actions><el-button @click="refresh">刷新</el-button><el-button v-if="canManage" type="primary" @click="edit(null)">新建角色</el-button></template>
    <p v-if="error" role="alert">{{ error }}</p>
    <IdentityTable
      :rows="roles"
      :busy="busy"
      label="角色列表"
      empty="还没有自定义角色"
      :headings="{ name: '角色', kind: '类型', state: '状态' }"
    >
      <template #name="{ row }">{{ row.name }}</template>
      <template #kind="{ row }">{{ row.builtinKey ? '内置所有者' : '自定义' }}</template>
      <template #state="{ row }"><StatusBadge :label="row.enabled ? '启用' : '停用'" :tone="row.enabled ? 'success' : 'danger'" /></template>
      <template #actions="{ row }"><el-button @click="edit(row)">查看 / 编辑</el-button></template>
    </IdentityTable>
    <IdentityDrawer v-model="opened" :title="current ? '角色详情' : '新建角色'" size="min(1000px, 100vw)" :close-on-click-modal="false"><form @submit.prevent="preview"><label class="starter-control-label">角色名称<input v-model="form.name" class="starter-native-field" required maxlength="100" :readonly="builtin || !canManage"></label><label class="starter-control-label">说明<textarea v-model="form.description" class="starter-native-field" maxlength="500" :readonly="builtin || !canManage" /></label><label><input v-model="form.enabled" type="checkbox" :disabled="readonlyMatrix">启用角色</label><RoleMatrix v-model="form.permissions" :catalog="catalog" :ceilings="ceilings" :readonly="readonlyMatrix" :readonly-reason="builtin ? '内置所有者不可编辑。' : current?.heldByMe ? '你持有此角色，不能修改权限矩阵、启停或删除；可以修改名称和说明。' : ''" /><label v-if="!builtin && canManage" class="starter-control-label">变更原因<input v-model="form.reason" class="starter-native-field" required maxlength="500"></label><p v-if="error" role="alert">{{ error }}</p><el-button @click="opened = false">关闭</el-button><el-button v-if="!builtin && canManage" native-type="submit" type="primary" :loading="busy">预览影响</el-button><el-button v-if="current && !builtin && canManage" type="danger" :disabled="busy || current.heldByMe" @click="remove">删除角色</el-button></form></IdentityDrawer><el-dialog v-model="previewing" title="角色变更影响预览" width="min(45rem, calc(100vw - 1rem))" class="starter-application" :close-on-click-modal="false"><template v-if="impact"><p>名称：{{ impact.before.name || '新角色' }} → {{ impact.after.name }}；状态：{{ impact.after.enabled ? '启用' : '停用' }}</p><ul><li v-for="change in changes" :key="change.key">{{ change.key }}：{{ change.before }} → {{ change.after }}</li></ul><div v-if="impact.unusableKeys?.length" class="identity-warning" role="alert"><strong>{{ impact.unusableKeys.length === Object.keys(impact.after.permissions || {}).length ? '此角色不会产生任何可用操作' : '部分权限不会生效' }}</strong><p>以下权限缺少所需的依赖权限（例如“修改”“删除”还需要同一模块的“读取”），保存后持有者仍无法执行对应操作：{{ impact.unusableKeys.join('、') }}。系统不会自动补授，请返回补齐依赖或确认保存。</p></div><h3>受影响成员（包含暂停的分配）</h3><p>共 {{ impact.memberCount }} 名成员。</p><p v-if="!impact.memberDetailsVisible">查看人员明细需要查看成员和查看分配权限。</p><p v-else-if="!impact.memberCount">尚无成员持有此角色。</p><ul><li v-for="member in impact.members" :key="member.id">{{ member.displayName || member.accountId }} · {{ member.enabled ? '启用' : '停用，分配仍保留' }}</li></ul><p>保存时会再次检查权限与版本。超范围或撤尽所有者会拒绝，保留草稿。</p><p v-if="error" role="alert">{{ error }}</p><el-button @click="previewing = false">返回修改</el-button><el-button type="primary" :loading="busy" @click="save">确认保存</el-button></template></el-dialog></PageContainer></template>
<script setup>
import IdentityDrawer from '@/components/starter/identity/IdentityDrawer.vue'
import IdentityTable from '@/components/starter/identity/IdentityTable.vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import { reactive, ref, computed, onMounted } from 'vue'
import PageContainer from '@/components/starter/PageContainer.vue'
import RoleMatrix from '@/components/starter/identity/RoleMatrix.vue'
import { identityAPI, tenantURL, useIdentityTask, refreshIdentity } from '@/starter/identity'
import { namespaceCapability, canAct } from '@/starter/permissions'
import { confirmAction, useDirty } from '@/starter/page'
import { useModalPause } from '@/starter/presentation'
const roles = ref([]), catalog = ref({ modules: [] }), current = ref(null), opened = ref(false), previewing = ref(false), impact = ref(null)
const form = reactive({ name: '', description: '', enabled: true, permissions: {}, reason: '', version: 0 })
const { error, busy, notice, run } = useIdentityTask()
const builtin = computed(() => !!current.value?.builtinKey), canManage = computed(() => canAct('roles', 'manage')), readonlyMatrix = computed(() => builtin.value || !!current.value?.heldByMe || !canManage.value), ceilings = computed(() => namespaceCapability()?.permissions || {})
const changes = computed(() => { if (!impact.value) return []; const before = impact.value.before.permissions || {}, after = impact.value.after.permissions || {}; return [...new Set([...Object.keys(before), ...Object.keys(after)])].sort().filter(key => before[key] !== after[key]).map(key => ({ key, before: before[key] || '无', after: after[key] || '无' })) })
useDirty(() => opened.value && !builtin.value); useModalPause(opened); useModalPause(previewing)
async function load() { roles.value = (await identityAPI(tenantURL('/roles'))).data; catalog.value = (await identityAPI('/identity-catalog')).data }
const refresh = () => run(load)
function edit(role) { current.value = role; Object.assign(form, { name: role?.name || '', description: role?.description || '', enabled: role?.enabled ?? true, permissions: { ...(role?.permissions || {}) }, reason: '', version: role?.version || 0 }); error.value = ''; opened.value = true }
const preview = () => run(async () => { impact.value = (await identityAPI(tenantURL('/role-preview'), 'post', { ...form, id: current.value?.id || '' })).data; previewing.value = true })
const save = () => run(async () => { await identityAPI(tenantURL(current.value ? `/roles/${current.value.id}` : '/roles'), current.value ? 'patch' : 'post', { ...form }); previewing.value = false; opened.value = false; notice.value = '角色已保存'; await load(); await refreshIdentity() })
async function remove() { try { await confirmAction('仅无任何分配（包括暂停分配）的角色可删除。删除后不可恢复。', '删除角色', { confirmButtonText: '删除', cancelButtonText: '返回' }) } catch { return } return run(async () => { await identityAPI(tenantURL(`/roles/${current.value.id}`), 'delete', { ...form, reason: form.reason || '删除无分配角色' }); opened.value = false; notice.value = '角色已删除'; await load(); await refreshIdentity() }) }
onMounted(refresh)
</script>
<style scoped>.identity-warning { border: 1px solid var(--starter-warning); border-radius: var(--starter-control-radius); padding: .75rem 1rem; margin-block: .75rem; color: var(--starter-text); }.identity-warning strong { color: var(--starter-warning); }.identity-warning p { margin: .25rem 0 0; }form { display: grid; grid-template-columns: minmax(0, 1fr); min-inline-size: 0; gap: 1rem; }li { overflow-wrap: anywhere; padding-block: .3rem; }</style>
