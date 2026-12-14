<template>
  <section class="tunnel-onboarding-steps" :aria-labelledby="`${id}-title`">
    <h2 :id="`${id}-title`">继续完成应用接入</h2>
    <p>当前空间：{{ tenant }} · 应用：{{ setup.application.title }}</p>
    <p v-if="blocked">请先保存或核对应用编辑，再继续设备操作。安装准备和注册结果不会自动重放。</p>
    <nav aria-label="应用接入步骤"><ol class="tunnel-step-list"><li v-for="item in steps" :key="item.id"><button type="button" :aria-current="step === item.id ? 'step' : undefined" :disabled="busy || !available" @click="changeStep(item.id)">{{ item.id }}. {{ item.title }}</button></li></ol></nav>
    <p v-if="message" role="status">{{ message }}</p>
    <p v-if="error" ref="errorSummary" role="alert" tabindex="-1">{{ error }}</p>
    <p v-if="unknown">上次{{ unknown === 'material' ? '材料签发' : '验证或撤准入' }}结果不明确。先核对服务器状态；不会再次提交原操作。</p>
    <div class="tunnel-actions"><el-button native-type="button" :disabled="busy || reading || !available" @click="unknown ? recover() : refresh()">{{ unknown ? '核对上次操作' : '刷新接入状态' }}</el-button><el-button v-if="busy" native-type="button" @click="cancelOperation">取消等待并核对</el-button></div>
    <p v-if="status">设备：{{ stateText(status.state) }}。在线不等于准入或业务健康。</p>
    <article v-if="step === 1">
      <h3 ref="stepHeading" tabindex="-1">下载与本机准备</h3>
      <p v-if="!can('agents', 'artifact', setup.agent)">需要设备下载权限；可将设备标识 <EntityId :value="setup.agent.id" /> 交给有权同事继续，不需要先取得注册材料。</p>
      <template v-else-if="preparation">
        <p v-if="!preparation.artifact">部署人员尚未配置同批 Agent 交付包。请先完成交付配置，不能拿旧版本或未知二进制替代。</p>
        <template v-else>
          <dl class="tunnel-summary"><dt>平台</dt><dd>{{ preparation.build.goos }}/{{ preparation.build.goarch }}</dd><dt>源码</dt><dd><code>{{ preparation.build.revision }}</code></dd><dt>构建</dt><dd><code>{{ preparation.build.buildId }}</code></dd><dt>二进制 SHA256</dt><dd><code>{{ preparation.artifact.sha256 }}</code></dd><dt>大小</dt><dd>{{ preparation.artifact.size }} bytes</dd></dl>
          <el-button native-type="button" :disabled="!usable || busy || reading" @click="downloadArtifact">下载并校验 Agent</el-button>
          <p v-if="artifactChecked">浏览器已核对下载字节与本构建 SHA256；请在 Agent 主机继续校验并安装。</p>
        </template>
        <form method="post" :action="preparationAction" :aria-labelledby="`${id}-acl`" @submit.prevent="downloadConfig">
          <h3 :id="`${id}-acl`">确认本机 ACL</h3>
          <p :id="`${id}-acl-help`">{{ preparation.acl.host }}:{{ preparation.acl.port }}。{{ preparation.acl.needsLocalDNS ? '须在 Agent 主机核对 DNS 后填写明确 CIDR；不提供全网段默认值。' : '建议仅放行该目标的精确地址。' }} 此页面不会修改主机 ACL。</p>
          <!-- Encode the pattern colon so UnoCSS does not extract it as a utility. -->
          <fieldset :disabled="!usable || busy || reading"><legend>本机配置建议</legend><div class="tunnel-field"><label :for="`${id}-cidr`">本机批准的目标 CIDR（必填）</label><input :id="`${id}-cidr`" v-model="cidr" name="cidr" required maxlength="100" pattern="[0-9A-Fa-f&#58;.]+/[0-9]{1,3}" autocorrect="off" autocapitalize="none" :spellcheck="false" :aria-describedby="`${id}-acl-help`" /></div>
            <div class="tunnel-checkbox"><input :id="`${id}-acl-confirm`" v-model="localACL" name="localACL" type="checkbox" required /><label :for="`${id}-acl-confirm`">我会在 Agent 主机核对并明确批准这份规则，不扩大其他规则</label></div>
            <el-button native-type="submit" :disabled="busy">下载非秘密配置</el-button>
          </fieldset>
        </form>
        <p>先准备 CA bundle、私有目录和独立 starteredge；不用在内网安装另一套 Starter、数据库或 Vue。</p>
        <p>已有有效运行凭据可以保留；普通重启或同批二进制升级不需要重新注册。新增目标时，在本机保留其他批准规则并追加所需 ACL，不能用单目标样例覆盖现有配置。</p>
        <p>配置样例：<code>{{ preparation.config.caFile }}</code> 为控制面 CA，运行凭据使用独立私有文件 <code>{{ preparation.config.credentialFile }}</code>。文件和凭据都应由本机操作者按交付步骤设置权限。</p>
        <details v-if="preparation.artifact"><summary>Ubuntu 24.04 / systemd 本机安装步骤（原生 runner 待验）</summary><p>首次安装 version=0；已有安装先 stop，并使用 status 返回的精确版本，保留有效凭据。准备不会启动服务、签发材料或注册。未知结果先 status，不自动重放 install。安装助手最多保留两个 slot；未发布失败目录按 status 的精确 slot 引用清理，未知文件拒绝清理。</p><pre class="tunnel-command"><code>{{ installCommands }}</code></pre><p>当前共享控制宿主不提供本机安装试运行。请只在自己明确授权的 Agent 主机执行；原生 systemd 支持尚待独占 runner 验证，不能用容器结果替代。</p></details>
      </template>
      <div v-if="can('agents', 'credential', setup.agent)" class="tunnel-checkbox"><input :id="`${id}-prepared`" v-model="localPrepared" name="localPrepared" type="checkbox" :disabled="!usable || busy || reading || !!unknown" /><label :for="`${id}-prepared`">我已核对本人或有权同事完成本机下载校验、CA、ACL 与运行准备</label></div>
      <p v-if="can('agents', 'credential', setup.agent)">准备可由有下载权限的同事完成；此确认不会授予下载权限或自动确认准备，也不会自动签发材料。</p>
      <el-button native-type="button" :disabled="busy || !available" @click="changeStep(2)">下一步：注册与上线</el-button>
    </article>
    <article v-if="step === 2">
      <h3 ref="stepHeading" tabindex="-1">注册与上线</h3>
      <p>仅在完成非秘密准备后生成当前两分钟材料。材料只显示一次，不写入 URL 或浏览器持久存储。</p>
      <p v-if="!can('agents', 'credential', setup.agent)">当前账号没有凭据权限。请有权同事继续；不会自动加权或代发材料。</p>
      <template v-else>
        <p v-if="registration">注册记录：{{ registrationText(registration.state) }}；代次 {{ registration.generation }}<span v-if="registration.expiresAt">，有效至 {{ registration.expiresAt }}</span>。</p>
        <p>服务器显示“已注册”不能证明本机凭据已落盘。若材料丢失、已消费但落盘失败或响应不明，先核对，再显式轮换到新私有路径；不能重复消费旧材料。</p>
        <div class="tunnel-actions"><el-button native-type="button" :disabled="!usable || busy || reading || !!unknown" @click="checkRegistration">核对注册记录</el-button><el-button native-type="button" :disabled="!usable || busy || reading || !!unknown || !localPrepared || !status" @click="issueMaterial">生成 / 轮换一次性材料</el-button></div>
        <p v-if="!localPrepared">请先返回下载步骤确认本机准备。关闭页面后需要重新确认，不会重新签发材料。</p>
      </template>
      <p>在 Agent 主机用私有材料文件执行注册，再启动独立 Agent。设备必须与此控制面的 Source/Build 和 capability 匹配，旧版本不会回退接入。</p>
      <details><summary>私有材料注册与启动命令</summary><pre class="tunnel-command"><code>{{ registerCommands }}</code></pre><p>注册报结果未知或本地落盘失败时先在本页核对；不要重复消费旧材料。确认需要恢复时显式轮换，并修改配置到新的私有 credential 文件名后重新准备。</p></details>
      <div class="tunnel-actions"><el-button native-type="button" :disabled="busy" @click="changeStep(1)">返回下载与本机准备</el-button><el-button native-type="button" :disabled="busy || !available" @click="changeStep(3)">下一步：指定验证</el-button></div>
    </article>
    <article v-if="step === 3">
      <h3 ref="stepHeading" tabindex="-1">指定验证与打开应用</h3>
      <p>将核对当前连接、配置和站点全部启用应用；任一失败则不准入。HTTP 401/503 只代表可达，不代表业务健康。</p>
      <p v-if="!can('agents', 'verify', setup.agent)">需要指定验证及完整目标读取/探测权限。请将设备标识 <EntityId :value="setup.agent.id" /> 交给有权同事；来源登录或租户所有者名称都不会替代这些权限。</p>
      <p v-if="verification">{{ verification.state === 'admitted' ? '当前连接已验证。' : '仍待验证。' }} {{ verification.code }} / {{ verification.stage }}；关联标识 <EntityId :value="verification.requestId" />。</p>
      <p v-if="verification && verification.state !== 'admitted'">请在 Agent 主机对已批准目标运行 starteredge diagnose，按有限 code/stage 修正本机 ACL、DNS 或 TLS，再显式验证。诊断不会自动放宽规则。</p>
      <div v-if="verification?.failureApplicationId" class="tunnel-failure" role="group" aria-label="失败应用"><p>站点完整目标集中的失败应用：<EntityId :value="verification.failureApplicationId" /><span v-if="failureApplication"> · {{ failureApplication.title }}</span>。当前接入应用正常也不能略过它。</p><p v-if="!diagnosticTarget || !can('applications', 'diagnostics', diagnosticTarget)">需要该应用的独立诊断权限；请将此标识交给有权同事核对、修正，或由有权人员明确停用故障目标后重新验证。</p></div>
      <p v-if="diagnosis">诊断应用：<EntityId :value="diagnosis.applicationId" />；诊断：{{ diagnosis.code }} / {{ diagnosis.stage }}；关联标识 <EntityId :value="diagnosis.requestId" />。{{ diagnosis.reachable ? '目标可达；业务健康仍需单独检查。' : '按本机诊断核对已批准目标，不自动扩大 ACL。' }}</p>
      <div class="tunnel-actions"><el-button v-if="diagnosticTarget && can('applications', 'diagnostics', diagnosticTarget)" native-type="button" :disabled="!usable || busy || reading || !!unknown" @click="diagnose">{{ verification?.failureApplicationId ? '查看失败应用诊断' : '查看分层诊断' }}</el-button><el-button v-if="can('agents', 'verify', setup.agent)" native-type="button" :disabled="!usable || busy || reading || !!unknown || !status?.online" @click="verify">指定验证并准入</el-button><el-button v-if="can('applications', 'connect', setup.application)" native-type="button" type="primary" :disabled="!usable || busy || reading || !!unknown || status?.state !== 'admitted'" @click="launch">打开应用</el-button></div>
      <p>短断线后先复验固定批准目标再恢复；目标或安全配置变化需要重新批准，不重放原业务写入。边缘业务应用仍使用自己的认证与权限。</p>
      <el-button native-type="button" :disabled="busy" @click="changeStep(2)">返回注册与上线</el-button>
    </article>
    <EnrollmentDialog ref="materialDialog" />
  </section>
</template>
<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import EntityId from '@/components/starter/EntityId.vue'
import { canAct } from '@/starter/permissions'
import { session } from '@/starter/session'
import { confirmAction, errorText, usePageContext, usePageLoader } from '@/starter/page'
import { agentPreparation, agentArtifact, agentStatus, registrationStatus, rotateAgent, verifyAgent, launchApplication, diagnoseApplication, getApplication } from '@/api/starter/tunnel'
import EnrollmentDialog from './EnrollmentDialog.vue'
const props = defineProps({ setup: { type: Object, required: true }, blocked: Boolean })
const emit = defineEmits(['dirty'])
const { tenant, principal, available } = usePageContext(), id = useId()
const step = ref(1), stepHeading = ref(null), errorSummary = ref(null), materialDialog = ref(null)
const preparation = ref(null), status = ref(null), registration = ref(null), verification = ref(null), diagnosis = ref(null), failureApplication = ref(null)
const busy = ref(false), reading = ref(false), unknown = ref(''), error = ref(''), message = ref('')
const cidr = ref(''), localACL = ref(false), localPrepared = ref(false), artifactChecked = ref(false)
const steps = [{ id: 1, title: '下载与本机准备' }, { id: 2, title: '注册与上线' }, { id: 3, title: '指定验证与访问' }]
const diagnosticTarget = computed(() => verification.value?.failureApplicationId ? (failureApplication.value?.id === verification.value.failureApplicationId ? failureApplication.value : null) : props.setup.application)
const usable = computed(() => available.value && !props.blocked)
const preparationAction = computed(() => `/api/starter/tenants/${encodeURIComponent(tenant.value)}/tunnel/setups/${encodeURIComponent(props.setup.setup.id)}/preparation`)
const can = (kind, action, row) => canAct('tunnel', `${kind}.${action}`, row)
const stateText = value => ({ admitted: '在线，已准入', pending: '在线，待验证', recovering: '在线，复验中', offline: '离线', unregistered: '未注册', disabled: '已停用', site_disabled: '站点已停用' })[value] || '请核对'
const registrationText = value => ({ not_issued: '尚未签发', issued: '材料已签发，尚未消费', consumed: '材料已消费', expired: '材料已过期', registered: '服务器注册已完成' })[value] || '请核对'
let mounted = true, sequence = 0, revision = 0, operation = null, baseline = '', downloadURL = '', downloadTimer
const owns = own => mounted && operation === own && !own.abort.signal.aborted && session.current(own.stamp)
function clearURL() { clearTimeout(downloadTimer); if (downloadURL) URL.revokeObjectURL(downloadURL); downloadURL = '' }
function saveBlob(blob, name) { clearURL(); downloadURL = URL.createObjectURL(blob); const link = document.createElement('a'); link.href = downloadURL; link.download = name; link.click(); downloadTimer = setTimeout(clearURL, 1000) }
async function action(work, success, mutation = '') {
  if (!usable.value || busy.value || reading.value || unknown.value) return
  const own = { stamp: session.capture(), abort: new AbortController(), mutation }; operation = own; revision++; busy.value = true; error.value = ''; message.value = ''
  try { const result = await work(own.abort.signal); if (owns(own)) await success(result, own) }
  catch (err) { if (owns(own)) { if (mutation && (!err.response || err.response.status >= 500)) unknown.value = mutation; error.value = errorText(err); await nextTick(); if (owns(own)) errorSummary.value?.focus() } }
  finally { if (operation === own) { operation = null; if (mounted) busy.value = false } }
}
async function refresh() {
  if (!available.value) return
  const seq = ++sequence, stamp = session.capture(), observed = revision
  reading.value = true
  const current = () => mounted && seq === sequence && session.current(stamp) && observed === revision && !operation
  try {
    const result = await agentStatus(tenant.value, props.setup.agent.id)
    if (current()) status.value = result.data
    if (!preparation.value && can('agents', 'artifact', props.setup.agent)) { const result = await agentPreparation(tenant.value, props.setup.setup.id); if (current() && !preparation.value) { preparation.value = result.data; cidr.value = result.data.acl.suggestedCIDR; baseline = cidr.value } }
  } catch (err) { if (current()) error.value = errorText(err) } finally { if (mounted && seq === sequence) reading.value = false }
}
async function recover() {
  if (!usable.value || busy.value || reading.value) return
  const kind = unknown.value, own = { stamp: session.capture(), abort: new AbortController() }; operation = own; revision++; busy.value = true
  try { const result = kind === 'material' ? await registrationStatus(tenant.value, props.setup.agent.id, own.abort.signal) : await agentStatus(tenant.value, props.setup.agent.id, own.abort.signal); if (owns(own)) { if (kind === 'material') { registration.value = result.data; status.value = { ...status.value, agentVersion: result.data.agentVersion } } else status.value = result.data; unknown.value = ''; message.value = '已核对权威状态，未重放写入或重发材料。' } }
  catch (err) { if (owns(own)) error.value = errorText(err) }
  finally { if (operation === own) { operation = null; if (mounted) busy.value = false } }
  if (mounted && session.current(own.stamp) && !unknown.value) await refresh()
}
function cancelOperation() { if (!operation) return; if (operation.mutation) unknown.value = operation.mutation; operation.abort.abort(); message.value = operation.mutation ? '已取消等待；操作可能已经提交，请核对状态。' : '已取消下载或读取；不会提交写入。' }
async function changeStep(value) { if (busy.value || !available.value) return; const stamp = session.capture(); step.value = value; await nextTick(); if (mounted && session.current(stamp)) stepHeading.value?.focus() }
async function downloadArtifact() {
  if (!can('agents', 'artifact', props.setup.agent) || !preparation.value?.artifact) return
  await action(signal => agentArtifact(tenant.value, props.setup.agent.id, signal), async (response, own) => {
    const expected = preparation.value.artifact
    if (response.data.size !== expected.size || response.headers['x-starter-artifact-sha256'] !== expected.sha256) throw new Error('交付大小或摘要与批准构建不匹配')
    if (!crypto.subtle) { saveBlob(response.data, 'starteredge'); artifactChecked.value = false; message.value = '已请求下载；当前浏览器没有字节校验能力，必须在 Agent 主机按受信 manifest 核对 SHA256 后再确认准备。'; return }
    const digest = Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', await response.data.arrayBuffer())), b => b.toString(16).padStart(2, '0')).join('')
    if (!owns(own)) return
    if (digest !== expected.sha256) throw new Error('Agent 字节校验失败')
    saveBlob(response.data, 'starteredge'); artifactChecked.value = true; message.value = '已核对同批二进制并请求下载；本机安装前仍请核对 SHA256。'
  })
}
function downloadConfig() {
  if (!usable.value || busy.value || reading.value || !preparation.value || !localACL.value) return
  const config = { ...preparation.value.config, rules: [{ ...preparation.value.config.rules[0], cidr: cidr.value.trim() }] }
  saveBlob(new Blob([JSON.stringify(config, null, 2)], { type: 'application/json' }), `starteredge-config-${props.setup.agent.id}.json`)
  baseline = cidr.value; emit('dirty', false); message.value = '已请求下载非秘密样例。DNS、CIDR 和 CA 必须在 Agent 主机确认；不会自动修改本机规则。'
}
async function checkRegistration() { if (can('agents', 'credential', props.setup.agent)) await action(signal => registrationStatus(tenant.value, props.setup.agent.id, signal), result => { registration.value = result.data }) }
async function issueMaterial(event) {
  if (!can('agents', 'credential', props.setup.agent) || !localPrepared.value || !status.value || !usable.value || busy.value || unknown.value) return
  const invoker = event.currentTarget, stamp = session.capture()
  try {
    await confirmAction('生成当前两分钟材料将撤销旧代次。有效凭据的普通重启或升级不需轮换；未知结果必须先核对，丢失材料无法取回。', '生成 / 轮换一次性材料', { type: 'warning' })
    let material
    await action(signal => rotateAgent(tenant.value, { ...props.setup.agent, version: status.value.agentVersion }, signal), result => { material = result.data; status.value = { ...status.value, online: false, state: 'unregistered', agentVersion: material.version }; registration.value = { state: 'issued', agentVersion: material.version, generation: material.generation, expiresAt: material.expiresAt } }, 'material')
    await nextTick()
    if (material && mounted && session.current(stamp) && usable.value && can('agents', 'credential', props.setup.agent)) materialDialog.value.show(material, invoker)
  } catch (err) { if (mounted && session.current(stamp) && err !== 'cancel' && err !== 'close') error.value = errorText(err) }
}
async function verify() {
  if (!can('agents', 'verify', props.setup.agent) || !status.value?.online) return
  const input = { agentVersion: status.value.agentVersion, approvalVersion: status.value.approvalVersion }
  await action(signal => verifyAgent(tenant.value, props.setup.agent.id, input, signal), async (result, own) => {
    const current = await agentStatus(tenant.value, props.setup.agent.id, own.abort.signal)
    if (!owns(own)) return
    verification.value = result.data; status.value = current.data; failureApplication.value = null; diagnosis.value = null
    if (result.data.failureApplicationId) {
      // The finite reference is only a selector. Read and diagnostics each use
      // their own live server authorization; never infer B's owner from setup A.
      try { const failed = await getApplication(tenant.value, result.data.failureApplicationId, own.abort.signal); if (owns(own) && failed.data.siteId === props.setup.site.id) failureApplication.value = failed.data }
      catch { if (owns(own)) message.value = '无法确认失败应用的当前可见信息，请凭失败标识交接核对；不会改为诊断当前应用。' }
    }
  }, 'verify')
}
async function diagnose() {
  const target = diagnosticTarget.value
  if (!target || !can('applications', 'diagnostics', target)) return
  await action(signal => diagnoseApplication(tenant.value, target.id, signal), result => { diagnosis.value = { ...result.data, applicationId: target.id } })
}
const installCommands = computed(() => {
  if (!preparation.value?.artifact) return ''
  const agent = props.setup.agent.id, sha = preparation.value.artifact.sha256
  return `# 在 Ubuntu 24.04 Linux/amd64 Agent 主机，先核对受信 SHA256；不执行未知 binary
sha256sum ./starteredge
# 预期：${sha}
chmod 0755 ./starteredge
# 先核对配置全部 ACL；/absolute/control-ca.pem 替换为本机受信 CA bundle
sudo ./starteredge service-install -instance ${agent} -version 0 -config "$(pwd)/starteredge-config-${agent}.json" -ca-file /absolute/control-ca.pem -binary-sha256 ${sha} -approve-local-acl
sudo ./starteredge service-status -instance ${agent}`
})
const registerCommands = computed(() => {
  const agent = props.setup.agent.id
  return `# 仅在准备成功后生成材料，私有文件 chmod 0600；N 替换为 service-status 的 version
sudo ./starteredge service-register -instance ${agent} -version N -enrollment-file /private/enrollment.json
# 仅在注册已确认成功后，清除自己选定的私有材料文件
sudo ./starteredge service-start -instance ${agent} -version N
sudo ./starteredge service-status -instance ${agent}`
})
async function launch() {
  if (!usable.value || busy.value || reading.value || unknown.value || status.value?.state !== 'admitted' || !can('applications', 'connect', props.setup.application)) return
  const popup = window.open('about:blank', '_blank'); if (!popup) { error.value = '请允许本站打开应用窗口后再操作。'; return } popup.opener = null
  let opened = false
  await action(() => launchApplication(tenant.value, props.setup.application), response => { const url = new URL(response.data.entryURL); if (url.protocol !== 'https:' || url.host !== props.setup.application.publicHost || url.pathname !== '/_starter/entry' || url.username || url.password) throw new Error('应用入口与批准主机不匹配'); popup.location.replace(url.href); opened = true })
  if (!opened) popup.close()
}
function reset() { sequence++; revision++; operation?.abort.abort(); operation = null; busy.value = false; preparation.value = null; status.value = null; registration.value = null; verification.value = null; diagnosis.value = null; failureApplication.value = null; unknown.value = ''; cidr.value = ''; baseline = ''; localACL.value = false; localPrepared.value = false; artifactChecked.value = false; step.value = 1; materialDialog.value?.close(); clearURL(); emit('dirty', false); refresh() }
watch(cidr, value => emit('dirty', !!preparation.value && value !== baseline))
watch([tenant, principal, () => props.setup.setup.id, () => props.setup.application.routingRevision], reset)
usePageLoader(refresh)
onMounted(refresh)
onBeforeUnmount(() => { mounted = false; sequence++; operation?.abort.abort(); operation = null; materialDialog.value?.close(); clearURL(); emit('dirty', false) })
defineExpose({ showPreparation: () => changeStep(1) })
</script>
