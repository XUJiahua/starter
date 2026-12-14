<template>
  <PageContainer class="tunnel-page" title="接入内网应用" description="先保存应用与接入位置，再继续设备安装、注册和实际探测。" :notice="notice">
    <p>当前空间：<strong>{{ tenant }}</strong></p>
    <RouterLink :to="{ name: 'StarterTunnel', query: { tenant } }">返回应用接入与站点管理</RouterLink>
    <p v-if="!readable">当前权限不能读取应用接入记录。需要站点、设备和应用的读取权限。</p>
    <p v-else-if="loading && !initialized" role="status">正在核对接入记录…</p>
    <template v-else>
      <p v-if="loading" role="status">正在核对接入记录…</p>
      <p v-if="error" ref="errorSummary" role="alert" tabindex="-1">{{ error }}</p>
      <p v-if="unknown" class="tunnel-help">保存结果尚不明确。请先核对原请求；不会自动重放写入或生成新注册材料。</p>
      <div v-if="requestId && !saved" class="tunnel-actions"><span>原请求：<EntityId :value="requestId" /></span><el-button :disabled="busy || !available" @click="recover">核对原请求</el-button></div>
      <section v-if="saved" :aria-labelledby="`${id}-saved`">
        <h2 :id="`${id}-saved`">接入配置已保存</h2>
        <p>站点：{{ saved.site.title }} · 设备：{{ saved.agent.title }} · 应用：{{ saved.application.title }}</p>
        <p>应用入口：{{ saved.application.publicHost }} · 内网目标：{{ saved.application.targetURL }}</p>
        <p>保存不表示设备已在线或目标可达；注册材料、探测和打开应用仍分别需要授权。</p>
        <el-button native-type="button" :disabled="busy || !available" @click="installation?.showPreparation()">继续下载、注册与指定验证</el-button>
        <el-button :disabled="busy || !available" @click="reloadSaved">重新读取已保存配置</el-button>
      </section>
      <p v-if="!saved && !entries.length">尚无可用的已批准业务入口。请部署人员使用离线入口登记命令；此页面不能新增公网域名。</p>
      <form v-if="saved || entries.length" ref="form" method="post" :action="formAction" :aria-labelledby="`${id}-form-title`" @submit.prevent="submit">
        <h2 :id="`${id}-form-title`">{{ saved ? '修改已保存应用' : '保存应用接入' }}</h2>
        <fieldset :disabled="busy || !available || unknown"><legend>应用配置</legend>
          <div class="tunnel-field"><label :for="`${id}-title`">应用名称（必填）</label><el-input :id="`${id}-title`" v-model="fields.title" name="title" required maxlength="200" /></div>
          <div class="tunnel-field"><label :for="`${id}-target`">内网应用地址（必填）</label><el-input :id="`${id}-target`" v-model="fields.targetURL" name="targetURL" type="url" required maxlength="2048" autocorrect="off" autocapitalize="none" :spellcheck="false" :aria-describedby="`${id}-target-help`" /><small :id="`${id}-target-help`">仅填写 HTTP/HTTPS origin，不含路径或尾斜杠。HTTPS 校验证书；HTTP 的内网一段为明文。保存不会扩大 Agent 本机 ACL。</small></div>
          <template v-if="!saved">
            <div class="tunnel-field"><label :for="`${id}-entry`">已批准业务入口（必填）</label><select :id="`${id}-entry`" v-model="fields.entryId" name="entryId" required><option value="" disabled>选择业务入口</option><option v-for="entry in entries" :key="entry.id" :value="entry.id">{{ entry.publicHost }} · 独立网站</option></select></div>
            <div class="tunnel-field"><label :for="`${id}-site`">接入位置</label><select :id="`${id}-site`" v-model="fields.siteId" name="siteId" @change="selectSite"><option value="">新接入位置（自动创建站点和设备）</option><option v-for="site in sites" :key="site.id" :value="site.id">已有：{{ site.title }}</option></select></div>
            <p v-if="fields.siteId">{{ selectedAgent ? `复用已有设备：${selectedAgent.title}` : '此站点没有设备，将按独立创建设备权限创建。' }}</p>
            <p v-if="fields.siteId && sites.length === 20" class="tunnel-help">此处显示首批可见站点；也可在站点详情从“在此站点接入应用”进入。</p>
          </template>
        </fieldset>
        <p v-if="!writable" role="status">当前权限只允许查看。创建新位置、设备或修改应用需要分别获得对应权限。</p>
        <div class="tunnel-actions"><el-button native-type="submit" type="primary" :disabled="!writable || !available || busy || unknown" :loading="busy">{{ saved ? '保存应用修改' : '保存接入配置' }}</el-button></div>
      </form>
      <OnboardingSteps v-if="saved" ref="installation" :setup="saved" :blocked="busy || unknown || dirty" @dirty="installationDirty = $event" />
      <section v-if="recent.length" :aria-labelledby="`${id}-recent`"><h2 :id="`${id}-recent`">最近保存的接入</h2><ul><li v-for="row in recent" :key="row.id"><RouterLink :to="{ name: 'StarterTunnelOnboarding', query: { tenant, setup: row.id } }">继续接入 <EntityId :value="row.applicationId" /></RouterLink></li></ul></section>
    </template>
  </PageContainer>
</template>
<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useId, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import PageContainer from '@/components/starter/PageContainer.vue'
import EntityId from '@/components/starter/EntityId.vue'
import { canAct } from '@/starter/permissions'
import { usePageContext, usePageLoader, useDirty, errorText } from '@/starter/page'
import { session } from '@/starter/session'
import { listEntries, listSetups, listSites, listChildren, getSite, getSetup, confirmSetup, saveSetup, editSetup } from '@/api/starter/tunnel'
import './tunnel.css'
import OnboardingSteps from './OnboardingSteps.vue'
const { tenant, principal, available } = usePageContext(), route = useRoute(), router = useRouter(), id = useId()
const loading = ref(true), initialized = ref(false), busy = ref(false), unknown = ref(false), error = ref(''), notice = ref(''), errorSummary = ref(null), form = ref(null)
const entries = ref([]), sites = ref([]), recent = ref([]), saved = ref(null), selectedAgent = ref(null), requestId = ref('')
const fields = reactive({ title: '', targetURL: '', entryId: '', siteId: '' })
let mounted = true, sequence = 0, revision = 0, operation = null
const baseline = ref(JSON.stringify(fields)), dirty = computed(() => JSON.stringify(fields) !== baseline.value)
const installationDirty = ref(false)
const installation = ref(null)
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
function accept(value) { revision++; saved.value = value; fields.title = value.application.title; fields.targetURL = value.application.targetURL; fields.siteId = value.site.id; fields.entryId = value.application.entryId; selectedAgent.value = value.agent; unknown.value = false; baseline.value = JSON.stringify(fields) }
async function load() {
  const seq = ++sequence, stamp = session.capture(), observedRevision = revision, draft = JSON.stringify(fields), initial = !initialized.value
  if (!available.value || !readable.value) { loading.value = false; return }
  loading.value = true; error.value = ''
  try {
    const [approved, places, history] = await Promise.all([listEntries(tenant.value), listSites(tenant.value), listSetups(tenant.value)])
    if (!current(seq, stamp)) return
    entries.value = approved.data; sites.value = places.data; recent.value = history.data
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
  try { const found = await getSetup(tenant.value, saved.value.setup.id); if (ownsOperation(own)) { accept(found.data); notice.value = '已读取当前版本；请核对后再修改。' } } catch (err) { if (ownsOperation(own)) error.value = errorText(err) } finally { finishOperation(own) }
}
async function recover() {
  if (!available.value || busy.value || !requestId.value) return
  const own = beginOperation(); error.value = ''
  try { const found = await confirmSetup(tenant.value, requestId.value); if (ownsOperation(own)) { accept(found.data); notice.value = '已确认原请求，未重复创建或发送材料。' } } catch (err) { if (ownsOperation(own)) { if (err.response?.status === 404) { unknown.value = false; error.value = '未找到当前可见的原请求。请核对权限；如再次保存，仍使用相同请求标识，不会自动新建。' } else error.value = errorText(err) } } finally { finishOperation(own) }
}
async function submit() {
  if (!writable.value || !available.value || busy.value || unknown.value) return
  const own = beginOperation(), target = tenant.value
  error.value = ''; notice.value = ''
  try {
    let response
    if (saved.value) response = await editSetup(target, saved.value.setup.id, { title: fields.title.trim(), targetURL: fields.targetURL.trim(), version: saved.value.setup.version, applicationVersion: saved.value.application.version })
    else { const place = sites.value.find(s => s.id === fields.siteId); response = await saveSetup(target, { requestId: requestId.value, entryId: fields.entryId, title: fields.title.trim(), targetURL: fields.targetURL.trim(), siteId: fields.siteId, parentVersion: place?.version || 0, agentId: selectedAgent.value?.id || '', agentVersion: selectedAgent.value?.version || 0 }) }
    if (ownsOperation(own)) { accept(response.data); notice.value = '已保存。设备上线和目标可达仍需后续确认。' }
  } catch (err) { if (ownsOperation(own)) { unknown.value = !err.response || err.response.status >= 500; error.value = errorText(err); if (saved.value && unknown.value) error.value += ' 请重新读取配置核对当前版本后再决定是否修改。'; await nextTick(); if (ownsOperation(own)) errorSummary.value?.focus() } } finally { finishOperation(own) }
}
function reset() { sequence++; revision++; operation = null; busy.value = false; initialized.value = false; saved.value = null; selectedAgent.value = null; entries.value = []; sites.value = []; recent.value = []; unknown.value = false; requestId.value = ''; Object.assign(fields, { title: '', targetURL: '', siteId: '', entryId: '' }); baseline.value = JSON.stringify(fields); load() }
watch([tenant, principal], reset)
watch(() => route.query.setup, reset)
usePageLoader(load)
onMounted(async () => { if (!route.query.setup && !route.query.request) await router.replace({ query: { ...route.query, request: crypto.randomUUID() } }); if (mounted) await load() })
onBeforeUnmount(() => { mounted = false; sequence++; revision++; operation = null })
</script>
