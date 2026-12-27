<template>
  <PageContainer class="tunnel-page tunnel-onboarding-page" :title="saved ? saved.application.title : '接入内网应用'" :description="saved ? t('tunnel.site.space', { tenant }) : `当前空间：${tenant} · 选择业务入口和接入位置。`" :notice="notice">
    <template #actions><StatusBadge v-if="saved && domain.managementOnly" :label="t('identity.modules.management')" tone="warning" />
      <StatusBadge v-else-if="saved" :label="unknown ? t('tunnel.setup.unknownState') : connectionView.label" :tone="unknown ? 'warning' : connectionView.tone" /></template>
    <RouterLink class="tunnel-back" :to="{ name: 'StarterTunnel', query: { tenant } }">{{ t('tunnel.site.backToSites') }}</RouterLink>
    <p v-if="!readable">当前权限不能读取应用接入记录。需要站点、设备和应用的读取权限。</p>
    <p v-else-if="loading && !initialized" role="status">{{ t('tunnel.site.checkingSaved') }}</p>
    <template v-else>
      <p v-if="loading" class="tunnel-help" role="status">{{ t('tunnel.site.checkingSaved') }}</p>
      <p v-if="error && !editing" ref="errorSummary" class="tunnel-notice is-error" role="alert" tabindex="-1">{{ error }}</p>
      <div v-if="unknown && !editing" class="tunnel-notice" role="status"><p>保存结果尚不明确。请先核对原请求；不会自动重放写入或生成新注册材料。</p><el-button v-if="saved" :disabled="busy || !available" @click="reloadSaved">{{ t('tunnel.site.checkSaved') }}</el-button></div>
      <div v-if="!saved && conflict" class="tunnel-notice" role="status"><p>保存发生冲突，输入仍保留。请显式核对原请求、业务入口与接入位置，再决定是否保存。</p><RouterLink v-if="confirmedRequest" :to="{ name: 'StarterTunnelOnboarding', query: { tenant, setup: confirmedRequest } }">打开原请求已保存的接入</RouterLink></div>
      <p v-if="domain.managementOnly" class="tunnel-notice" role="status">{{ t('tunnel.management') }}</p>
      <p v-if="!saved && !domain.suffix && !entries.length && !error">当前没有可用入口。请联系平台管理员核对应用域名。</p>
      <form v-if="!saved && (domain.suffix || entries.length)" ref="form" class="tunnel-editor tunnel-create" method="post" :action="formAction" :aria-labelledby="`${id}-form-title`" @submit.prevent="submit">
        <h2 :id="`${id}-form-title`">保存应用接入</h2>
        <fieldset :disabled="busy || !available || unknown"><legend>应用与接入位置</legend>
          <div class="tunnel-field"><label :for="`${id}-title`">应用名称（必填）</label><el-input :id="`${id}-title`" v-model="fields.title" name="title" required maxlength="200" /></div>
          <div class="tunnel-field"><label :for="`${id}-target`">内网应用地址（必填）</label><el-input :id="`${id}-target`" v-model="fields.targetURL" name="targetURL" type="url" required maxlength="2048" autocorrect="off" autocapitalize="none" :spellcheck="false" :aria-describedby="`${id}-target-help`" /><small :id="`${id}-target-help`">仅填写 HTTP/HTTPS origin，不含路径或尾斜杠。HTTPS 校验证书；HTTP 的内网一段为明文。保存不会扩大 Agent 本机 ACL。</small></div>
          <ApplicationSlug v-if="domain.suffix" v-model="fields.slug" :suffix="domain.suffix" />
          <div v-else class="tunnel-field"><label :for="`${id}-entry`">已批准业务入口（必填）</label><select :id="`${id}-entry`" v-model="fields.entryId" name="entryId" required><option value="" disabled>选择业务入口</option><option v-for="entry in entries" :key="entry.id" :value="entry.id" :disabled="usedEntries.has(entry.id)">{{ entry.publicHost }} · {{ usedEntries.has(entry.id) ? '已接入' : entry.profile === 'example-shared-v1' ? '共享事项应用' : '独立网站' }}</option></select><small>入口由部署人员批准。已标出最近接入使用的入口，保存时会再次检查占用情况。</small></div>
          <div class="tunnel-field"><label :for="`${id}-site`">{{ t('tunnel.site.place') }}</label><select :id="`${id}-site`" v-model="fields.siteId" name="siteId" @change="selectSite"><option value="">{{ domain.managementOnly ? '新位置' : '新位置（需在主机安装）' }}</option><option v-for="site in sites" :key="site.id" :value="site.id">已有：{{ site.title }}</option></select></div>
          <p v-if="sharedEntry" class="tunnel-help">共享入口仅支持已审核的事项应用。请选择{{ approvedPlace ? '“' + approvedPlace.title + '”' : '部署人员批准的已有位置' }}，并填写该位置批准的完整内网地址。</p>
          <p v-else-if="domain.managementOnly && !fields.siteId" class="tunnel-help">新位置会同时保存站点和设备记录，暂不注册设备。</p>
          <p v-else-if="!fields.siteId" class="tunnel-help">首次接入将创建站点和设备，需主机管理员安装并注册 Agent。已有在线设备？选择它所在的位置即可复用，保存后仍需验证。</p>
          <p v-else class="tunnel-help">{{ selectedAgent ? `复用已有设备：${selectedAgent.title}` : '此站点没有设备，将按独立创建设备权限创建。' }}</p>
          <p v-if="fields.siteId && sites.length >= 20" class="tunnel-help">此处显示首批站点与当前已选草稿；也可在站点详情从“在此站点接入应用”进入。</p>
        </fieldset>
        <p v-if="!writable" role="status">当前权限只允许查看。创建新位置、设备或修改应用需要分别获得对应权限。</p>
        <div class="tunnel-actions"><el-button native-type="submit" type="primary" :disabled="!writable || !available || busy || unknown || conflict || Boolean(sharedEntry && fields.siteId !== sharedEntry.approvedSiteId)" :loading="busy">保存接入配置</el-button></div>
      </form>
      <details v-if="requestId && !saved" class="tunnel-request" :open="unknown || conflict">
        <summary>保存结果不明确？核对接入请求</summary>
        <div class="tunnel-actions"><EntityId :value="requestId" /><el-button :disabled="busy || !available" @click="recover">{{ conflict ? '核对原请求与接入位置' : '核对原请求' }}</el-button></div>
      </details>
      <OnboardingSteps v-if="saved" :key="String(domain.managementOnly)" :management-only="domain.managementOnly" ref="installation" :setup="saved" :blocked="busy || unknown || dirty" :setup-unknown="unknown" @dirty="installationDirty = $event" @state="connectionView = $event">
        <template #summary><aside class="tunnel-card tunnel-config-summary" :aria-label="t('tunnel.site.summary')">
          <header><h2>{{ t('tunnel.site.configuration') }}</h2><el-button ref="editInvoker" native-type="button" text :disabled="busy || !available || connectionView.busy" @click="openEditor">{{ t('tunnel.site.editConfig') }}</el-button></header>
          <dl><dt>{{ t('tunnel.site.place') }}</dt><dd>{{ saved.site.title }}</dd><dt>{{ t('tunnel.site.appTarget') }}</dt><dd><code>{{ saved.application.targetURL }}</code></dd><dt>{{ domain.suffix ? t('tunnel.site.appAddress') : t('tunnel.site.allowed') }}</dt><dd><code>{{ saved.application.publicHost }}</code></dd><dt>{{ t('tunnel.site.agent') }}</dt><dd>{{ saved.agent.title }}</dd></dl>
          <RouterLink v-if="domain.managementOnly" :to="{ name: 'StarterTunnelSite', params: { id: saved.site.id }, query: { tenant } }">{{ t('tunnel.site.viewSite') }}</RouterLink>
          <p v-else class="tunnel-help">{{ t('tunnel.site.appAuth') }}</p>
          <el-button v-if="!editing && !unknown" native-type="button" text :disabled="busy || !available" @click="reloadSaved">{{ t('tunnel.site.checkSaved') }}</el-button>
        </aside></template>
      </OnboardingSteps>
      <section v-if="!saved && recent.length" class="tunnel-section" :aria-labelledby="`${id}-recent`"><h2 :id="`${id}-recent`">最近保存的接入</h2><ul class="tunnel-list"><li v-for="row in recent" :key="row.id"><RouterLink :to="{ name: 'StarterTunnelOnboarding', query: { tenant, setup: row.id } }"><strong>{{ row.applicationTitle }}</strong><br>{{ row.siteTitle }}</RouterLink><EntityId :value="row.applicationId" /></li></ul></section>
    </template>
    <el-drawer v-model="editing" append-to-body destroy-on-close class="starter-application starter-record-editor tunnel-page tunnel-setup-drawer" size="min(36rem, 100vw)" title="修改接入配置" :close-on-click-modal="false" :close-on-press-escape="!busy" :show-close="!busy" :before-close="beforeEditorClose" @opened="focusEditor" @closed="returnEditorFocus">
      <div v-if="!available" class="tunnel-notice" role="status"><p>{{ contextError || '权限暂不可核对，输入仍保留。刷新权限后再核对操作结果。' }}</p><el-button native-type="button" :disabled="busy" @click="recoverContext">刷新权限</el-button></div>
      <p v-if="error" ref="errorSummary" class="tunnel-notice is-error" role="alert" tabindex="-1">{{ error }}</p>
      <div v-if="unknown || conflict" class="tunnel-notice" role="status"><p>{{ unknown ? '保存结果尚不明确。先重新读取当前版本核对，不会再次提交原修改。' : '服务器版本已变化。输入仍保留，请先核对当前版本。' }}</p></div>
      <form v-if="saved" ref="form" class="tunnel-setup-edit-form" method="post" :action="formAction" @submit.prevent="submit">
        <fieldset :disabled="busy || !available || unknown"><legend>应用配置</legend>
          <div class="tunnel-field"><label :for="`${id}-edit-title`">应用名称（必填）</label><el-input :id="`${id}-edit-title`" v-model="fields.title" name="title" required maxlength="200" /></div>
          <div class="tunnel-field"><label :for="`${id}-edit-target`">内网应用地址（必填）</label><el-input :id="`${id}-edit-target`" v-model="fields.targetURL" name="targetURL" type="url" :readonly="saved.application.shared" required maxlength="2048" autocorrect="off" autocapitalize="none" :spellcheck="false" /><small v-if="saved.application.shared">共享目标由部署人员离线批准，此处仅可改名。</small><small v-else>{{ t('tunnel.setup.targetChanges') }} {{ t('tunnel.site.renamed') }}</small></div>
        </fieldset><p v-if="!writable">当前权限只允许查看；修改需要应用更新权限。</p>
        <el-button native-type="button" text :disabled="busy || !available" @click="reloadSaved">{{ t('tunnel.site.checkSaved') }}</el-button>
        <button type="submit" hidden tabindex="-1" aria-hidden="true" :disabled="!writable || !available || busy || unknown || conflict" />
      </form>
      <template #footer><div class="tunnel-actions tunnel-drawer-actions"><el-button native-type="button" :disabled="busy" @click="beforeEditorClose(() => { editing = false })">{{ t('tunnel.site.cancel') }}</el-button><el-button native-type="button" type="primary" :disabled="!writable || !available || busy || unknown || conflict" :loading="busy" @click="form?.requestSubmit()">保存应用修改</el-button></div></template>
    </el-drawer>
  </PageContainer>
</template>
<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useId, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import PageContainer from '@/components/starter/PageContainer.vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import { useModalPause, discardOptions } from '@/starter/presentation'
import EntityId from '@/components/starter/EntityId.vue'
import { canAct } from '@/starter/permissions'
import { usePageContext, usePageLoader, useDirty, errorText, confirmAction } from '@/starter/page'
import { session } from '@/starter/session'
import { refreshContext } from '@/starter/context'
import { t } from '@/starter/locale'
import { slugError } from '@/starter/tunnel-domain'
import ApplicationSlug from './ApplicationSlug.vue'
import { getTunnelDomain, listEntries, listSetups, listSites, listChildren, getSite, getSetup, confirmSetup, saveSetup, editSetup } from '@/api/starter/tunnel'
import './tunnel.css'
import OnboardingSteps from './OnboardingSteps.vue'
const { tenant, principal, available, contextError } = usePageContext(), route = useRoute(), router = useRouter(), id = useId()
const loading = ref(true), initialized = ref(false), busy = ref(false), unknown = ref(false), error = ref(''), notice = ref(''), errorSummary = ref(null), form = ref(null)
const domain = ref({})
const entries = ref([]), sites = ref([]), recent = ref([]), saved = ref(null), selectedAgent = ref(null), requestId = ref(''), confirmedRequest = ref('')
const usedEntries = computed(() => new Set(recent.value.map(row => row.entryId)))
const fields = reactive({ slug: '', title: '', targetURL: '', entryId: '', siteId: '' })
const sharedEntry = computed(() => entries.value.find(entry => entry.id === fields.entryId && entry.profile === 'example-shared-v1'))
const approvedPlace = computed(() => sites.value.find(site => site.id === sharedEntry.value?.approvedSiteId))
let mounted = true, sequence = 0, revision = 0, operation = null
const baseline = ref(JSON.stringify(fields)), dirty = computed(() => JSON.stringify(fields) !== baseline.value)
const installationDirty = ref(false)
const installation = ref(null), editing = ref(false), editInvoker = ref(null), conflict = ref(false)
const connectionView = ref({ label: '正在核对', tone: 'neutral', busy: false })
useModalPause(editing)
async function openEditor() { if (!saved.value || busy.value || !available.value || connectionView.value.busy) return; editing.value = true; await nextTick(); focusEditor() }
async function recoverContext() {
  const stamp = session.capture()
  try { await refreshContext() } catch (err) { if (mounted && session.current(stamp)) error.value = errorText(err) }
}
function focusEditor() { if (!form.value?.contains(document.activeElement)) document.getElementById(`${id}-edit-title`)?.focus() }
function returnEditorFocus() { editInvoker.value?.$el?.focus() }
async function beforeEditorClose(done) {
  if (busy.value) return
  const stamp = session.capture()
  if (dirty.value) {
    try { await confirmAction('关闭将放弃未保存的配置修改。', '放弃未保存的修改？', discardOptions({ confirmButtonText: '放弃修改', cancelButtonText: '继续编辑' })) }
    catch { if (session.current(stamp)) focusEditor(); return }
    if (!session.current(stamp)) return
    fields.title = saved.value.application.title; fields.targetURL = saved.value.application.targetURL; baseline.value = JSON.stringify(fields)
  }
  done()
}
const readable = computed(() => ['sites', 'agents', 'applications'].every(kind => canAct('tunnel', `${kind}.read`)))
const writable = computed(() => saved.value ? canAct('tunnel', 'applications.update', saved.value.application) : canAct('tunnel', 'applications.create') && (fields.siteId || canAct('tunnel', 'sites.create')) && (selectedAgent.value || canAct('tunnel', 'agents.create')))
const formAction = computed(() => `/api/starter/tenants/${encodeURIComponent(tenant.value)}/tunnel/setups${saved.value ? `/${saved.value.setup.id}` : ''}`)
useDirty(() => (!busy.value && dirty.value) || installationDirty.value)
const current = (seq, stamp) => mounted && seq === sequence && session.current(stamp)
// Reads supersede reads. An operation owns its lock independently, so an
// ordinary permission refresh cannot strand it or release a different action.
function beginOperation() {
  if (!available.value || busy.value) return null
  const own = { stamp: session.capture() }; operation = own; revision++; busy.value = true
  return own
}
const ownsOperation = own => !!own && mounted && operation === own && session.current(own.stamp)
function finishOperation(own) { if (operation === own) { operation = null; if (mounted) busy.value = false } }
function accept(value) { revision++; saved.value = value; fields.title = value.application.title; fields.targetURL = value.application.targetURL; fields.siteId = value.site.id; fields.entryId = value.application.entryId; selectedAgent.value = value.agent; unknown.value = false; conflict.value = false; confirmedRequest.value = ''; baseline.value = JSON.stringify(fields) }
async function load() {
  const seq = ++sequence, stamp = session.capture(), observedRevision = revision, draft = JSON.stringify(fields), initial = !initialized.value
  if (!available.value || !readable.value) { loading.value = false; return }
  loading.value = true; error.value = ''
  try {
    const [info, approved, places, history] = await Promise.all([getTunnelDomain(tenant.value), listEntries(tenant.value), listSites(tenant.value), listSetups(tenant.value)])
    if (!current(seq, stamp)) return
    // Preserve the already-authorized selected row as draft, even when UUID
    // pagination moves it beyond the first page. Save still rechecks its version.
    const selectedPlace = sites.value.find(site => site.id === fields.siteId)
    domain.value = info.data; entries.value = approved.data; sites.value = places.data; recent.value = history.data
    if (!saved.value && selectedPlace && !sites.value.some(site => site.id === selectedPlace.id)) sites.value.push(selectedPlace)
    // Background refresh updates the catalogue/list, never an existing editor
    // or an in-flight action. Initial/unknown-create confirmation may adopt a
    // record only if no newer action or user edit has occurred since this read.
    const canAdopt = () => current(seq, stamp) && !operation && !saved.value && revision === observedRevision && JSON.stringify(fields) === draft && (!dirty.value || unknown.value)
    if (canAdopt() && route.query.setup) { const found = await getSetup(tenant.value, route.query.setup); if (canAdopt()) accept(found.data) }
    else if (!saved.value && route.query.request) { requestId.value = route.query.request; if (canAdopt()) { try { const found = await confirmSetup(tenant.value, requestId.value); if (canAdopt()) accept(found.data) } catch (err) { if (err.response?.status !== 404) throw err } } }
    if (!current(seq, stamp)) return
    if (initial && !saved.value && route.query.site && revision === observedRevision && JSON.stringify(fields) === draft) { const place = (await getSite(tenant.value, route.query.site)).data; if (!current(seq, stamp) || revision !== observedRevision || JSON.stringify(fields) !== draft) return; if (!sites.value.some(s => s.id === place.id)) sites.value.push(place); fields.siteId = place.id; await selectSite() }
  } catch (err) { if (current(seq, stamp)) error.value = errorText(err) } finally { if (current(seq, stamp)) { loading.value = false; initialized.value = true } }
}
async function selectSite() {
  if (!available.value || busy.value) return
  const place = fields.siteId
  selectedAgent.value = null
  if (!place) return
  const own = beginOperation()
  try { const found = await listChildren(tenant.value, place, 'agents'); if (ownsOperation(own) && place === fields.siteId) selectedAgent.value = found.data[0] || null } catch (err) { if (ownsOperation(own)) error.value = errorText(err) } finally { finishOperation(own) }
}
async function reloadSaved() {
  if (!saved.value || busy.value || !available.value) return
  const own = beginOperation(); error.value = ''
  try {
    const [found, info] = await Promise.all([getSetup(tenant.value, saved.value.setup.id), getTunnelDomain(tenant.value)])
    if (ownsOperation(own)) {
      domain.value = info.data
      accept(found.data)
      notice.value = '已读取当前版本，请核对后再修改。'
    }
  } catch (err) { if (ownsOperation(own)) error.value = errorText(err) } finally { finishOperation(own) }
}
async function recover() {
  if (!saved.value && conflict.value) return reconcileCreateConflict()
  if (!available.value || busy.value || !requestId.value) return
  const own = beginOperation(); error.value = ''
  try { const found = await confirmSetup(tenant.value, requestId.value); if (ownsOperation(own)) { accept(found.data); notice.value = '已确认原请求，未重复创建或发送材料。' } } catch (err) { if (ownsOperation(own)) { if (err.response?.status === 404) { unknown.value = false; error.value = '未找到当前可见的原请求。请核对权限；如再次保存，仍使用相同请求标识，不会自动新建。' } else error.value = errorText(err) } } finally { finishOperation(own) }
}
// A create conflict has no saved setup to reload. Reconcile its original
// request and selected dependencies without replacing the user's input.
async function reconcileCreateConflict() {
  if (saved.value || !conflict.value || !requestId.value || !available.value || !readable.value || busy.value) return
  const draft = JSON.stringify(fields), request = requestId.value, site = fields.siteId, entry = fields.entryId, agent = selectedAgent.value?.id
  const own = beginOperation(); error.value = ''; confirmedRequest.value = ''
  const currentDraft = () => ownsOperation(own) && !saved.value && conflict.value && requestId.value === request && JSON.stringify(fields) === draft
  try {
    try {
      const found = await confirmSetup(tenant.value, request)
      if (currentDraft()) { confirmedRequest.value = found.data.setup.id; notice.value = '原请求已有保存记录。输入仍保留，请打开已保存接入核对；不会再次创建。' }
      return
    } catch (err) { if (err.response?.status !== 404) throw err }
    if (!currentDraft()) return
    const approved = await listEntries(tenant.value)
    if (!currentDraft()) return
    if (!domain.value.suffix && !approved.data.some(row => row.id === entry)) { error.value = '当前业务入口不可用。请选择已批准入口，再显式核对。'; return }
    let place = null, device = null
    if (site) {
      place = (await getSite(tenant.value, site)).data
      if (!currentDraft()) return
      const devices = (await listChildren(tenant.value, site, 'agents')).data
      if (!currentDraft()) return
      device = devices[0] || null
      if (!place.enabled || agent && device?.id !== agent) { error.value = '接入位置已停用或设备已变化。请核对并重新选择接入位置，再显式核对。'; return }
    }
    if (!currentDraft()) return
    entries.value = approved.data
    if (place) sites.value = [...sites.value.filter(row => row.id !== place.id), place]
    selectedAgent.value = device; conflict.value = false; unknown.value = false
    notice.value = '未找到当前可见的原请求，已核对入口、位置和设备版本；输入仍保留，主动保存仍使用原请求标识。'
  } catch (err) { if (currentDraft()) error.value = errorText(err) }
  finally { finishOperation(own) }
}
async function submit() {
  if (!writable.value || !available.value || busy.value || unknown.value || conflict.value) return
  const own = beginOperation(), target = tenant.value
  error.value = ''; notice.value = ''
  try {
    let response
    if (saved.value) response = await editSetup(target, saved.value.setup.id, { title: fields.title.trim(), targetURL: fields.targetURL.trim(), version: saved.value.setup.version, applicationVersion: saved.value.application.version })
    else { const place = sites.value.find(s => s.id === fields.siteId); response = await saveSetup(target, { requestId: requestId.value, ...(domain.value.suffix ? { slug: fields.slug.trim() } : { entryId: fields.entryId }), title: fields.title.trim(), targetURL: fields.targetURL.trim(), siteId: fields.siteId, parentVersion: place?.version || 0, agentId: selectedAgent.value?.id || '', agentVersion: selectedAgent.value?.version || 0 }) }
    if (ownsOperation(own)) { accept(response.data); editing.value = false; notice.value = '配置已保存。' }
  } catch (err) { if (ownsOperation(own)) { unknown.value = !err.response || err.response.status >= 500; conflict.value = err.response?.status === 409 && !slugError(err); error.value = slugError(err) ? t(slugError(err)) : errorText(err); if (saved.value && unknown.value) error.value += ' 请重新读取配置核对当前版本后再决定是否修改。'; await nextTick(); if (ownsOperation(own)) errorSummary.value?.focus() } } finally { finishOperation(own) }
}
function reset() { sequence++; revision++; operation = null; busy.value = false; initialized.value = false; saved.value = null; editing.value = false; conflict.value = false; connectionView.value = { label: '正在核对', tone: 'neutral', busy: false }; selectedAgent.value = null; domain.value = {}; entries.value = []; sites.value = []; recent.value = []; unknown.value = false; requestId.value = ''; confirmedRequest.value = ''; Object.assign(fields, { slug: '', title: '', targetURL: '', siteId: '', entryId: '' }); baseline.value = JSON.stringify(fields); load() }
watch([tenant, principal], reset)
watch(() => route.query.setup, reset)
usePageLoader(load)
onMounted(async () => { if (!route.query.setup && !route.query.request) await router.replace({ query: { ...route.query, request: crypto.randomUUID() } }); if (mounted) await load() })
onBeforeUnmount(() => { mounted = false; sequence++; revision++; operation = null })
</script>
