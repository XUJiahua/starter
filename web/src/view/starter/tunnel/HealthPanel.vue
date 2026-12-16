<template>
  <section v-show="active" class="tunnel-card tunnel-health" :aria-labelledby="`${id}-heading`">
    <header class="tunnel-health-header"><div><h2 :id="`${id}-heading`" ref="heading" tabindex="-1">业务健康</h2><p class="tunnel-help">设备在线或已准入，仍需单独检查业务健康。</p></div><el-button native-type="button" :disabled="busy" @click="$emit('back')">返回维护接入</el-button></header>
    <p v-if="!available || blocked" role="status" class="tunnel-notice">当前权限或应用编辑状态尚不可核对。输入仍保留，暂不发送检查或修改。</p>
    <p v-if="error" ref="errorSummary" role="alert" tabindex="-1" class="tunnel-notice is-error">{{ error }}</p>
    <p v-if="notice" role="status" class="tunnel-notice">{{ notice }}</p>
    <div v-if="unknown || conflict" class="tunnel-notice"><h3>先核对服务器状态</h3><p>{{ unknown ? '上次操作结果未确认，不会自动重放。' : '服务器配置版本已变化，输入仍保留，不会提交旧表单。' }}</p><el-button native-type="button" :disabled="busy || !available" @click="recover">{{ conflict && !unknown ? '读取当前版本并保留输入' : '读取并采用服务器配置' }}</el-button><template v-if="comparison"><p>当前服务器配置：{{ comparison.enabled ? '启用' : '停用' }} · {{ comparison.method }} {{ comparison.path }} · 预期 {{ comparison.expectedStatus || '200–399' }}（版本 {{ comparison.version }}）。本页输入仍保留；继续编辑不会自动保存。</p><el-button v-if="can('configure')" native-type="button" :disabled="busy || reading || !available || blocked" @click="useComparedVersion">在当前版本上继续编辑</el-button></template><p v-if="unknown === 'check' && !can('history')" class="tunnel-help">你没有历史读取权限，需交给有权人员核对上次检查；不会自动再检查或补权限。</p></div>
    <p v-if="profileError" role="alert" class="tunnel-notice is-error">{{ profileError }} 当前健康配置尚不可确认。</p>
    <el-button native-type="button" :disabled="busy || reading || !available || blocked" @click="load()">刷新健康状态</el-button><p v-if="reading" role="status">正在读取健康配置…</p>
    <template v-if="ready">
      <section :aria-labelledby="`${id}-current`"><h3 :id="`${id}-current`">本次检查</h3><StatusBadge :label="resultLabel" :tone="resultTone" /><p v-if="result?.observedAt" class="tunnel-help">检查时间：<RecordTime :value="result.observedAt" />这是本次观测，不是持续健康或业务登录保证。</p><p v-if="result && !result.historyStored && result.state === 'complete'" class="tunnel-notice">本次真实结果未确认写入历史（{{ result.historyCode === 'capacity' ? '历史容量已满' : '历史存储暂不可用' }}），不会当作离线或自动重试。</p><details v-if="result?.requestId" class="tunnel-help"><summary>检查详情与关联标识</summary><code>{{ result.code }} / {{ result.stage }}</code><EntityId :value="result.requestId" /></details>
        <div class="tunnel-actions"><el-button v-if="can('check')" native-type="button" type="primary" :disabled="!actionable || !profile?.enabled || targetChanged || !admitted || dirty" @click="runCheck">检查一次</el-button><el-button v-if="can('configure')" native-type="button" :disabled="busy || !available" :aria-expanded="editing" :aria-controls="`${id}-form`" @click="openEditor">{{ profile ? '修改健康配置' : '配置健康检查' }}</el-button><el-button v-if="busy" native-type="button" @click="cancelOperation">取消等待并核对</el-button></div>
        <p v-if="!admitted" class="tunnel-help">当前连接尚未准入或待核对，不能运行业务健康检查；不会因此轮换凭据。</p><p v-else-if="!profile?.enabled" class="tunnel-help">先明确启用健康配置，再由有检查权限的人员执行。</p><p v-if="targetChanged" class="tunnel-notice">应用目标已变化，请有权人员确认并重新保存健康配置；旧结果与监测授权不会自动沿用。</p><p v-if="!can('check') || !can('configure')" class="tunnel-help">配置和检查分别需要独立健康权限。旧租户可请运维审阅离线健康权限计划，不会自动加权。</p>
      </section>
      <form v-show="editing" :id="`${id}-form`" method="post" :action="formAction" :aria-labelledby="`${id}-form-title`" @submit.prevent="save">
        <h3 :id="`${id}-form-title`" ref="editHeading" tabindex="-1">健康检查配置</h3><fieldset :disabled="busy || reading || !available || blocked || !can('configure')"><legend>仅访问当前已批准目标</legend>
          <label class="tunnel-health-choice"><input v-model="fields.enabled" type="checkbox" name="enabled">启用此健康检查配置（不会自动启用后台监测）</label>
          <fieldset><legend>HTTP 方法</legend><label class="tunnel-health-choice"><input v-model="fields.method" type="radio" name="method" value="HEAD">HEAD（只取响应头）</label><label class="tunnel-health-choice"><input v-model="fields.method" type="radio" name="method" value="GET">GET（不读取响应正文）</label></fieldset>
          <div class="tunnel-field"><label :for="`${id}-path`">健康检查路径（必填）</label><input :id="`${id}-path`" v-model="fields.path" type="text" name="path" required maxlength="512" autocorrect="off" autocapitalize="none" :spellcheck="false" :aria-describedby="`${id}-path-help`"><small :id="`${id}-path-help`">例如 /health。只允许当前目标下的路径；不支持查询参数、转义、.. 或其他网址，不发送 Cookie/身份头。</small></div>
          <label class="tunnel-health-choice"><input v-model="fields.defaults" type="checkbox" name="defaults">使用默认预期状态 200–399（不跟随跳转）</label><div v-if="!fields.defaults" class="tunnel-field"><label :for="`${id}-status`">精确预期状态（200–599，必填）</label><input :id="`${id}-status`" v-model="fields.expected" type="number" name="expectedStatus" min="200" max="599" step="1" required inputmode="numeric"></div>
        </fieldset><div class="tunnel-actions"><el-button native-type="submit" type="primary" :disabled="!actionable || !can('configure')">保存健康配置</el-button><el-button native-type="button" :disabled="busy" @click="discardEditor">取消修改</el-button></div><p class="tunnel-help">401 / 503 默认不健康；可达或预期状态通过均不代表用户已登录业务应用。保存需版本核对，不撤销设备的业务准入。</p>
      </form>
      <section :aria-labelledby="`${id}-monitor`"><h3 :id="`${id}-monitor`">自动检查</h3><p v-if="!can('schedule')" class="tunnel-help">需要独立的后台监测授权权限；手工检查不自动授予。请交给有权人员处理。</p><template v-else><p v-if="scheduleError" role="alert">{{ scheduleError }} 监测授权状态尚不可确认。</p><p v-else>{{ scheduleLabel }}</p><p v-if="monitor?.lastRunAt" class="tunnel-help">最近一次执行开始：<RecordTime :value="monitor.lastRunAt" />{{ runStateText(monitor.lastRunState) }}<span v-if="monitor.lastRunCode"> · {{ monitor.lastRunCode }}</span></p><p v-else class="tunnel-help">尚无实际执行记录；已保存授权不等于已采样。</p><p v-if="monitor?.lastSampleAt" class="tunnel-help">最近实际观测：<RecordTime :value="monitor.lastSampleAt" />{{ monitor.lastHistoryStored ? '历史已确认保存' : '历史未确认保存' }}</p><el-button native-type="button" :disabled="!actionable || dirty || !profile?.enabled || targetChanged || !monitorReady" @click="toggleSchedule">{{ monitor?.state === 'active' ? '停用自动检查' : '明确启用自动检查' }}</el-button><p class="tunnel-help">默认最小间隔 5 分钟，繁忙或离线可延后，不补跑、不重放。失权或配置变化后需重新明确授权；这是监测委托，不是浏览器会话续租。</p></template></section>
      <section :aria-labelledby="`${id}-history`"><h3 :id="`${id}-history`">观测历史</h3><p v-if="!can('history')" class="tunnel-help">需要独立历史读取权限；不会尝试越权读取。</p><template v-else><div class="tunnel-actions" role="group" aria-label="历史观察窗口"><el-button v-for="item in windows" :key="item.value" native-type="button" :aria-pressed="window === item.value" :disabled="historyReading || busy" @click="changeWindow(item.value)">{{ item.label }}</el-button><el-button native-type="button" :disabled="historyReading || busy || !available" @click="readHistory">刷新历史</el-button></div><p v-if="historyError" role="alert">{{ historyError }} 历史暂不可确认，不能当作无样本或健康成功。</p><p v-else-if="historyReading" role="status">正在读取历史…</p><p v-else-if="!rows.length">所选窗口尚无观测。未检查、延后或过期不算成功，也不算健康失败。</p><template v-else><p class="tunnel-help">{{ trendText }}；显示最近 {{ rows.length }} 条（最多 100）。这是有限观测，不代表 7 天持续运行或 SLA。</p><ol class="tunnel-health-history"><li v-for="row in rows" :key="row.id"><RecordTime :value="row.observedAt" /><span>{{ sampleText(row) }}{{ row.profileVersion !== profile?.version || row.routingRevision !== application.routingRevision ? ' · 历史配置' : '' }}</span><small>{{ row.code }} / {{ row.stage }}<span v-if="row.httpStatus"> · HTTP {{ row.httpStatus }}</span></small></li></ol></template></template></section>
    </template>
  </section>
</template>
<script setup>
import { computed, nextTick, onBeforeUnmount, reactive, ref, useId, watch } from 'vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import RecordTime from '@/components/starter/RecordTime.vue'
import EntityId from '@/components/starter/EntityId.vue'
import { canAct } from '@/starter/permissions'
import { epochs, session } from '@/starter/session'
import { usePageContext, usePageLoader, confirmAction, errorText } from '@/starter/page'
import { discardOptions } from '@/starter/presentation'
import { getApplication, healthProfile, saveHealthProfile, checkHealth, healthHistory, healthSchedule, saveHealthSchedule } from '@/api/starter/tunnel'
const props = defineProps({ application: { type: Object, required: true }, active: Boolean, admitted: Boolean, blocked: Boolean, connectionStamp: String })
const emit = defineEmits(['back', 'dirty', 'busy'])
const { tenant, principal, available } = usePageContext(), id = useId()
const heading = ref(null), editHeading = ref(null), errorSummary = ref(null), editing = ref(false)
const profile = ref(null), monitor = ref(null), result = ref(null), rows = ref([]), appVersion = ref(0)
const ready = ref(false), monitorReady = ref(false), reading = ref(false), historyReading = ref(false), busy = ref(false), unknown = ref(''), conflict = ref(false)
const comparison = ref(null)
const error = ref(''), notice = ref(''), profileError = ref(''), historyError = ref(''), scheduleError = ref('')
const fields = reactive({ enabled: false, method: 'HEAD', path: '/', defaults: true, expected: '' }), baseline = ref(JSON.stringify(fields)), baselineVersion = ref(0)
const window = ref('24h'), windows = [{ value: '1h', label: '1 小时' }, { value: '24h', label: '24 小时' }, { value: '7d', label: '7 天' }]
const dirty = computed(() => JSON.stringify(fields) !== baseline.value)
const can = action => canAct('tunnel', `applications.health.${action}`, props.application)
const actionable = computed(() => available.value && !props.blocked && ready.value && !reading.value && !busy.value && !unknown.value && !conflict.value)
const targetChanged = computed(() => !!profile.value && profile.value.routingRevision !== props.application.routingRevision)
const formAction = computed(() => `/api/starter/tenants/${encodeURIComponent(tenant.value)}/tunnel/applications/${encodeURIComponent(props.application.id)}/health-profile`)
const scopeKey = () => JSON.stringify([tenant.value, principal.value, props.application.id, props.application.routingRevision, epochs.sessionEpoch, epochs.viewEpoch])
let mounted = true, reads = 0, readAbort = null, historySequence = 0, historyAbort = null, operation = null
const owns = own => mounted && available.value && !props.blocked && operation === own && !own.abort.signal.aborted && session.current(own.stamp) && own.scope === scopeKey() && (own.kind !== 'check' || !own.connectionChanged && own.connectionStamp === props.connectionStamp)
const resultLabel = computed(() => !result.value ? '尚无本次检查结果' : result.value.state === 'deferred' ? '检查已延后，请先核对连接、准入或容量' : !props.admitted ? '当前准入待核对；上次检查仅作历史' : result.value.healthy === true ? '本次检查符合预期' : result.value.healthy === false ? '本次检查不符合预期' : '本次未能取得可判断的健康响应')
const resultTone = computed(() => result.value?.state === 'complete' && props.admitted ? result.value.healthy === true ? 'success' : 'warning' : 'neutral')
const scheduleLabel = computed(() => !monitorReady.value ? '监测授权尚未核对' : ({ active: '监测授权已保存', suspended: '监测授权已失效，需要重新明确启用', revoked: '监测授权已撤销', 'not-configured': '尚未启用自动检查' })[monitor.value?.state] || '监测授权待核对')
const runStateText = state => ({ never: '尚未执行', unknown: '执行结果待确认', complete: '已取得一次实际观测', deferred: '执行已延后，不计健康失败', stale: '旧配置或授权结果已失效', unavailable: '执行结果暂不可确认' })[state] || '执行结果待核对'
const sampleText = row => row.healthy === true ? '符合当时预期' : row.healthy === false ? '不符合当时预期' : '健康未知'
const trendText = computed(() => {
  const recent = rows.value.filter(row => row.profileVersion === profile.value?.version && row.routingRevision === props.application.routingRevision)
  if (recent.length >= 3 && recent.slice(0, 3).every(row => row.healthy === false)) return '最近连续 3 次实际观测不符合预期，请核对目标应用'
  if (recent[0]?.healthy === true && recent.slice(1, 4).length === 3 && recent.slice(1, 4).every(row => row.healthy === false)) return '最近一次实际观测已恢复符合预期'
  return '本页按时间倒序展示实际观测；延后和未知不作健康失败'
})
function configValues(value) { return { enabled: !!value?.enabled, method: value?.method || 'HEAD', path: value?.path || '/', defaults: !value?.expectedStatus, expected: value?.expectedStatus ? String(value.expectedStatus) : '' } }
function adopt(value) {
  profile.value = value; Object.assign(fields, configValues(value))
  baseline.value = JSON.stringify(fields); baselineVersion.value = value?.version || 0; conflict.value = false; comparison.value = null
}
function useComparedVersion() {
  if (!actionableVersion() || !can('configure') || !comparison.value || comparison.value.version !== profile.value?.version) return
  baseline.value = JSON.stringify(configValues(comparison.value)); baselineVersion.value = comparison.value.version
  comparison.value = null; conflict.value = false; error.value = ''; notice.value = '输入已保留；可在已核对的当前版本上继续编辑并明确保存，不会自动提交。'
}
function actionableVersion() { return mounted && props.active && available.value && !props.blocked && ready.value && !reading.value && !busy.value && !unknown.value }
function stopReads() { reads++; readAbort?.abort(); reading.value = false; historyReading.value = false; historySequence++; historyAbort?.abort() }
async function readHistory() {
  if (!props.active || props.blocked || !available.value || !can('history')) return false
  historyAbort?.abort(); const abort = new AbortController(); historyAbort = abort
  const seq = ++historySequence, stamp = session.capture(), scope = scopeKey(), selected = window.value
  historyReading.value = true
  try { const response = await healthHistory(tenant.value, props.application.id, selected, 0, abort.signal); if (!mounted || !props.active || props.blocked || seq !== historySequence || !session.current(stamp) || scope !== scopeKey() || selected !== window.value) return false; rows.value = response.data; historyError.value = ''; return true }
  catch (err) { if (mounted && props.active && !props.blocked && seq === historySequence && session.current(stamp) && scope === scopeKey()) { rows.value = []; historyError.value = errorText(err) } return false }
  finally { if (mounted && seq === historySequence) historyReading.value = false }
}
async function load(adoptServer = false) {
  if (!props.active || props.blocked || !available.value || busy.value) return false
  stopReads(); const seq = reads, stamp = session.capture(), scope = scopeKey(), abort = new AbortController(); readAbort = abort; reading.value = true
  const current = () => mounted && props.active && available.value && !props.blocked && seq === reads && session.current(stamp) && scope === scopeKey() && !abort.signal.aborted
  try {
    const [app, saved] = await Promise.all([getApplication(tenant.value, props.application.id, abort.signal), healthProfile(tenant.value, props.application.id, abort.signal)])
    if (!current()) return false
    if (app.data.routingRevision !== props.application.routingRevision) { ready.value = false; conflict.value = true; profileError.value = '应用目标版本已变化，请重新读取接入配置。'; return false }
    appVersion.value = app.data.version
    if (profile.value?.version !== saved.data?.version) { result.value = null; comparison.value = null }
    profile.value = saved.data; ready.value = true; profileError.value = ''
    if (adoptServer || !unknown.value && !conflict.value && !dirty.value && !editing.value) adopt(saved.data)
    else if ((saved.data?.version || 0) !== baselineVersion.value) conflict.value = true
  } catch (err) { if (current()) { ready.value = false; profileError.value = errorText(err) } return false }
  finally { if (mounted && seq === reads && readAbort === abort) reading.value = false }
  if (!current()) return false
  const tasks = [readHistory()]
  if (can('schedule')) tasks.push((async () => { try { const response = await healthSchedule(tenant.value, props.application.id, abort.signal); if (current()) { monitor.value = response.data; monitorReady.value = response.data.profileVersion === (profile.value?.version || 0) || !profile.value; scheduleError.value = '' } } catch (err) { if (current()) { monitorReady.value = false; monitor.value = null; scheduleError.value = errorText(err) } } })())
  await Promise.all(tasks); return current()
}
function begin(kind) { if (!actionable.value) return null; stopReads(); const own = { kind, scope: scopeKey(), stamp: session.capture(), connectionStamp: kind === 'check' ? props.connectionStamp : null, abort: new AbortController() }; operation = own; busy.value = true; error.value = ''; notice.value = ''; return own }
function operationFailed(own, err) {
  unknown.value = !err?.response || err.response.status >= 500 ? own.kind : ''
  conflict.value = err?.response?.status === 409; comparison.value = null; error.value = errorText(err)
  if (err?.response?.status === 403) error.value += ' 当前权限拒绝此操作，不能当作已提交或自动补权。'
}
function finish(own) { if (operation === own) { operation = null; busy.value = false } }
async function save() {
  if (!can('configure') || conflict.value || unknown.value) return
  const expected = fields.defaults ? 0 : Number(fields.expected)
  if (!fields.path || !fields.defaults && (!Number.isInteger(expected) || expected < 200 || expected > 599)) { error.value = '请填写检查路径及合法预期状态。'; await nextTick(); errorSummary.value?.focus(); return }
  const own = begin('save'); if (!own) return
  const input = { enabled: fields.enabled, method: fields.method, path: fields.path, expectedStatus: expected, version: baselineVersion.value, applicationVersion: appVersion.value }
  try { const response = await saveHealthProfile(tenant.value, props.application.id, input, own.abort.signal); if (!owns(own)) return; own.confirmed = true; adopt(response.data); result.value = null; monitor.value = null; monitorReady.value = false; editing.value = false; notice.value = '健康配置已保存；旧检查结果与监测授权不作当前判断。'; await nextTick(); if (owns(own)) heading.value?.focus() }
  catch (err) { if (owns(own)) operationFailed(own, err) }
  finally { finish(own) }
  if (own.confirmed && mounted && session.current(own.stamp) && own.scope === scopeKey() && !unknown.value) await load()
}
async function runCheck() {
  if (!can('check') || !props.admitted || !profile.value?.enabled || targetChanged.value || dirty.value) return
  const own = begin('check'); if (!own) return; result.value = null
  try { const response = await checkHealth(tenant.value, props.application.id, { profileVersion: profile.value.version, routingRevision: props.application.routingRevision }, own.abort.signal); if (owns(own)) { own.confirmed = true; result.value = response.data } }
  catch (err) { if (owns(own)) operationFailed(own, err) }
  finally { finish(own) }
  if (own.confirmed && mounted && session.current(own.stamp) && own.scope === scopeKey() && !unknown.value) await readHistory()
}
async function toggleSchedule() {
  if (!can('schedule') || !profile.value?.enabled || targetChanged.value || dirty.value || !monitorReady.value) return
  const own = begin('schedule'); if (!own) return
  try {
    await saveHealthSchedule(tenant.value, props.application.id, { enabled: monitor.value?.state !== 'active', profileVersion: profile.value.version, applicationVersion: appVersion.value }, own.abort.signal)
    if (!owns(own)) return
    own.confirmed = true; unknown.value = 'schedule-read'; ready.value = false
    const [saved, state] = await Promise.all([healthProfile(tenant.value, props.application.id, own.abort.signal), healthSchedule(tenant.value, props.application.id, own.abort.signal)])
    if (!owns(own)) return
    adopt(saved.data); monitor.value = state.data; monitorReady.value = state.data.profileVersion === saved.data.version; ready.value = true; unknown.value = ''; result.value = null
    notice.value = state.data.state === 'active' ? '监测授权已保存；请看实际执行时间，不以授权状态冒充健康结果。' : '自动检查授权已停用，不会自动恢复。'
  } catch (err) { if (owns(own)) { if (own.confirmed) { unknown.value = 'schedule-read'; error.value = errorText(err) } else operationFailed(own, err) } }
  finally { finish(own) }
}
function cancelOperation() { if (!operation) return; unknown.value = operation.kind === 'schedule' && operation.confirmed ? 'schedule-read' : operation.kind; operation.abort.abort(); operation = null; busy.value = false; result.value = null; notice.value = '已取消等待，先只读核对，不会重放原请求。' }
async function recover() {
  if (busy.value || props.blocked || !props.active || !available.value) return
  const stamp = session.capture(), scope = scopeKey(), kind = unknown.value, versionConflict = conflict.value && !unknown.value
  const preserveDraft = versionConflict && (dirty.value || editing.value)
  if (!versionConflict && dirty.value) { try { await confirmAction('采用服务器配置会放弃本页未保存的健康配置输入。', '先核对当前健康配置？', discardOptions({ confirmButtonText: '采用服务器配置', cancelButtonText: '保留输入' })) } catch { return } }
  if (!mounted || !session.current(stamp) || scope !== scopeKey() || busy.value || props.blocked || !props.active) return
  comparison.value = null
  const pending = load(!versionConflict), seq = reads
  if (await pending) {
    if (!mounted || !props.active || props.blocked || seq !== reads || !session.current(stamp) || scope !== scopeKey()) return
    if (versionConflict) {
      if (preserveDraft || dirty.value || editing.value) { comparison.value = { ...profile.value }; conflict.value = true; notice.value = '已读取当前服务器版本，输入仍保留。请比较后再选择继续编辑；不会自动提交。' }
      else { adopt(profile.value); error.value = ''; notice.value = '已核对当前配置版本；原请求明确被拒绝，未再次提交，也未要求额外权限。' }
      return
    }
    const checked = kind === 'check' ? can('history') && !historyError.value : kind.startsWith('schedule') ? can('schedule') && monitorReady.value && !scheduleError.value : true
    if (checked) { unknown.value = ''; conflict.value = false; notice.value = '已读取当前配置及可见历史，上次请求不作当前结果；不会自动再次提交。' }
  }
}
async function openEditor() { if (busy.value || !available.value) return; const stamp = session.capture(), scope = scopeKey(); editing.value = true; await nextTick(); if (mounted && session.current(stamp) && scope === scopeKey() && props.active) editHeading.value?.focus() }
async function discardEditor() {
  if (busy.value) return
  const stamp = session.capture(), scope = scopeKey()
  if (dirty.value) { try { await confirmAction('关闭将放弃未保存的健康配置输入。', '放弃健康配置修改？', discardOptions({ confirmButtonText: '放弃修改', cancelButtonText: '继续编辑' })) } catch { return } }
  if (mounted && session.current(stamp) && scope === scopeKey()) { adopt(profile.value); editing.value = false; await nextTick(); if (mounted && session.current(stamp) && scope === scopeKey() && props.active) heading.value?.focus() }
}
async function changeWindow(value) { window.value = value; rows.value = []; await readHistory() }
async function show() { const stamp = session.capture(), scope = scopeKey(); await nextTick(); if (mounted && session.current(stamp) && scope === scopeKey() && props.active) { heading.value?.focus(); await load() } }
watch(dirty, value => emit('dirty', value), { immediate: true })
watch(busy, value => emit('busy', value), { immediate: true })
watch(() => props.connectionStamp, () => { result.value = null; if (operation?.kind === 'check') { operation.connectionChanged = true; notice.value = '连接证明已变化，原检查结果不作当前判断；不会自动再次检查。' } }, { flush: 'sync' })
watch(scopeKey, () => { stopReads(); operation?.abort.abort(); operation = null; busy.value = false; unknown.value = ''; conflict.value = false; ready.value = false; monitorReady.value = false; result.value = null; rows.value = []; monitor.value = null; editing.value = false; adopt(null); if (props.active) load() }, { flush: 'sync' })
watch(() => props.active, value => { if (value) show(); else stopReads() })
watch(() => available.value && !props.blocked, value => { if (!value) { stopReads(); if (operation) cancelOperation(); ready.value = false; result.value = null } else if (props.active) load() }, { flush: 'sync' })
usePageLoader(() => load())
onBeforeUnmount(() => { mounted = false; stopReads(); operation?.abort.abort(); operation = null })
defineExpose({ show })
</script>
