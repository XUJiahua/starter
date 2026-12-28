<template>
  <PageContainer class="tunnel-page" :title="site?.title || t('tunnel.site.detail')" :description="domain.managementOnly ? t('tunnel.site.managedSite') : t('tunnel.site.siteIntro')" :notice="notice">
    <template #actions><el-button ref="refreshButton" :disabled="!available || loading || busy" @click="load">{{ t('tunnel.setup.view') }}</el-button></template>
    <RouterLink class="tunnel-back" :to="listLocation()">{{ t('tunnel.site.back') }}</RouterLink>
    <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
    <p v-if="loading && !site" role="status">{{ t('tunnel.site.refreshed') }}</p>
    <p v-if="domain.managementOnly" class="tunnel-notice" role="status">{{ t('tunnel.management') }}</p>
    <template v-if="site">
      <RouterLink :to="{ name: 'StarterTunnelOnboarding', query: { tenant, site: site.id } }">{{ t('tunnel.site.addApp') }}</RouterLink>
      <dl class="tunnel-summary"><dt>{{ t('tunnel.site.siteStatus') }}</dt><dd>{{ site.enabled ? t('tunnel.setup.enabled') : t('tunnel.setup.unavailable') }}</dd><dt>{{ t('tunnel.setup.identifier') }}</dt><dd><EntityId :value="site.id" :reveal-label="t('identity.common.viewId')" /></dd><dt>{{ t('tunnel.site.owner') }}</dt><dd><EntityId :value="site.ownerId" :reveal-label="t('identity.common.viewId')" /></dd><dt>{{ t('tunnel.setup.version') }}</dt><dd>{{ site.version }}</dd></dl>
      <RecordEditor v-if="editor" :key="`${editor.kind}-${editor.row?.id || 'new'}`" :kind="editor.kind" :suffix="domain.suffix" :row="editor.row" :available="available && snapshotReady && !loading && can(editor.kind, editor.row ? 'update' : 'create', editor.row || site)" :busy="busy" :error="editError" @save="save" @cancel="cancelEdit" />
      <section v-for="kind in kinds" :key="kind.key" class="tunnel-section" :aria-labelledby="`${sectionId}-${kind.key}`">
        <header class="tunnel-section-heading"><div><h2 :id="`${sectionId}-${kind.key}`">{{ kind.title }}</h2><p v-if="!domain.managementOnly" class="tunnel-help">{{ kind.help }}</p></div><el-button v-if="can(kind.key, 'create', site)" type="primary" :disabled="!available || !snapshotReady || loading || busy || !!editor || !site.enabled || (kind.key === 'agents' && records.agents.length > 0)" @click="edit(kind.key, null, $event)">{{ t('tunnel.site.new', { kind: kind.label }) }}</el-button></header>
        <p v-if="!can(kind.key, 'read')">{{ t('tunnel.site.sectionDenied', { kind: kind.title }) }}</p>
        <p v-else-if="sectionErrors[kind.key]" role="alert">{{ sectionErrors[kind.key] }}</p>
        <p v-else-if="!loading && !records[kind.key].length">{{ t('tunnel.site.empty', { kind: kind.label }) }}</p>
        <ul v-if="can(kind.key, 'read') && records[kind.key].length" class="tunnel-list" role="list" :aria-label="kind.title">
          <li v-for="row in records[kind.key]" :key="row.id" class="tunnel-card">
            <header><h3>{{ row.title }}</h3><StatusBadge :tone="row.enabled ? 'success' : 'neutral'" :label="row.enabled ? (domain.managementOnly ? t('tunnel.site.enabledOnFile') : t('tunnel.setup.enabled')) : t('tunnel.setup.unavailable')" /></header>
            <dl>
              <dt>{{ t('tunnel.setup.identifier') }}</dt><dd><EntityId :value="row.id" :reveal-label="t('identity.common.viewId')" /></dd><dt>{{ t('tunnel.setup.version') }}</dt><dd>{{ row.version }}</dd>
              <template v-if="kind.key === 'agents'"><dt>{{ t('tunnel.setup.generation') }}</dt><dd>{{ row.generation }}</dd><template v-if="!domain.managementOnly"><dt>{{ t('tunnel.setup.deviceStatus') }}</dt><dd>{{ statusText(statuses[row.id]?.state) }}</dd></template></template>
              <template v-else><dt>{{ domain.managementOnly ? t('tunnel.site.reserved') : t('tunnel.site.entry') }}</dt><dd>{{ row.publicHost }}</dd><dt>{{ t('tunnel.site.target') }}</dt><dd>{{ row.targetURL }}</dd><template v-if="!domain.managementOnly"><dt>{{ t('tunnel.site.lastProbe') }}</dt><dd>{{ probeText(probes[row.id]) }}</dd></template><template v-if="probes[row.id]?.requestId"><dt>{{ t('tunnel.setup.reference') }}</dt><dd><EntityId :value="probes[row.id].requestId" :reveal-label="t('identity.common.viewId')" /></dd></template></template>
            </dl>
            <p v-if="kind.key === 'agents' && registrationUnknown[row.id]" role="status">{{ t(registrationUnknown[row.id]) }}</p>
            <p v-else-if="kind.key === 'agents' && !domain.managementOnly && blockedReason(row)" class="tunnel-help">{{ t(blockedReason(row)) }}</p>
            <p v-else-if="kind.key === 'agents' && statuses[row.id]?.state === 'offline'" class="tunnel-help">{{ t('tunnel.setup.offlineAction') }}</p>
            <p v-else-if="kind.key === 'agents' && statuses[row.id]?.state === 'pending' && !admissionUnknown[row.id]" class="tunnel-help">{{ t(can('agents', 'verify', row) ? 'tunnel.setup.verifyNext' : 'tunnel.setup.verifyHandoff') }}</p>
            <p v-if="kind.key === 'agents' && admissionUnknown[row.id]" role="status">{{ t('tunnel.setup.unconfirmedVerification') }}</p>
            <div v-if="kind.key === 'applications' && diagnostics[row.id]" role="status">
              {{ diagnostics[row.id].code }} / {{ diagnostics[row.id].stage }} · {{ t('tunnel.site.diagnosticResult') }}
              <EntityId :value="diagnostics[row.id].requestId" :reveal-label="t('tunnel.setup.reference')" />
            </div>
            <div class="tunnel-actions">
              <template v-if="kind.key === 'agents' && !domain.managementOnly">
                <el-button :disabled="!available || !snapshotReady || loading || busy" @click="checkStatus(row)">{{ t('tunnel.setup.checkStatus') }}</el-button>
                <el-button v-if="can('agents', 'verify', row)" :disabled="!available || !snapshotReady || loading || busy || !!editor || !statuses[row.id]?.online || admissionUnknown[row.id]" @click="verify(row)">{{ t('tunnel.setup.verify') }}</el-button>
                <el-button v-if="can('agents', 'unapprove', row)" :disabled="!available || !snapshotReady || loading || busy || !!editor || !statuses[row.id]?.approvalVersion || admissionUnknown[row.id]" @click="unapprove(row)">{{ t('tunnel.setup.withdraw') }}</el-button>
                <el-button v-if="can('agents', 'credential', row)" :disabled="!available || !snapshotReady || loading || busy || !!editor || !!blockedReason(row) || !site.enabled || !row.enabled || registrationUnknown[row.id]" @click="rotate(row, $event)">{{ issueLabel(row) }}</el-button>
                <el-button v-if="can('agents', 'credential', row)" :disabled="!available || !snapshotReady || loading || busy || !!editor" @click="checkRegistration(row)">{{ t('tunnel.enroll.check') }}</el-button>
                <el-button v-if="can('agents', 'credential', row)" type="danger" plain :disabled="!available || !snapshotReady || loading || busy || !!editor || registrationUnknown[row.id]" @click="revoke(row)">{{ t('tunnel.enroll.revoke') }}</el-button>
              </template>
              <template v-else-if="!domain.managementOnly">
                <el-button v-if="can('applications', 'connect', row)" type="primary" :disabled="!available || !snapshotReady || loading || busy || !!editor || !site.enabled || !row.enabled" @click="launch(row)">{{ t('tunnel.setup.open') }}</el-button>
                <el-button v-if="can('applications', 'diagnostics', row)" :disabled="!available || !snapshotReady || loading || busy" @click="diagnose(row)">{{ t('tunnel.setup.diagnose') }}</el-button>
                <el-button v-if="can('applications', 'probe', row)" :disabled="!available || !snapshotReady || loading || busy || !site.enabled || !row.enabled" @click="probe(row)">{{ t('tunnel.site.probe') }}</el-button>
              </template>
              <el-button v-if="can(kind.key, 'update', row)" :disabled="!available || !snapshotReady || loading || busy || !!editor" @click="edit(kind.key, row, $event)">{{ t('tunnel.site.edit', { kind: kind.label }) }}</el-button>
              <el-button v-if="can(kind.key, 'delete', row)" type="danger" plain :disabled="!available || !snapshotReady || loading || busy || !!editor" @click="remove(kind, row)">{{ t('tunnel.site.delete', { kind: kind.label }) }}</el-button>
            </div>
          </li>
        </ul>
        <div v-if="can(kind.key, 'read')" class="tunnel-actions tunnel-pagination" :aria-label="t('tunnel.site.pages', { title: kind.title })"><el-button :disabled="!available || !snapshotReady || loading || busy || !!editor || offsets[kind.key] === 0" @click="page(kind.key, -20)">{{ t('tunnel.site.previous') }}</el-button><span>{{ t('tunnel.site.page', { n: offsets[kind.key] / 20 + 1 }) }}</span><el-button :disabled="!available || !snapshotReady || loading || busy || !!editor || records[kind.key].length < 20 || offsets[kind.key] >= 100000" @click="page(kind.key, 20)">{{ t('tunnel.site.next') }}</el-button></div>
      </section>
    </template>
    <EnrollmentDialog ref="materialDialog" @checked="registrationChecked" />
  </PageContainer>
</template>
<script setup>
import StatusBadge from '@/components/starter/StatusBadge.vue'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useId, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import PageContainer from '@/components/starter/PageContainer.vue'
import EntityId from '@/components/starter/EntityId.vue'
import { canAct } from '@/starter/permissions'
import { session } from '@/starter/session'
import { confirmAction, errorText, usePageContext, usePageLoader } from '@/starter/page'
import { t } from '@/starter/locale'
import { matchesIssuance, registrationBlock } from '@/starter/tunnel-install'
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
const kinds = computed(() => [ { key: 'agents', title: t('tunnel.setup.devices'), label: t('tunnel.setup.device'), help: t('tunnel.setup.deviceHelp') }, { key: 'applications', title: t('tunnel.setup.apps'), label: t('tunnel.setup.app'), help: t('tunnel.setup.appHelp') } ])
let mounted = true, sequence = 0
const can = (kind, action, row) => canAct('tunnel', `${kind}.${action}`, row)
const statusText = (state) => ({ online: t('tunnel.setup.onlineSite'), admitted: t('tunnel.setup.admittedSite'), pending: t('tunnel.setup.pendingSite'), recovering: t('tunnel.setup.recoveringSite'), offline: t('tunnel.setup.offline'), unregistered: t('tunnel.setup.unregisteredSite'), disabled: t('tunnel.setup.disabled'), site_disabled: t('tunnel.setup.disabledSite') })[state] || t('tunnel.setup.notChecked')
const probeText = (value) => !value ? t('tunnel.site.none') : value.reachable ? t('tunnel.site.reachable') : value.online ? t('tunnel.site.unreachable') : t('tunnel.site.offline')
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
    await Promise.all(kinds.value.map(async ({ key }) => {
      sectionErrors[key] = ''
      if (!can(key, 'read')) { records[key] = []; return }
      try { const response = await listChildren(target, id, key, offsets[key]); if (mounted && seq === sequence) records[key] = response.data || [] } catch (err) { if (mounted && seq === sequence) { records[key] = []; sectionErrors[key] = errorText(err) } }
    }))
    if (mounted && seq === sequence) {
      for (const [agentId, status] of Object.entries(statuses)) {
        const row = records.agents.find(item => item.id === agentId)
        if (!row || !row.enabled || !site.value.enabled || row.version !== status.agentVersion || registrationBlock({ status })) delete statuses[agentId]
      }
      snapshotReady.value = kinds.value.every(({ key }) => !sectionErrors[key])
    }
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
      : t('tunnel.site.saved')
    await load()
  }, editError)
}
const confirmOptions = () => ({ type: 'warning', confirmButtonText: t('tunnel.site.ok'), cancelButtonText: t('tunnel.site.cancel') })
async function remove(kind, row) {
  if (!available.value || !snapshotReady.value || loading.value || busy.value || !can(kind.key, 'delete', row)) return
  const impact = row.slug ? t('tunnel.slug.delete', { slug: row.slug }) : t('tunnel.site.deleteImpact')
  try { await confirmAction(t('tunnel.site.confirmDelete', { kind: kind.label, name: row.title, impact }), t('tunnel.site.delete', { kind: kind.label }), confirmOptions()); await operation(() => deleteRecord(tenant.value, kind.key, row), async () => { notice.value = t('tunnel.site.deleted'); await load() }) } catch (err) { if (err !== 'cancel' && err !== 'close') error.value = errorText(err) }
}
async function checkStatus(row) { await operation(() => agentStatus(tenant.value, row.id), (response) => { statuses[row.id] = response.data; delete admissionUnknown[row.id] }) }
const blockedReason = agent => registrationBlock({ site: site.value, agent, status: statuses[agent.id] })
const issueLabel = row => t(row.generation === 1 ? 'tunnel.enroll.issue' : 'tunnel.enroll.rotate')
function requireRegistrationCheck(agentId, reason) {
  registrationUnknown[agentId] = reason
  delete statuses[agentId]
}
async function registrationChecked(data, agentId) {
  const row = records.agents.find(item => item.id === agentId)
  if (!row || !can('agents', 'credential', row)) return
  const matches = item => item && item.version === data.agentVersion && item.generation === data.generation &&
    item.enabled === data.agentEnabled && site.value?.enabled === data.siteEnabled
  // Consuming a code advances the device version, but preserves the generation.
  // Reconcile the row read with this explicit check before allowing other writes.
  if (!matches(row)) {
    const stamp = session.capture()
    requireRegistrationCheck(agentId, 'tunnel.onboard.refreshRegistration')
    await load()
    if (!mounted || !session.current(stamp)) return
  }
  const latest = records.agents.find(item => item.id === agentId)
  if (!snapshotReady.value || !matches(latest) || !can('agents', 'credential', latest)) {
    requireRegistrationCheck(agentId, 'tunnel.onboard.refreshRegistration')
    return
  }
  delete registrationUnknown[agentId]
  if (statuses[agentId]?.agentVersion !== data.agentVersion) delete statuses[agentId]
  notice.value = t('tunnel.enroll.record', { state: t(`tunnel.enroll.status.${data.state}`) }) + ' · ' + t('tunnel.enroll.generation', { generation: data.generation })
  if (data.state === 'registered' && !blockedReason(latest)) notice.value += ' · ' + t('tunnel.setup.serviceStored')
}
async function checkRegistration(row) {
  if (!can('agents', 'credential', row)) return
  await operation(() => registrationStatus(tenant.value, row.id), ({ data }) => registrationChecked(data, row.id))
}
async function rotate(row, event) {
  if (blockedReason(row) || !available.value || !snapshotReady.value || loading.value || busy.value || registrationUnknown[row.id] || !can('agents', 'credential', row)) return
  const invoker = event.currentTarget, stamp = session.capture()
  try {
    await confirmAction(t('tunnel.enroll.confirm'), issueLabel(row), confirmOptions())
    if (!mounted || !session.current(stamp) || registrationUnknown[row.id] || !can('agents', 'credential', row) || !records.agents.includes(row) || blockedReason(row) || !site.value.enabled || !row.enabled || domain.value.managementOnly) return
    let material
    const saved = await operation(() => rotateAgent(tenant.value, row), async ({ data }) => {
      if (!matchesIssuance(data, {
        tenantId: tenant.value, agentId: row.id, siteId: site.value.id, version: row.version
      }) || data.generation !== row.generation + 1) {
        requireRegistrationCheck(row.id, 'tunnel.enroll.unknown')
        error.value = t('tunnel.setup.wrongIssuance')
        return
      }
      material = data
      statuses[row.id] = { state: 'unregistered', online: false, agentVersion: data.version }
      await load()
    }, error, () => {
      requireRegistrationCheck(row.id, 'tunnel.enroll.unknown')
      error.value = ''
    })
    // Native dialog focus restoration needs its invoker enabled before showModal.
    // operation clears busy in finally; wait for that DOM update first.
    await nextTick()
    if (!saved || !material || !mounted || !session.current(stamp) || !available.value) return
    const current = records.agents.find(item => item.id === row.id)
    if (snapshotReady.value && current?.enabled && site.value?.enabled && !domain.value.managementOnly &&
        material.siteId === site.value.id && current.version === material.version &&
        current.generation === material.generation && can('agents', 'credential', current)) {
      materialDialog.value.show(material, invoker)
    } else requireRegistrationCheck(row.id, 'tunnel.enroll.unknown')
  } catch (err) { if (err !== 'cancel' && err !== 'close') error.value = errorText(err) }
}
async function revoke(row) {
  if (!available.value || !snapshotReady.value || loading.value || busy.value || registrationUnknown[row.id] || !can('agents', 'credential', row)) return
  const stamp = session.capture()
  try {
    await confirmAction(t('tunnel.enroll.revokeWarning'), t('tunnel.enroll.revokeTitle'), confirmOptions())
    if (!mounted || !session.current(stamp) || registrationUnknown[row.id] || !can('agents', 'credential', row) || !records.agents.includes(row) || domain.value.managementOnly) return
    await operation(() => revokeAgent(tenant.value, row), async () => {
      notice.value = t('tunnel.enroll.revoked')
      delete statuses[row.id]
      await load()
    }, error, () => {
      requireRegistrationCheck(row.id, 'tunnel.onboard.revokePending')
      error.value = ''
    })
  } catch (err) { if (err !== 'cancel' && err !== 'close') error.value = errorText(err) }
}
async function verify(row) {
  const current = statuses[row.id]
  if (!current?.online || admissionUnknown[row.id] || !can('agents', 'verify', row)) return
  try {
    await confirmAction(t('tunnel.site.confirmVerify'), t('tunnel.setup.verify'), confirmOptions())
    await operation(() => verifyAgent(tenant.value, row.id, { agentVersion: current.agentVersion, approvalVersion: current.approvalVersion }), async (response, stamp) => {
      const latest = await agentStatus(tenant.value, row.id)
      if (!mounted || !session.current(stamp)) return
      notice.value = response.data.state === 'admitted' ? t('tunnel.site.verified') : t('tunnel.site.pending', { code: response.data.code })
      statuses[row.id] = latest.data
    }, error, () => { admissionUnknown[row.id] = true })
  } catch (err) { if (err !== 'cancel' && err !== 'close') error.value = errorText(err) }
}
async function unapprove(row) {
  const current = statuses[row.id]
  if (!current?.approvalVersion || admissionUnknown[row.id] || !can('agents', 'unapprove', row)) return
  try {
    await confirmAction(t('tunnel.site.confirmWithdraw'), t('tunnel.setup.withdraw'), confirmOptions())
    await operation(() => unapproveAgent(tenant.value, row.id, current.approvalVersion), async (_, stamp) => { const latest = await agentStatus(tenant.value, row.id); if (mounted && session.current(stamp)) { statuses[row.id] = latest.data; notice.value = t('tunnel.site.withdrawn') } }, error, () => { admissionUnknown[row.id] = true })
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
  if (!popup) { error.value = t('tunnel.site.popupBlocked'); return }
  popup.opener = null
  let opened = false
  await operation(() => launchApplication(tenant.value, row), (response) => {
    const entry = new URL(response.data.entryURL)
    if (entry.protocol !== 'https:' || entry.host !== row.publicHost || entry.pathname !== '/_starter/entry' || entry.username || entry.password) throw new Error(t('tunnel.site.mismatch'))
    popup.location.replace(entry.href); opened = true; notice.value = t('tunnel.site.opened')
  })
  if (!opened) popup.close()
}
watch([tenant, () => route.params.id], () => { sequence++; site.value = null; records.agents = []; records.applications = []; offsets.agents = 0; offsets.applications = 0; editor.value = null; error.value = ''; notice.value = ''; for (const key of Object.keys(statuses)) delete statuses[key]; for (const key of Object.keys(probes)) delete probes[key]; for (const key of Object.keys(registrationUnknown)) delete registrationUnknown[key]; for (const key of Object.keys(admissionUnknown)) delete admissionUnknown[key]; for (const key of Object.keys(diagnostics)) delete diagnostics[key]; load() })
usePageLoader(load)
onMounted(load)
onBeforeUnmount(() => { mounted = false; sequence++ })
</script>
