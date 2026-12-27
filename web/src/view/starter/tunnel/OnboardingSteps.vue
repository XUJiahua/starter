<template>
  <slot v-if="managementOnly" name="summary" />
  <section v-else class="tunnel-onboarding-steps" :aria-labelledby="`${id}-title`">
    <h2 :id="`${id}-title`" class="tunnel-sr-only">应用接入状态</h2>
    <div class="tunnel-task-grid"><div class="tunnel-main-task">
      <p v-if="blocked" class="tunnel-notice">请先保存或核对应用编辑，再继续设备操作。安装准备和注册结果不会自动重放。</p>
      <p v-if="message" role="status" class="tunnel-notice">{{ message }}</p>
      <p v-if="error" ref="errorSummary" class="tunnel-notice is-error" role="alert" tabindex="-1">{{ error }}</p>
      <div v-if="unknown" class="tunnel-notice"><h3>上次操作结果待核对</h3><p>{{ unknown === 'unapprove-conflict' ? '准入版本已变化，请先核对当前版本。' : `上次${unknown === 'material' ? '注册码签发' : unknown === 'verify-status' ? '验证后的连接状态读取' : unknown === 'unapprove-status' ? '撤准入后的连接状态读取' : '验证或撤准入'}结果不明确。` }}先核对服务器状态；不会再次提交原操作。</p><el-button native-type="button" :disabled="busy || reading || !available" @click="recover">核对上次操作</el-button></div>
      <section v-if="panel === 'overview'" class="tunnel-card tunnel-overview" :aria-labelledby="`${id}-overview`">
        <div class="tunnel-overview-intro"><span class="tunnel-overview-icon"><el-icon><CircleCheck v-if="admitted" /><Clock v-else /></el-icon></span><div><h2 :id="`${id}-overview`" ref="overviewHeading" tabindex="-1">{{ summary.label }}</h2><p class="tunnel-help">{{ admitted ? '连接验证已完成。打开应用后，请按目标网站要求登录。' : status ? '配置已保存。继续完成主机准备、连接或验证，不必重新创建应用。' : '正在读取当前接入状态；尚不能确认连接或准入。' }}</p></div></div>
        <div class="tunnel-actions tunnel-main-actions"><el-button v-if="admitted && can('applications', 'connect', setup.application)" type="primary" native-type="button" :disabled="!usable || busy || reading || !!unknown" @click="launch">打开应用 <el-icon><ArrowRight /></el-icon></el-button><el-button :type="admitted && can('applications', 'connect', setup.application) ? undefined : 'primary'" native-type="button" :disabled="busy || !available" @click="changeStep(suggestedStep)">{{ admitted ? '管理接入' : '继续完成接入' }}</el-button></div>
        <p v-if="admitted && !can('applications', 'connect', setup.application)" class="tunnel-help">已准入不代表你有应用连接权限；请联系有权人员处理。</p>
        <dl class="tunnel-connection-facts"><div><dt>Agent 连接</dt><dd><StatusBadge :label="currentStatus ? status.online ? 'Agent 在线' : stateText(status.state) : '尚未核对'" :tone="currentStatus && status.online ? 'success' : 'neutral'" /></dd></div><div><dt>当前准入</dt><dd><StatusBadge :label="admitted ? '已准入' : currentStatus && status.state === 'recovering' ? '复验中' : unknown || setupUnknown || !statusReady ? '结果待核对' : '尚未准入'" :tone="admitted ? 'success' : 'neutral'" /></dd></div><div><dt>目标可达性</dt><dd><StatusBadge :label="targetFact.label" :tone="targetFact.tone" /></dd></div></dl>
        <p class="tunnel-help tunnel-health-note">在线、准入与目标可达是不同事实。可达不代表业务健康；HTTP 401 / 503 也可能可达。</p>
        <div class="tunnel-overview-footer"><el-button native-type="button" text :disabled="busy || reading || !available" @click="refresh">刷新接入状态</el-button><el-button native-type="button" text :disabled="busy || !available" @click="showMaintenance">维护接入 <el-icon><ArrowRight /></el-icon></el-button><el-button native-type="button" text :disabled="busy || !available" @click="changeStep(1)">查看安装步骤 <el-icon><ArrowRight /></el-icon></el-button></div>
      </section>
      <section v-show="panel === 'maintenance'" class="tunnel-card tunnel-maintenance" :aria-labelledby="`${id}-maintenance`">
        <header><div><h2 :id="`${id}-maintenance`" ref="maintenanceHeading" tabindex="-1">维护接入</h2><p class="tunnel-help">接入位置：{{ setup.site.title }}</p></div><el-button native-type="button" :disabled="busy" @click="showOverview">返回应用概览</el-button></header>
        <dl class="tunnel-summary"><dt>Agent 连接</dt><dd><StatusBadge :label="currentStatus ? status.online ? 'Agent 在线' : stateText(status.state) : '尚未核对'" :tone="currentStatus && status.online ? 'success' : 'neutral'" /></dd><dt>当前准入</dt><dd><StatusBadge :label="admitted ? '已准入' : currentStatus ? stateText(status.state) : '结果待核对'" :tone="admitted ? 'success' : 'neutral'" /></dd><dt>目标可达性</dt><dd><StatusBadge :label="targetFact.label" :tone="targetFact.tone" /></dd><dt>业务健康</dt><dd>独立检查与按时间记录，不由在线或准入推断</dd></dl>
        <p v-if="currentStatus && statusCheckedAt" class="tunnel-help">本页连接状态核对时间：<RecordTime :value="statusCheckedAt" />。这不是持续在线或历史健康保证。</p>
        <p v-else class="tunnel-help">当前连接结果尚未核对；不会把未知当成离线或沿用旧准入。</p>
        <div class="tunnel-actions"><el-button native-type="button" :disabled="busy || reading || !available" @click="unknown ? recover() : refresh()">{{ unknown ? '核对上次操作' : '核对当前连接' }}</el-button><el-button v-if="busy" native-type="button" @click="cancelOperation">取消等待并核对</el-button></div>
        <section class="tunnel-maintenance-task" :aria-labelledby="`${id}-reconnect`"><h3 :id="`${id}-reconnect`">恢复连接与本机配置</h3><p>普通刷新、服务重启或短断线不需要轮换有效凭据。先在 Agent 主机核对服务、控制面证书和 WSS；重新连接后会复验已批准目标，不重放业务写入。</p><p>修改本机 ACL 后需重启并重新验证。此页不会修改主机文件或扩大规则；改应用地址或名称请在“接入配置已保存”中选择“修改配置”。</p><div class="tunnel-actions"><el-button native-type="button" :disabled="busy || !available" @click="changeStep(1)">查看本机配置与安装步骤</el-button><el-button native-type="button" :disabled="busy || !available" @click="changeStep(3)">前往指定验证</el-button></div></section>
        <section class="tunnel-maintenance-task" :aria-labelledby="`${id}-diagnose`"><h3 :id="`${id}-diagnose`">核对目标响应</h3><p>目标可达与业务健康不同。HTTP 401 / 503 也可能可达；本次诊断不代替健康配置、历史或目标应用自己的登录。</p><DiagnosisResult v-if="diagnosis" :key="diagnosis.requestId" :result="diagnosis" /><el-button v-if="diagnosticTarget && can('applications', 'diagnostics', diagnosticTarget)" native-type="button" :disabled="!usable || busy || reading || !!unknown" @click="diagnose">{{ verification?.failureApplicationId ? '查看失败应用诊断' : '查看分层诊断' }}</el-button><p v-else class="tunnel-help">目标诊断需要该应用的独立诊断权限；不会改查其他应用或自动加权。</p></section>
        <section class="tunnel-maintenance-task"><h3>业务健康与历史</h3><p>为当前目标明确配置 HEAD / GET 检查，查看本次结果和有限历史；配置、检查、历史与后台授权分别查权。</p><el-button native-type="button" :disabled="busy || !available" @click="showHealth">业务健康与历史</el-button></section>
        <section class="tunnel-maintenance-task tunnel-maintenance-danger" :aria-labelledby="`${id}-unapprove`"><h3 :id="`${id}-unapprove`">暂停设备的业务准入</h3><p>撤销 {{ setup.agent.title }} 的准入会中断 {{ setup.site.title }} 全部启用应用的访问与活动流，不只影响此应用。注册凭据仍保留；修正后由有权人员重新指定验证。</p><el-button v-if="can('agents', 'unapprove', setup.agent)" native-type="button" type="danger" plain :disabled="!usable || busy || reading || confirmingMaintenance || !!unknown || !currentStatus || !status.approvalVersion" @click="unapprove">撤销此设备准入</el-button><p v-else class="tunnel-help">需要设备验证权限及关联读取权限；普通读取或连接权限不能撤准入。</p></section>
      </section>
      <HealthPanel ref="healthPanel" :application="setup.application" :active="panel === 'health'" :admitted="admitted" :blocked="blocked || !!unknown || !!setupUnknown" :connection-stamp="targetStamp()" @back="showMaintenance" @busy="healthBusy = $event" @dirty="healthDirty = $event" />
      <section v-show="panel === 'steps'" class="tunnel-card tunnel-step-card" aria-label="应用接入向导">
        <nav aria-label="应用接入步骤"><ol class="tunnel-step-list"><li v-for="item in steps" :key="item.id"><button type="button" :aria-label="`${item.id}. ${item.title}`" :aria-current="step === item.id ? 'step' : undefined" :disabled="busy || !available" @click="changeStep(item.id)"><span class="tunnel-step-number">{{ item.id }}</span>{{ item.title }}</button></li></ol></nav>
        <div class="tunnel-step-status"><span v-if="currentStatus">设备：{{ stateText(status.state) }}</span><span v-else>当前连接状态尚未核对</span><el-button native-type="button" text :disabled="busy || reading || !available" @click="unknown ? recover() : refresh()">{{ unknown ? '核对上次操作' : '刷新接入状态' }}</el-button><el-button v-if="busy" native-type="button" @click="cancelOperation">取消等待并核对</el-button></div>
    <article v-if="step === 1">
      <h2 ref="stepHeading" tabindex="-1">下载与本机准备</h2><p class="tunnel-help">在 {{ setup.site.title }} 的主机准备好安装包、配置和信任，再生成注册码。</p>
      <p v-if="!can('agents', 'artifact', setup.agent)">需要设备下载权限；可将设备标识 <EntityId :value="setup.agent.id" /> 交给有权同事继续，不需要先取得注册码。</p>
      <template v-else-if="preparation">
        <p v-if="!preparation.artifact">部署人员尚未配置同批 Agent 交付包。请先完成交付配置，不能拿旧版本或未知二进制替代。</p>
        <template v-else>
          <p v-if="installCommands">安装目标为 <strong>Linux/{{ preparation.build.goarch }}</strong>，请先确认 Agent 主机架构与此构建一致。</p>
          <p v-else role="alert">无法确认 Agent 的平台或校验值。请联系部署人员核对同批交付包。</p>
          <el-button native-type="button" :disabled="!installCommands || !usable || busy || reading" @click="downloadArtifact">下载并校验 Agent</el-button>
          <p v-if="artifactChecked">浏览器已核对下载字节与本构建 SHA256；请在 Agent 主机继续校验并安装。</p>
        </template>
        <form method="post" :action="preparationAction" :aria-labelledby="`${id}-acl`" @submit.prevent="downloadConfig">
          <h3 :id="`${id}-acl`">准备非秘密配置</h3>
          <p :id="`${id}-acl-help`">{{ preparation.acl.host }}:{{ preparation.acl.port }}。{{ preparation.acl.needsLocalDNS ? '须在 Agent 主机核对 DNS 后填写明确 CIDR；不提供全网段默认值。' : '建议仅放行该目标的精确地址。' }} 此页面不会修改主机 ACL。</p>
          <!-- Encode the pattern colon so UnoCSS does not extract it as a utility. -->
          <fieldset :disabled="!usable || busy || reading"><legend>本机配置建议</legend><div class="tunnel-field"><label :for="`${id}-cidr`">允许 Agent 访问的内网地址（必填）</label><input :id="`${id}-cidr`" v-model="cidr" name="cidr" required maxlength="100" pattern="[0-9A-Fa-f&#58;.]+/[0-9]{1,3}" autocorrect="off" autocapitalize="none" :spellcheck="false" :aria-describedby="`${id}-acl-help`" :placeholder="preparation.acl.suggestedCIDR || '先在 Agent 主机核对 DNS'" /></div>
            <div class="tunnel-checkbox"><input :id="`${id}-acl-confirm`" v-model="localACL" name="localACL" type="checkbox" required /><label :for="`${id}-acl-confirm`">我会在 Agent 主机核对并明确批准这份规则，不扩大其他规则</label></div>
            <el-button native-type="submit" :disabled="busy">下载非秘密配置</el-button>
          </fieldset>
        </form>
        <details class="tunnel-help-disclosure"><summary>私有文件与已有配置说明</summary>        <p>先准备私有目录和独立 starteredge；不用在内网安装另一套 Starter、数据库或 Vue。</p>
        <p>已有有效运行凭据可以保留；普通重启或同批二进制升级不需要重新注册。新增目标时，在本机保留其他批准规则并追加所需 ACL，不能用单目标样例覆盖现有配置。</p>
        <p>控制面证书由系统受信 CA 校验，无需另配 CA 文件。运行凭据使用独立私有文件 <code>{{ preparation.config.credentialFile }}</code>。文件和凭据都应由本机操作者按交付步骤设置权限。</p>
</details>
        <details v-if="installCommands"><summary>前台运行的本机准备</summary>
          <p>核对发布包 SHA256、可执行权限和本机 ACL。将配置放入当前用户的私有目录 <code>~/.config/starteredge/{{ setup.agent.id }}/edge.json</code>（已设置 XDG_CONFIG_HOME 时以该目录为准）。将 credentialFile 设为本人可写的私有目录下的绝对路径，目录权限 0700。</p>
        </details>
        <details v-if="installCommands" class="tunnel-install"><summary>Ubuntu 24.04 / systemd 本机安装步骤</summary><p>首次安装 version=0；已有安装先 stop，并使用 status 返回的精确版本，保留有效凭据。准备不会启动服务、签发材料或注册。未知结果先 status，不自动重放 install。安装助手最多保留两个 slot；未发布失败目录按 status 的精确 slot 引用清理，未知文件拒绝清理。</p><pre class="tunnel-command"><code>{{ installCommands }}</code></pre><el-button native-type="button" @click="copyText(installCommands, '安装命令')">复制安装命令</el-button><p>请只在自己有权操作的 Agent 主机执行；不要跳过校验值或本机 ACL 确认。</p></details>
      </template>
      <div v-if="can('agents', 'credential', setup.agent)" class="tunnel-checkbox"><input :id="`${id}-prepared`" v-model="localPrepared" name="localPrepared" type="checkbox" :disabled="!usable || busy || reading || !!unknown" /><label :for="`${id}-prepared`">我已核对本人或有权同事完成本机下载校验、CA、ACL 与运行准备</label></div>
      <p v-if="can('agents', 'credential', setup.agent)">准备可由有下载权限的同事完成；此确认不会授予下载权限或自动确认准备，也不会自动签发注册码。</p>
<div class="tunnel-step-footer"><el-button native-type="button" :disabled="busy" @click="showOverview">返回应用概览</el-button><el-button type="primary" native-type="button" :disabled="busy || !available" @click="changeStep(2)">下一步：注册与上线</el-button></div>
    </article>
    <article v-if="step === 2">
      <h2 ref="stepHeading" tabindex="-1">注册与上线</h2>
      <p v-if="!can('agents', 'credential', setup.agent)">{{ t('tunnel.enroll.noPermission') }}</p>
      <template v-else>
        <p>{{ t('tunnel.enroll.prepare') }}</p>
        <p v-if="registration">{{ t('tunnel.enroll.record', { state: t(`tunnel.enroll.status.${registration.state}`) }) }} · {{ t('tunnel.enroll.generation', { generation: registration.generation }) }}</p>
        <div class="tunnel-actions">
          <el-button type="primary" native-type="button" :disabled="!usable || busy || reading || !!unknown || !localPrepared || !currentStatus || !setup.site.enabled || !setup.agent.enabled" @click="issueMaterial">{{ issueLabel }}</el-button>
          <el-button native-type="button" :disabled="!usable || busy || reading || !!unknown" @click="checkRegistration">{{ t('tunnel.enroll.check') }}</el-button>
        </div>
        <p v-if="!localPrepared">{{ t('tunnel.enroll.needsPreparation') }}</p>
      </template>
      <p>{{ t('tunnel.enroll.restart') }}</p>
      <details v-if="startCommands">
        <summary>{{ t('tunnel.enroll.start') }}</summary>
        <p>{{ t('tunnel.enroll.beforeStart') }}</p>
        <pre class="tunnel-command"><code>{{ startCommands }}</code></pre>
      </details>
      <div class="tunnel-step-footer"><el-button native-type="button" :disabled="busy" @click="changeStep(1)">返回下载与本机准备</el-button><el-button type="primary" native-type="button" :disabled="busy || !available" @click="changeStep(3)">下一步：指定验证</el-button></div>
    </article>
    <article v-if="step === 3">
      <h2 ref="stepHeading" tabindex="-1">指定验证与打开应用</h2>
      <p>将核对当前连接、配置和站点全部启用应用；任一失败则不准入。HTTP 401/503 只代表可达，不代表业务健康。</p>
      <p v-if="!can('agents', 'verify', setup.agent)">需要指定验证及完整目标读取/探测权限。请将设备标识 <EntityId :value="setup.agent.id" /> 交给有权同事；来源登录或租户所有者名称都不会替代这些权限。</p>
      <p v-if="verification">{{ verification.state === 'admitted' ? admitted ? '当前连接已验证。' : '本次验证返回通过；当前准入请以连接状态为准。' : '仍待验证。' }} {{ verification.code }} / {{ verification.stage }}；关联标识 <EntityId :value="verification.requestId" />。</p>
      <p v-if="verification && verification.state !== 'admitted'">请在 Agent 主机对已批准目标运行 starteredge diagnose，按有限 code/stage 修正本机 ACL、DNS 或 TLS，再显式验证。诊断不会自动放宽规则。</p>
      <div v-if="verification?.failureApplicationId" class="tunnel-failure" role="group" aria-label="失败应用"><p>站点完整目标集中的失败应用：<EntityId :value="verification.failureApplicationId" /><span v-if="failureApplication"> · {{ failureApplication.title }}</span>。当前接入应用正常也不能略过它。</p><p v-if="!diagnosticTarget || !can('applications', 'diagnostics', diagnosticTarget)">需要该应用的独立诊断权限；请将此标识交给有权同事核对、修正，或由有权人员明确停用故障目标后重新验证。</p></div>
      <DiagnosisResult v-if="diagnosis" :key="diagnosis.requestId" :result="diagnosis" />
      <div class="tunnel-actions"><el-button v-if="diagnosticTarget && can('applications', 'diagnostics', diagnosticTarget)" native-type="button" :disabled="!usable || busy || reading || !!unknown" @click="diagnose">{{ verification?.failureApplicationId ? '查看失败应用诊断' : '查看分层诊断' }}</el-button><el-button v-if="can('agents', 'verify', setup.agent)" native-type="button" :disabled="!usable || busy || reading || !!unknown || !statusReady || !status?.online" @click="verify">指定验证并准入</el-button><el-button v-if="can('applications', 'connect', setup.application)" native-type="button" type="primary" :disabled="!usable || busy || reading || !!unknown || !admitted" @click="launch">打开应用</el-button></div>
      <p>短断线后先复验固定批准目标再恢复；目标或安全配置变化需要重新批准，不重放原业务写入。边缘业务应用仍使用自己的认证与权限。</p>
<div class="tunnel-step-footer"><el-button native-type="button" :disabled="busy" @click="changeStep(2)">返回注册与上线</el-button><el-button native-type="button" :disabled="busy" @click="showOverview">返回应用概览</el-button></div>
    </article>

      </section>
      <details v-if="preparation?.artifact" class="tunnel-card tunnel-deployment"><summary>部署信息 · {{ preparation.build?.goos }}/{{ preparation.build?.goarch }}</summary><dl class="tunnel-summary"><dt>Source</dt><dd><EntityId :value="preparation.build.revision" /></dd><dt>Build</dt><dd><EntityId :value="preparation.build.buildId" /></dd><dt>SHA256</dt><dd><EntityId :value="preparation.artifact.sha256" /></dd><dt>大小</dt><dd>{{ preparation.artifact.size }} bytes</dd></dl><p class="tunnel-help">正式安装前核对受信清单与完整 SHA256。下载校验不会代替 Agent 主机上的 CA 和 ACL 确认。</p></details>
    </div><slot name="summary" /></div>
    <EnrollmentDialog ref="materialDialog" @checked="registration = $event" />
    <dialog ref="copyDialog" class="tunnel-copy-dialog" :aria-labelledby="`${id}-copy-title`" @close="closeCopy"><h2 :id="`${id}-copy-title`">{{ copyLabel }}</h2><p>{{ copyFallback ? '浏览器未允许复制。以下是完整原值，可手动复制。' : '已复制完整原值。' }}</p><label :for="`${id}-copy-value`">{{ copyLabel }}原值</label><textarea :id="`${id}-copy-value`" ref="copyInput" :value="copyValue" readonly rows="7" @focus="$event.target.select()" /><el-button native-type="button" @click="copyDialog?.close()">返回</el-button></dialog>
  </section>
</template>
<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import { CircleCheck, Clock, ArrowRight } from '@element-plus/icons-vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import RecordTime from '@/components/starter/RecordTime.vue'
import DiagnosisResult from './DiagnosisResult.vue'
import HealthPanel from './HealthPanel.vue'
import { discardOptions, useModalPause } from '@/starter/presentation'
import EntityId from '@/components/starter/EntityId.vue'
import { canAct } from '@/starter/permissions'
import { installAgentCommands, validAgentId } from '@/starter/tunnel-install'
import { t } from '@/starter/locale'
import { epochs, session } from '@/starter/session'
import { confirmAction, errorText, usePageContext, usePageLoader } from '@/starter/page'
import { agentPreparation, agentArtifact, agentStatus, registrationStatus, rotateAgent, verifyAgent, unapproveAgent, launchApplication, diagnoseApplication, getApplication } from '@/api/starter/tunnel'
import EnrollmentDialog from './EnrollmentDialog.vue'
const props = defineProps({ managementOnly: Boolean, setup: { type: Object, required: true }, blocked: Boolean, setupUnknown: Boolean })
const emit = defineEmits(['dirty', 'state'])
const { tenant, principal, available } = usePageContext(), id = useId()
const panel = ref('overview'), overviewHeading = ref(null)
const healthPanel = ref(null), healthBusy = ref(false), healthDirty = ref(false)
const maintenanceHeading = ref(null), confirmingMaintenance = ref(false), statusCheckedAt = ref('')
const step = ref(1), stepHeading = ref(null), errorSummary = ref(null), materialDialog = ref(null)
const preparation = ref(null), status = ref(null), registration = ref(null), verification = ref(null), diagnosis = ref(null), failureApplication = ref(null)
const busy = ref(false), reading = ref(false), unknown = ref(''), error = ref(''), message = ref('')
const cidr = ref(''), localACL = ref(false), localPrepared = ref(false), artifactChecked = ref(false)
const steps = [{ id: 1, title: '下载与本机准备' }, { id: 2, title: '注册与上线' }, { id: 3, title: '指定验证与访问' }]
const targetObservation = ref(null), statusReady = ref(false)
const copyDialog = ref(null), copyInput = ref(null), copyValue = ref(''), copyLabel = ref(''), copyFallback = ref(false), copyOpen = ref(false)
useModalPause(copyOpen)
const currentStatus = computed(() => !unknown.value && !props.setupUnknown && statusReady.value && !!status.value)
const admitted = computed(() => currentStatus.value && status.value.state === 'admitted')
const suggestedStep = computed(() => !status.value || status.value.state === 'unregistered' ? 1 : !status.value.online ? 2 : 3)
const summary = computed(() => ({ label: unknown.value || props.setupUnknown ? '结果待核对' : !statusReady.value ? '状态待核对' : admitted.value ? '应用已接入' : ({ disabled: '设备已停用', site_disabled: '接入位置已停用', recovering: '连接复验中' })[status.value.state] || '接入尚未完成', tone: admitted.value ? 'success' : unknown.value || props.setupUnknown ? 'warning' : 'neutral', busy: busy.value || healthBusy.value || confirmingMaintenance.value }))
const targetStamp = () => JSON.stringify([props.setup.application.id, props.setup.application.routingRevision, status.value?.agentVersion, status.value?.approvalVersion, status.value?.state, statusReady.value, unknown.value, props.setupUnknown])
const targetFact = computed(() => {
  const seen = targetObservation.value
  if (!statusReady.value || unknown.value || props.setupUnknown || !seen || seen.stamp !== targetStamp()) return { label: '尚未核对', tone: 'neutral' }
  return { label: seen.reachable ? seen.kind === 'verify' ? '本次验证时可达' : '本次诊断时可达' : '本次诊断未能访问', tone: seen.reachable ? 'success' : 'warning' }
})
watch(summary, value => emit('state', value), { immediate: true })
watch(targetStamp, () => { targetObservation.value = null; diagnosis.value = null }, { flush: 'sync' })
// Finite POST feedback is not a connection proof. Read/unknown transitions may
// hide current admission, but only these identity/configuration boundaries expire it.
watch([tenant, principal, () => epochs.sessionEpoch, () => epochs.viewEpoch, () => props.setup.setup.id, () => props.setup.site.id, () => props.setup.agent.id, () => props.setup.application.id, () => props.setup.application.routingRevision, () => status.value?.agentVersion, () => status.value?.approvalVersion], () => { verification.value = null; failureApplication.value = null }, { flush: 'sync' })
async function copyText(value, label) {
  const stamp = session.capture()
  try { await navigator.clipboard.writeText(value); if (mounted && session.current(stamp)) message.value = `已复制${label}完整原值。` }
  catch { if (!mounted || !session.current(stamp)) return; copyValue.value = value; copyLabel.value = label; copyFallback.value = true; copyDialog.value.showModal(); copyOpen.value = true; await nextTick(); copyInput.value?.focus(); copyInput.value?.select() }
}
function closeCopy() { copyValue.value = ''; copyOpen.value = false }
async function showOverview() { if (healthBusy.value) return; panel.value = 'overview'; await nextTick(); overviewHeading.value?.focus() }
async function showHealth() { if (busy.value || !available.value) return; panel.value = 'health' }
async function showMaintenance() { if (healthBusy.value || busy.value || !available.value) return; const stamp = session.capture(); panel.value = 'maintenance'; await nextTick(); if (mounted && session.current(stamp)) maintenanceHeading.value?.focus() }
const diagnosticTarget = computed(() => verification.value?.failureApplicationId ? (failureApplication.value?.id === verification.value.failureApplicationId ? failureApplication.value : null) : props.setup.application)
const usable = computed(() => available.value && !props.blocked)
const preparationAction = computed(() => `/api/starter/tenants/${encodeURIComponent(tenant.value)}/tunnel/setups/${encodeURIComponent(props.setup.setup.id)}/preparation`)
const can = (kind, action, row) => canAct('tunnel', `${kind}.${action}`, row)
const stateText = value => ({ admitted: '在线，已准入', pending: '在线，待验证', recovering: '在线，复验中', offline: '离线', unregistered: '未注册', disabled: '已停用', site_disabled: '站点已停用' })[value] || '请核对'
const issueLabel = computed(() => t(status.value?.state === 'unregistered' ? 'tunnel.enroll.issue' : 'tunnel.enroll.rotate'))
let mounted = true, sequence = 0, revision = 0, operation = null, baseline = '', downloadURL = '', downloadTimer
const owns = own => mounted && operation === own && !own.abort.signal.aborted && session.current(own.stamp)
function clearURL() { clearTimeout(downloadTimer); if (downloadURL) URL.revokeObjectURL(downloadURL); downloadURL = '' }
function saveBlob(blob, name) { clearURL(); downloadURL = URL.createObjectURL(blob); const link = document.createElement('a'); link.href = downloadURL; link.download = name; link.click(); downloadTimer = setTimeout(clearURL, 1000) }
async function action(work, success, mutation = '') {
  if (!usable.value || busy.value || reading.value || unknown.value) return
  const own = { stamp: session.capture(), abort: new AbortController(), mutation }; operation = own; revision++; busy.value = true; error.value = ''; message.value = ''
  try { const result = await work(own.abort.signal); if (owns(own)) await success(result, own) }
  catch (err) { if (owns(own)) { if (mutation && (!err.response || err.response.status >= 500)) unknown.value = own.confirmed ? `${mutation}-status` : mutation; if (mutation === 'unapprove' && err.response?.status === 409) { unknown.value = 'unapprove-conflict'; statusReady.value = false } error.value = errorText(err); await nextTick(); if (owns(own)) errorSummary.value?.focus() } }
  finally { if (operation === own) { operation = null; if (mounted) busy.value = false } }
}
async function refresh() {
  if (props.managementOnly) return
  if (!available.value) return
  const seq = ++sequence, stamp = session.capture(), observed = revision
  reading.value = true
  const current = () => mounted && seq === sequence && session.current(stamp) && observed === revision && !operation
  try {
    try {
      const result = await agentStatus(tenant.value, props.setup.agent.id)
      if (current()) { status.value = result.data; statusReady.value = true; statusCheckedAt.value = new Date().toISOString() }
    } catch (err) { if (current()) { statusReady.value = false; error.value = errorText(err) } }
    // Installation preparation has an independent permission and read outcome.
    // Its failure cannot invalidate a successfully read current connection.
    if (current() && !preparation.value && can('agents', 'artifact', props.setup.agent)) {
      try { const result = await agentPreparation(tenant.value, props.setup.setup.id); if (current() && !preparation.value) { preparation.value = result.data; cidr.value = result.data.acl.suggestedCIDR; baseline = cidr.value } }
      catch (err) { if (current()) error.value = errorText(err) }
    }
  } finally { if (mounted && seq === sequence) reading.value = false }
}
async function recover() {
  if (!usable.value || busy.value || reading.value) return
  const kind = unknown.value, own = { stamp: session.capture(), abort: new AbortController() }; operation = own; revision++; busy.value = true
  try { const result = kind === 'material' ? await registrationStatus(tenant.value, props.setup.agent.id, own.abort.signal) : await agentStatus(tenant.value, props.setup.agent.id, own.abort.signal); if (owns(own)) { if (kind === 'material') { statusReady.value = false; registration.value = result.data; status.value = { ...status.value, agentVersion: result.data.agentVersion } } else { status.value = result.data; statusReady.value = true; statusCheckedAt.value = new Date().toISOString() } unknown.value = ''; message.value = '已核对权威状态，未重放写入或重发注册码。' } }
  catch (err) { if (owns(own)) error.value = errorText(err) }
  finally { if (operation === own) { operation = null; if (mounted) busy.value = false } }
  if (mounted && session.current(own.stamp) && !unknown.value) await refresh()
}
function cancelOperation() { if (!operation) return; if (operation.mutation) unknown.value = operation.confirmed ? `${operation.mutation}-status` : operation.mutation; operation.abort.abort(); message.value = operation.confirmed ? '操作结果已返回；已取消后续读取，请核对当前连接状态。不会再次提交原操作。' : operation.mutation ? '已取消等待；操作可能已经提交，请核对状态。' : '已取消下载或读取；不会提交写入。' }
async function unapprove(event) {
  if (!usable.value || busy.value || reading.value || unknown.value || confirmingMaintenance.value || !currentStatus.value || !status.value.approvalVersion || !can('agents', 'unapprove', props.setup.agent)) return
  const stamp = session.capture(), version = status.value.approvalVersion, agent = props.setup.agent.id
  const selection = () => JSON.stringify([props.setup.setup.id, props.setup.site.id, props.setup.agent.id, props.setup.application.id, props.setup.application.routingRevision])
  const selected = selection(), invoker = event?.currentTarget
  let confirmed = false
  confirmingMaintenance.value = true
  try {
    await confirmAction(`撤销 ${props.setup.site.title} 的设备 ${props.setup.agent.title} 准入，将中断此站点全部启用应用的访问与活动流。保留注册凭据；重新指定验证后才能恢复。`, '撤销此设备准入？', discardOptions({ confirmButtonText: '撤销此设备准入', cancelButtonText: '保留准入', onVnodeUnmounted: () => {
      // The MessageBox promise settles before its leave transition releases
      // the focus trap. Vue's vnode unmount is the actual closed boundary.
      if (!mounted || !session.current(stamp) || !available.value || panel.value !== 'maintenance' || selection() !== selected) return
      if (confirmed || !invoker?.isConnected || invoker.disabled) maintenanceHeading.value?.focus()
      else invoker.focus()
    } }))
    confirmed = true
    if (!mounted || !session.current(stamp) || selection() !== selected || !currentStatus.value || status.value.approvalVersion !== version || !can('agents', 'unapprove', props.setup.agent)) return
    await action(signal => unapproveAgent(tenant.value, agent, version, signal), async (_, own) => {
      own.confirmed = true; statusReady.value = false; unknown.value = 'unapprove-status'
      const latest = await agentStatus(tenant.value, agent, own.abort.signal)
      if (owns(own)) { status.value = latest.data; statusReady.value = true; statusCheckedAt.value = new Date().toISOString(); unknown.value = ''; message.value = '已核对撤准入后的当前状态；未轮换凭据。修正后可重新指定验证。' }
    }, 'unapprove')
  } catch (err) { if (mounted && session.current(stamp) && err !== 'cancel' && err !== 'close') error.value = errorText(err) }
  finally { confirmingMaintenance.value = false }
}
async function changeStep(value) { if (busy.value || !available.value) return; const stamp = session.capture(); panel.value = 'steps'; step.value = value; await nextTick(); if (mounted && session.current(stamp)) stepHeading.value?.focus() }
async function downloadArtifact() {
  if (!can('agents', 'artifact', props.setup.agent) || !installCommands.value) return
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
  baseline = cidr.value; emit('dirty', healthDirty.value); message.value = '已请求下载非秘密样例。DNS 和 CIDR 必须在 Agent 主机确认；不会自动修改本机规则。'
}
async function checkRegistration() { if (can('agents', 'credential', props.setup.agent)) await action(signal => registrationStatus(tenant.value, props.setup.agent.id, signal), result => { registration.value = result.data }) }
async function issueMaterial(event) {
  if (!can('agents', 'credential', props.setup.agent) || !localPrepared.value || !status.value || !usable.value || busy.value || unknown.value) return
  const invoker = event.currentTarget, stamp = session.capture()
  try {
    const agent = props.setup.agent
    const version = status.value.agentVersion
    await confirmAction(t('tunnel.enroll.confirm'), issueLabel.value, { type: 'warning' })
    if (!mounted || !session.current(stamp) || !currentStatus.value || agent.id !== props.setup.agent.id ||
        !can('agents', 'credential', agent) || status.value.agentVersion !== version || !localPrepared.value) return
    let material
    await action(signal => rotateAgent(tenant.value, { id: agent.id, version }, signal), result => {
      material = result.data
      status.value = { ...status.value, online: false, state: 'unregistered', agentVersion: material.version }
      registration.value = { state: 'issued', agentVersion: material.version, generation: material.generation, expiresAt: material.expiresAt }
    }, 'material')
    await nextTick()
    if (material && mounted && session.current(stamp) && usable.value && material.agentId === props.setup.agent.id && can('agents', 'credential', props.setup.agent)) materialDialog.value.show(material, invoker)
  } catch (err) { if (mounted && session.current(stamp) && err !== 'cancel' && err !== 'close') error.value = errorText(err) }
}
async function verify() {
  if (!can('agents', 'verify', props.setup.agent) || !statusReady.value || !status.value?.online) return
  const input = { agentVersion: status.value.agentVersion, approvalVersion: status.value.approvalVersion }
  await action(signal => {
    targetObservation.value = null; verification.value = null; failureApplication.value = null; diagnosis.value = null
    return verifyAgent(tenant.value, props.setup.agent.id, input, signal)
  }, async (result, own) => {
    // A confirmed POST receipt survives cancellation of its later read, but
    // never supplies current admission or a target other than its finite B.
    own.confirmed = true; statusReady.value = false; verification.value = result.data
    let failed = null
    if (result.data.failureApplicationId) {
      try { const response = await getApplication(tenant.value, result.data.failureApplicationId, own.abort.signal); if (owns(own) && response.data.siteId === props.setup.site.id) { failed = response.data; failureApplication.value = failed } }
      catch { if (owns(own)) message.value = '无法确认失败应用的当前可见信息，请凭失败标识交接核对；不会改为诊断当前应用。' }
    }
    if (!owns(own)) return
    try {
      const current = await agentStatus(tenant.value, props.setup.agent.id, own.abort.signal)
      if (!owns(own)) return
      status.value = current.data; statusReady.value = true; statusCheckedAt.value = new Date().toISOString()
      if (current.data.agentVersion === result.data.agentVersion && current.data.approvalVersion === result.data.approvalVersion) {
        verification.value = result.data; failureApplication.value = failed
        if (result.data.state === 'admitted' && current.data.state === 'admitted') targetObservation.value = { stamp: targetStamp(), kind: 'verify', reachable: true }
      }
    } catch (err) {
      if (!owns(own)) return
      error.value = errorText(err); await nextTick(); if (owns(own)) errorSummary.value?.focus()
    }
  }, 'verify')
}
async function diagnose() {
  const target = diagnosticTarget.value
  if (!target || !can('applications', 'diagnostics', target)) return
  const observed = targetStamp()
  if (target.id === props.setup.application.id) targetObservation.value = null
  await action(signal => diagnoseApplication(tenant.value, target.id, signal), result => { diagnosis.value = { ...result.data, title: target.title, applicationId: target.id }; if (target.id === props.setup.application.id && observed === targetStamp()) targetObservation.value = { stamp: observed, kind: 'diagnosis', reachable: result.data.reachable } })
}
const installCommands = computed(() => installAgentCommands(props.setup.agent.id, preparation.value))
const startCommands = computed(() => {
  const agent = props.setup.agent.id
  if (!validAgentId(agent)) return ''
  return `sudo ./starteredge service-status -instance ${agent}
sudo ./starteredge service-start -instance ${agent} -version N

./starteredge run -instance ${agent}`
})
async function launch() {
  if (!usable.value || busy.value || reading.value || unknown.value || !admitted.value || !can('applications', 'connect', props.setup.application)) return
  const popup = window.open('about:blank', '_blank'); if (!popup) { error.value = '请允许本站打开应用窗口后再操作。'; return } popup.opener = null
  let opened = false
  await action(() => launchApplication(tenant.value, props.setup.application), response => { const url = new URL(response.data.entryURL); if (url.protocol !== 'https:' || url.host !== props.setup.application.publicHost || url.pathname !== '/_starter/entry' || url.username || url.password) throw new Error('应用入口与批准主机不匹配'); popup.location.replace(url.href); opened = true })
  if (!opened) popup.close()
}
function reset() { sequence++; revision++; operation?.abort.abort(); operation = null; busy.value = false; preparation.value = null; targetObservation.value = null; panel.value = 'overview'; statusReady.value = false; statusCheckedAt.value = ''; status.value = null; registration.value = null; verification.value = null; diagnosis.value = null; failureApplication.value = null; unknown.value = ''; cidr.value = ''; baseline = ''; localACL.value = false; localPrepared.value = false; artifactChecked.value = false; step.value = 1; materialDialog.value?.close(); copyDialog.value?.close(); closeCopy(); clearURL(); emit('dirty', healthDirty.value); refresh() }
watch([cidr, healthDirty], () => emit('dirty', healthDirty.value || !!preparation.value && cidr.value !== baseline))
watch([tenant, principal, () => props.setup.setup.id], reset)
watch(() => props.setup.application.routingRevision, () => { sequence++; revision++; operation?.abort.abort(); if (operation?.mutation) unknown.value = operation.mutation; operation = null; busy.value = false; targetObservation.value = null; verification.value = null; diagnosis.value = null; failureApplication.value = null; statusReady.value = false; status.value = null; preparation.value = null; panel.value = 'steps'; step.value = 3; refresh() })
usePageLoader(refresh)
onMounted(refresh)
onBeforeUnmount(() => { mounted = false; sequence++; operation?.abort.abort(); operation = null; materialDialog.value?.close(); copyDialog.value?.close(); closeCopy(); clearURL(); emit('dirty', false) })
defineExpose({ showPreparation: () => changeStep(1) })
</script>
