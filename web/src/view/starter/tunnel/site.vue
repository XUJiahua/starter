<template>
  <PageContainer class="tunnel-page" :title="site?.title || '站点详情'" :description="domain.managementOnly ? '管理当前站点的设备和应用记录。' : '设备连接与应用可达性分别诊断。所有操作使用当前版本，写入失败后不会自动重试。'" :notice="notice">
    <template #actions><el-button ref="refreshButton" :disabled="!available || loading || busy" @click="load">刷新详情</el-button></template>
    <RouterLink class="tunnel-back" :to="listLocation()">返回边缘隧道</RouterLink>
    <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
    <p v-if="loading && !site" role="status">正在加载站点…</p>
    <p v-if="domain.managementOnly" class="tunnel-notice" role="status">{{ t('tunnel.management') }}</p>
    <template v-if="site">
      <RouterLink :to="{ name: 'StarterTunnelOnboarding', query: { tenant, site: site.id } }">在此站点接入应用</RouterLink>
      <dl class="tunnel-summary"><dt>站点状态</dt><dd>{{ site.enabled ? '已启用' : '已停用' }}</dd><dt>完整标识</dt><dd><EntityId :value="site.id" /></dd><dt>所有者</dt><dd><EntityId :value="site.ownerId" /></dd><dt>版本</dt><dd>{{ site.version }}</dd></dl>
      <RecordEditor v-if="editor" :key="`${editor.kind}-${editor.row?.id || 'new'}`" :kind="editor.kind" :suffix="domain.suffix" :row="editor.row" :available="available && snapshotReady && !loading && can(editor.kind, editor.row ? 'update' : 'create', editor.row || site)" :busy="busy" :error="editError" @save="save" @cancel="cancelEdit" />
      <section v-for="kind in kinds" :key="kind.key" class="tunnel-section" :aria-labelledby="`${sectionId}-${kind.key}`">
        <header class="tunnel-section-heading"><div><h2 :id="`${sectionId}-${kind.key}`">{{ kind.title }}</h2><p v-if="!domain.managementOnly" class="tunnel-help">{{ kind.help }}</p></div><el-button v-if="can(kind.key, 'create', site)" type="primary" :disabled="!available || !snapshotReady || loading || busy || !!editor || !site.enabled || (kind.key === 'agents' && records.agents.length > 0)" @click="edit(kind.key, null, $event)">新建{{ kind.label }}</el-button></header>
        <p v-if="!can(kind.key, 'read')">当前授权不允许读取{{ kind.title }}。</p>
        <p v-else-if="sectionErrors[kind.key]" role="alert">{{ sectionErrors[kind.key] }}</p>
        <p v-else-if="!loading && !records[kind.key].length">暂无可访问的{{ kind.label }}。</p>
        <ul v-if="can(kind.key, 'read') && records[kind.key].length" class="tunnel-list" role="list" :aria-label="kind.title">
          <li v-for="row in records[kind.key]" :key="row.id" class="tunnel-card">
            <header><h3>{{ row.title }}</h3><el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? (domain.managementOnly ? '配置已启用' : '已启用') : '已停用' }}</el-tag></header>
            <dl>
              <dt>完整标识</dt><dd><EntityId :value="row.id" /></dd><dt>版本</dt><dd>{{ row.version }}</dd>
              <template v-if="kind.key === 'agents'"><dt>凭据代次</dt><dd>{{ row.generation }}</dd><template v-if="!domain.managementOnly"><dt>设备连接</dt><dd>{{ statusText(statuses[row.id]?.state) }}</dd></template></template>
              <template v-else><dt>{{ domain.managementOnly ? '预留地址' : '公网入口' }}</dt><dd>{{ row.publicHost }}</dd><dt>边缘目标</dt><dd>{{ row.targetURL }}</dd><template v-if="!domain.managementOnly"><dt>最近探测</dt><dd>{{ probeText(probes[row.id]) }}</dd></template><template v-if="probes[row.id]?.requestId"><dt>关联标识</dt><dd>{{ probes[row.id].requestId }}</dd></template></template>
            </dl>
            <p v-if="kind.key === 'agents' && registrationUnknown[row.id]" role="status">{{ t('tunnel.enroll.unknown') }}</p>
            <p v-if="kind.key === 'agents' && admissionUnknown[row.id]" role="status">验证或撤准入结果未知，请先刷新连接状态核对；不会重放原写入。</p>
            <p v-if="kind.key === 'applications' && diagnostics[row.id]" role="status">{{ diagnostics[row.id].code }} / {{ diagnostics[row.id].stage }} · 关联标识 {{ diagnostics[row.id].requestId }}。可达不等于业务健康。</p>
            <div class="tunnel-actions">
              <template v-if="kind.key === 'agents' && !domain.managementOnly">
                <el-button :disabled="!available || !snapshotReady || loading || busy" @click="checkStatus(row)">刷新连接状态</el-button>
                <el-button v-if="can('agents', 'verify', row)" :disabled="!available || !snapshotReady || loading || busy || !!editor || !statuses[row.id]?.online || admissionUnknown[row.id]" @click="verify(row)">指定验证并准入</el-button>
                <el-button v-if="can('agents', 'unapprove', row)" :disabled="!available || !snapshotReady || loading || busy || !!editor || !statuses[row.id]?.approvalVersion || admissionUnknown[row.id]" @click="unapprove(row)">撤销准入</el-button>
                <el-button v-if="can('agents', 'credential', row)" :disabled="!available || !snapshotReady || loading || busy || !!editor || !site.enabled || !row.enabled || registrationUnknown[row.id]" @click="rotate(row, $event)">{{ issueLabel(row) }}</el-button>
                <el-button v-if="can('agents', 'credential', row)" :disabled="!available || !snapshotReady || loading || busy || !!editor" @click="checkRegistration(row)">{{ t('tunnel.enroll.check') }}</el-button>
                <el-button v-if="can('agents', 'credential', row)" type="danger" plain :disabled="!available || !snapshotReady || loading || busy || !!editor || registrationUnknown[row.id]" @click="revoke(row)">{{ t('tunnel.enroll.revoke') }}</el-button>
              </template>
              <template v-else-if="!domain.managementOnly">
                <el-button v-if="can('applications', 'connect', row)" type="primary" :disabled="!available || !snapshotReady || loading || busy || !!editor || !site.enabled || !row.enabled" @click="launch(row)">打开应用</el-button>
                <el-button v-if="can('applications', 'diagnostics', row)" :disabled="!available || !snapshotReady || loading || busy" @click="diagnose(row)">查看分层诊断</el-button>
                <el-button v-if="can('applications', 'probe', row)" :disabled="!available || !snapshotReady || loading || busy || !site.enabled || !row.enabled" @click="probe(row)">探测目标</el-button>
              </template>
              <el-button v-if="can(kind.key, 'update', row)" :disabled="!available || !snapshotReady || loading || busy || !!editor" @click="edit(kind.key, row, $event)">编辑{{ kind.label }}</el-button>
              <el-button v-if="can(kind.key, 'delete', row)" type="danger" plain :disabled="!available || !snapshotReady || loading || busy || !!editor" @click="remove(kind, row)">删除{{ kind.label }}</el-button>
            </div>
          </li>
        </ul>
        <div v-if="can(kind.key, 'read')" class="tunnel-actions tunnel-pagination" :aria-label="`${kind.title}分页`"><el-button :disabled="!available || !snapshotReady || loading || busy || !!editor || offsets[kind.key] === 0" @click="page(kind.key, -20)">上一页</el-button><span>第 {{ offsets[kind.key] / 20 + 1 }} 页</span><el-button :disabled="!available || !snapshotReady || loading || busy || !!editor || records[kind.key].length < 20 || offsets[kind.key] >= 100000" @click="page(kind.key, 20)">下一页</el-button></div>
      </section>
    </template>
    <EnrollmentDialog ref="materialDialog" />
  </PageContainer>
</template>
<script setup>
import { nextTick, onBeforeUnmount, onMounted, reactive, ref, useId, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import PageContainer from '@/components/starter/PageContainer.vue'
import EntityId from '@/components/starter/EntityId.vue'
import { canAct } from '@/starter/permissions'
import { session } from '@/starter/session'
import { confirmAction, errorText, usePageContext, usePageLoader } from '@/starter/page'
import { t } from '@/starter/locale'
import { slugError } from '@/starter/tunnel-domain'
import { getTunnelDomain, agentStatus, registrationStatus, createRecord, deleteRecord, getSite, launchApplication, listChildren, probeApplication, revokeAgent, rotateAgent, updateRecord, verifyAgent, unapproveAgent, diagnoseApplication } from '@/api/starter/tunnel'
import RecordEditor from './RecordEditor.vue'
import EnrollmentDialog from './EnrollmentDialog.vue'
import './tunnel.css'
const { available, tenant } = usePageContext()
const route = useRoute(), router = useRouter(), sectionId = useId(), refreshButton = ref(null)
let editorInvoker
const snapshotReady = ref(false)
const registrationUnknown = reactive({})
const domain = ref({})
const site = ref(null), loading = ref(false), busy = ref(false), error = ref(''), notice = ref(''), editor = ref(null), editError = ref(''), materialDialog = ref(null)
const records = reactive({ agents: [], applications: [] }), offsets = reactive({ agents: 0, applications: 0 }), sectionErrors = reactive({ agents: '', applications: '' }), statuses = reactive({}), probes = reactive({}), admissionUnknown = reactive({}), diagnostics = reactive({})
const kinds = [ { key: 'agents', title: '边缘设备', label: '设备', help: '每个站点一个 Agent。准备好主机后生成一次性注册码。' }, { key: 'applications', title: '应用目标', label: '应用', help: '设备在线不等于目标可达。打开应用需要独立连接权限，边缘应用仍单独认证。' } ]
let mounted = true, sequence = 0
const can = (kind, action, row) => canAct('tunnel', `${kind}.${action}`, row)
const statusText = (state) => ({ online: '在线', admitted: '在线（已准入）', pending: '在线，待指定验证', recovering: '在线，正在复验', offline: '离线', unregistered: '尚未注册', disabled: '设备已停用', site_disabled: '站点已停用' })[state] || '尚未查询'
const probeText = (value) => !value ? '尚未探测' : value.reachable ? '目标可达' : value.online ? '设备在线，目标不可达' : '设备离线'
async function load() {
  const seq = ++sequence
  snapshotReady.value = false
  if (!available.value || !tenant.value) return
  loading.value = true; error.value = ''
  try {
    const target = tenant.value, id = route.params.id
    const [result, info] = await Promise.all([getSite(target, id), getTunnelDomain(target)])
    if (!mounted || seq !== sequence) return
    domain.value = info.data
    site.value = result.data
    await Promise.all(kinds.map(async ({ key }) => {
      sectionErrors[key] = ''
      if (!can(key, 'read')) { records[key] = []; return }
      try { const response = await listChildren(target, id, key, offsets[key]); if (mounted && seq === sequence) records[key] = response.data || [] } catch (err) { if (mounted && seq === sequence) { records[key] = []; sectionErrors[key] = errorText(err) } }
    }))
    if (mounted && seq === sequence) snapshotReady.value = kinds.every(({ key }) => !sectionErrors[key])
  } catch (err) { if (mounted && seq === sequence) { error.value = errorText(err); site.value = null } } finally { if (mounted && seq === sequence) loading.value = false }
}
function page(kind, delta) { offsets[kind] += delta; load() }
function edit(kind, row, event) { editorInvoker = event.currentTarget; editError.value = ''; editor.value = { kind, row: row ? { ...row } : null } }
function listLocation() {
  const state = router.options.history.state?.starterTunnelList
  const valid = state?.tenant === tenant.value && Number.isInteger(state.offset) && state.offset >= 0 && state.offset <= 100000 && state.offset % 20 === 0
  return { name: 'StarterTunnel', query: { ...route.query, tenant: tenant.value }, state: { starterTunnelList: valid ? { ...state } : { tenant: tenant.value, offset: 0 } } }
}
async function cancelEdit() {
  const invoker = editorInvoker, stamp = session.capture(), target = tenant.value
  editor.value = null; editorInvoker = null
  await nextTick()
  if (mounted && session.current(stamp) && tenant.value === target) {
    const element = invoker?.isConnected && !invoker.disabled ? invoker : refreshButton.value?.$el
    element?.focus()
  }
}
async function operation(work, success, targetError = error, unknownResult) {
  const stamp = session.capture()
  if (!available.value || !snapshotReady.value || loading.value || busy.value) return
  busy.value = true; targetError.value = ''; notice.value = ''
  try { const response = await work(); if (mounted && session.current(stamp)) { await success(response, stamp); return true } } catch (err) { if (mounted && session.current(stamp)) { targetError.value = slugError(err) ? t(slugError(err)) : errorText(err); if ((!err.response || err.response.status >= 500) && unknownResult) unknownResult() } } finally { if (mounted) busy.value = false }
  return false
}
async function save(fields) {
  if (!editor.value || !available.value || !snapshotReady.value || loading.value || busy.value) return
  const { kind, row } = editor.value, target = tenant.value
  if (!can(kind, row ? 'update' : 'create', row || site.value)) return
  await operation(() => row ? updateRecord(target, kind, row, fields) : createRecord(target, kind, fields, site.value), async response => {
    editor.value = null
    notice.value = !row && kind === 'applications' && response.data?.publicHost
      ? t('tunnel.slug.created', { host: response.data.publicHost })
      : '已保存。'
    await load()
  }, editError)
}
async function remove(kind, row) {
  if (!available.value || !snapshotReady.value || loading.value || busy.value || !can(kind.key, 'delete', row)) return
  const impact = row.slug ? t('tunnel.slug.delete', { slug: row.slug }) : '相关连接和访问将停止。'
  try { await confirmAction(`确认删除${kind.label}“${row.title}”？${impact}`, `删除${kind.label}`, { type: 'warning' }); await operation(() => deleteRecord(tenant.value, kind.key, row), async () => { notice.value = '已删除。'; await load() }) } catch (err) { if (err !== 'cancel' && err !== 'close') error.value = errorText(err) }
}
async function checkStatus(row) { await operation(() => agentStatus(tenant.value, row.id), (response) => { statuses[row.id] = response.data; delete admissionUnknown[row.id] }) }
const issueLabel = row => t(row.generation === 1 ? 'tunnel.enroll.issue' : 'tunnel.enroll.rotate')
async function checkRegistration(row) {
  if (!can('agents', 'credential', row)) return
  await operation(() => registrationStatus(tenant.value, row.id), async ({ data }) => {
    notice.value = t('tunnel.enroll.record', { state: t(`tunnel.enroll.status.${data.state}`) }) + ' · ' + t('tunnel.enroll.generation', { generation: data.generation })
    if (data.agentVersion !== row.version) await load()
    const latest = records.agents.find(item => item.id === row.id)
    if (snapshotReady.value && latest?.version === data.agentVersion && latest.generation === data.generation) {
      delete registrationUnknown[row.id]
    } else registrationUnknown[row.id] = true
  })
}
async function rotate(row, event) {
  if (!available.value || !snapshotReady.value || loading.value || busy.value || registrationUnknown[row.id] || !can('agents', 'credential', row)) return
  const invoker = event.currentTarget, stamp = session.capture()
  try {
    await confirmAction(t('tunnel.enroll.confirm'), issueLabel(row), { type: 'warning' })
    if (!mounted || !session.current(stamp) || registrationUnknown[row.id] || !can('agents', 'credential', row) || !records.agents.includes(row) || !site.value.enabled || !row.enabled || domain.value.managementOnly) return
    let material
    const saved = await operation(() => rotateAgent(tenant.value, row), async ({ data }) => {
      material = data
      statuses[row.id] = { state: 'unregistered', online: false }
      await load()
    }, error, () => {
      registrationUnknown[row.id] = true
      error.value = ''
    })
    // Native dialog focus restoration needs its invoker enabled before showModal.
    // operation clears busy in finally; wait for that DOM update first.
    await nextTick()
    if (saved && mounted && session.current(stamp) && available.value && material.agentId === row.id && records.agents.some(current => current.id === row.id && current.generation === material.generation) && can('agents', 'credential', row)) materialDialog.value.show(material, invoker)
  } catch (err) { if (err !== 'cancel' && err !== 'close') error.value = errorText(err) }
}
async function revoke(row) {
  if (!available.value || !snapshotReady.value || loading.value || busy.value || registrationUnknown[row.id] || !can('agents', 'credential', row)) return
  try { await confirmAction(t('tunnel.enroll.revokeWarning'), t('tunnel.enroll.revokeTitle'), { type: 'warning' }); await operation(() => revokeAgent(tenant.value, row), async () => { notice.value = t('tunnel.enroll.revoked'); statuses[row.id] = { state: 'offline' }; await load() }) } catch (err) { if (err !== 'cancel' && err !== 'close') error.value = errorText(err) }
}
async function verify(row) {
  const current = statuses[row.id]
  if (!current?.online || admissionUnknown[row.id] || !can('agents', 'verify', row)) return
  try {
    await confirmAction('将验证此连接及站点全部启用目标，任一目标不可达则不准入。需要全集读取和探测权限；HTTP 可达不代表业务健康。', '指定验证并准入', { type: 'warning' })
    await operation(() => verifyAgent(tenant.value, row.id, { agentVersion: current.agentVersion, approvalVersion: current.approvalVersion }), async (response, stamp) => {
      const latest = await agentStatus(tenant.value, row.id)
      if (!mounted || !session.current(stamp)) return
      notice.value = response.data.state === 'admitted' ? '指定连接已验证并准入。' : `仍待验证：${response.data.code}。请在 Agent 主机运行本机诊断，修正后再显式验证。`
      statuses[row.id] = latest.data
    }, error, () => { admissionUnknown[row.id] = true })
  } catch (err) { if (err !== 'cancel' && err !== 'close') error.value = errorText(err) }
}
async function unapprove(row) {
  const current = statuses[row.id]
  if (!current?.approvalVersion || admissionUnknown[row.id] || !can('agents', 'unapprove', row)) return
  try {
    await confirmAction('撤销整个站点的配置准入，业务访问停止，管理连接和有效机器凭据保留。恢复需要重新指定验证。', '撤销准入', { type: 'warning' })
    await operation(() => unapproveAgent(tenant.value, row.id, current.approvalVersion), async (_, stamp) => { const latest = await agentStatus(tenant.value, row.id); if (mounted && session.current(stamp)) { statuses[row.id] = latest.data; notice.value = '准入已撤销，未轮换或重发凭据。' } }, error, () => { admissionUnknown[row.id] = true })
  } catch (err) { if (err !== 'cancel' && err !== 'close') error.value = errorText(err) }
}
async function diagnose(row) { if (can('applications', 'diagnostics', row)) await operation(() => diagnoseApplication(tenant.value, row.id), response => { diagnostics[row.id] = response.data }) }
async function probe(row) {
  if (!can('applications', 'probe', row)) return
  await operation(() => probeApplication(tenant.value, row), (response) => { probes[row.id] = response.data })
}
async function launch(row) {
  if (!available.value || !snapshotReady.value || loading.value || busy.value || !can('applications', 'connect', row)) return
  const popup = window.open('about:blank', '_blank')
  if (!popup) { error.value = '浏览器阻止了新窗口，请允许本站打开应用后重试。'; return }
  popup.opener = null
  let opened = false
  await operation(() => launchApplication(tenant.value, row), (response) => {
    const entry = new URL(response.data.entryURL)
    if (entry.protocol !== 'https:' || entry.host !== row.publicHost || entry.pathname !== '/_starter/entry' || entry.username || entry.password) throw new Error('应用入口与已批准的主机不匹配')
    popup.location.replace(entry.href); opened = true; notice.value = '应用已在新窗口打开。边缘应用可能要求独立登录。'
  })
  if (!opened) popup.close()
}
watch([tenant, () => route.params.id], () => { sequence++; site.value = null; records.agents = []; records.applications = []; offsets.agents = 0; offsets.applications = 0; editor.value = null; error.value = ''; notice.value = ''; for (const key of Object.keys(statuses)) delete statuses[key]; for (const key of Object.keys(probes)) delete probes[key]; for (const key of Object.keys(registrationUnknown)) delete registrationUnknown[key]; for (const key of Object.keys(admissionUnknown)) delete admissionUnknown[key]; for (const key of Object.keys(diagnostics)) delete diagnostics[key]; load() })
usePageLoader(load)
onMounted(load)
onBeforeUnmount(() => { mounted = false; sequence++ })
</script>
