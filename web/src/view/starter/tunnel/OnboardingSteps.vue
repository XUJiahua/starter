<template>
  <slot v-if="managementOnly" name="summary" />
  <section v-else class="tunnel-onboarding-steps" :aria-labelledby="`${id}-title`">
    <h2 :id="`${id}-title`" class="tunnel-sr-only">{{ t('tunnel.setup.heading') }}</h2>
    <div class="tunnel-task-grid"><div class="tunnel-main-task">
      <p v-if="blocked" class="tunnel-notice">{{ t('tunnel.setup.blocked') }}</p>
      <p v-if="message" role="status" class="tunnel-notice">{{ message }}</p>
      <p v-if="error" ref="errorSummary" class="tunnel-notice is-error" role="alert" tabindex="-1">{{ error }}</p>
      <div v-if="unknown" class="tunnel-notice"><h3>{{ t('tunnel.setup.unknown') }}</h3><p>{{ unknown === 'material' ? t('tunnel.enroll.unknown') : t('tunnel.setup.unknownHelp') }}</p><el-button native-type="button" :disabled="busy || reading || !available" @click="recover">{{ t('tunnel.setup.checkPrevious') }}</el-button></div>
      <div v-if="blockedReason" role="status" class="tunnel-notice">
        <p>{{ t(blockedReason) }}</p>
        <RouterLink v-if="blockedReason === 'tunnel.enroll.siteDisabled'" :to="{ name: 'StarterTunnel', query: { tenant } }">{{ t('tunnel.site.manage') }}</RouterLink>
        <RouterLink v-else :to="{ name: 'StarterTunnelSite', params: { id: setup.site.id }, query: { tenant } }">{{ t('tunnel.site.viewSite') }}</RouterLink>
      </div>
      <section v-if="panel === 'overview'" class="tunnel-card tunnel-overview" :aria-labelledby="`${id}-overview`">
        <div class="tunnel-overview-intro"><span class="tunnel-overview-icon"><el-icon><CircleCheck v-if="admitted" /><Clock v-else /></el-icon></span><div><h2 :id="`${id}-overview`" ref="overviewHeading" tabindex="-1">{{ summary.label }}</h2><p v-if="!blockedReason" class="tunnel-help">{{ admitted ? t('tunnel.setup.connected') : status ? t('tunnel.setup.continueHelp') : t('tunnel.setup.checking') }}</p></div></div>
        <div v-if="!blockedReason" class="tunnel-actions tunnel-main-actions"><el-button v-if="admitted && can('applications', 'connect', setup.application)" type="primary" native-type="button" :disabled="!usable || busy || reading || !!unknown" @click="launch">{{ t('tunnel.setup.open') }} <el-icon><ArrowRight /></el-icon></el-button><el-button :type="admitted && can('applications', 'connect', setup.application) ? undefined : 'primary'" native-type="button" :disabled="busy || !available" @click="changeStep(suggestedStep)">{{ admitted ? t('tunnel.setup.manage') : t('tunnel.setup.continue') }}</el-button></div>
        <p v-if="admitted && !can('applications', 'connect', setup.application)" class="tunnel-help">{{ t('tunnel.setup.askConnect') }}</p>
        <dl class="tunnel-connection-facts"><div><dt>{{ t('tunnel.setup.connection') }}</dt><dd><StatusBadge :label="currentStatus ? status.online ? t('tunnel.setup.online') : stateText(status.state) : t('tunnel.setup.unchecked')" :tone="currentStatus && status.online ? 'success' : 'neutral'" /></dd></div><div><dt>{{ t('tunnel.setup.admission') }}</dt><dd><StatusBadge :label="admitted ? t('tunnel.setup.admitted') : currentStatus && status.state === 'recovering' ? t('tunnel.setup.recovering') : unknown || setupUnknown || !statusReady ? t('tunnel.setup.unknownState') : t('tunnel.setup.notAdmitted')" :tone="admitted ? 'success' : 'neutral'" /></dd></div><div><dt>{{ t('tunnel.setup.reachability') }}</dt><dd><StatusBadge :label="targetFact.label" :tone="targetFact.tone" /></dd></div></dl>
        <p class="tunnel-help tunnel-health-note">{{ t('tunnel.setup.explainHealth') }}</p>
        <div class="tunnel-overview-footer"><el-button native-type="button" text :disabled="busy || reading || !available" @click="refresh">{{ t('tunnel.setup.refresh') }}</el-button><el-button native-type="button" text :disabled="busy || !available" @click="showMaintenance">{{ t('tunnel.setup.maintenance') }} <el-icon><ArrowRight /></el-icon></el-button><el-button native-type="button" text :disabled="busy || !available" @click="changeStep(1)">{{ t('tunnel.setup.steps') }} <el-icon><ArrowRight /></el-icon></el-button></div>
      </section>
      <section v-show="panel === 'maintenance'" class="tunnel-card tunnel-maintenance" :aria-labelledby="`${id}-maintenance`">
        <header><div><h2 :id="`${id}-maintenance`" ref="maintenanceHeading" tabindex="-1">{{ t('tunnel.setup.maintenance') }}</h2><p class="tunnel-help">{{ t('tunnel.setup.currentSite', { site: setup.site.title }) }}</p></div><el-button native-type="button" :disabled="busy" @click="showOverview">{{ t('tunnel.setup.backOverview') }}</el-button></header>
        <dl class="tunnel-summary"><dt>{{ t('tunnel.setup.connection') }}</dt><dd><StatusBadge :label="currentStatus ? status.online ? t('tunnel.setup.online') : stateText(status.state) : t('tunnel.setup.unchecked')" :tone="currentStatus && status.online ? 'success' : 'neutral'" /></dd><dt>{{ t('tunnel.setup.admission') }}</dt><dd><StatusBadge :label="admitted ? t('tunnel.setup.admitted') : currentStatus ? stateText(status.state) : t('tunnel.setup.unknownState')" :tone="admitted ? 'success' : 'neutral'" /></dd><dt>{{ t('tunnel.setup.reachability') }}</dt><dd><StatusBadge :label="targetFact.label" :tone="targetFact.tone" /></dd><dt>{{ t('tunnel.onboard.health') }}</dt><dd>{{ t('tunnel.onboard.healthHint') }}</dd></dl>
        <p v-if="currentStatus && statusCheckedAt" class="tunnel-help">{{ t('tunnel.onboard.checkedAt') }} <RecordTime :value="statusCheckedAt" />{{ t('tunnel.onboard.snapshot') }}</p>
        <p v-else class="tunnel-help">{{ t('tunnel.setup.reset') }}</p>
        <div class="tunnel-actions"><el-button native-type="button" :disabled="busy || reading || !available" @click="unknown ? recover() : refresh()">{{ unknown ? t('tunnel.setup.checkPrevious') : t('tunnel.setup.checkCurrent') }}</el-button><el-button v-if="busy" native-type="button" @click="cancelOperation">{{ t('tunnel.setup.cancel') }}</el-button></div>
        <section class="tunnel-maintenance-task" :aria-labelledby="`${id}-reconnect`"><h3 :id="`${id}-reconnect`">{{ t('tunnel.setup.restore') }}</h3><p>{{ t('tunnel.setup.restoreHelp') }}</p><p>{{ t('tunnel.setup.restoreAcl') }}</p><div class="tunnel-actions"><el-button native-type="button" :disabled="busy || !available" @click="changeStep(1)">{{ t('tunnel.setup.installSteps') }}</el-button><el-button native-type="button" :disabled="busy || !available" @click="changeStep(3)">{{ t('tunnel.setup.goVerify') }}</el-button></div></section>
        <section class="tunnel-maintenance-task" :aria-labelledby="`${id}-diagnose`"><h3 :id="`${id}-diagnose`">{{ t('tunnel.onboard.diagnose') }}</h3><p>{{ t('tunnel.onboard.targetHelpDiagnostic') }}</p><DiagnosisResult v-if="diagnosis" :key="diagnosis.requestId" :result="diagnosis" /><el-button v-if="diagnosticTarget && can('applications', 'diagnostics', diagnosticTarget)" native-type="button" :disabled="!usable || busy || reading || !!unknown" @click="diagnose">{{ verification?.failureApplicationId ? t('tunnel.setup.diagnoseFailure') : t('tunnel.setup.diagnose') }}</el-button><p v-else class="tunnel-help">{{ t('tunnel.onboard.diagnosticAccess') }}</p></section>
        <section class="tunnel-maintenance-task"><h3>{{ t('tunnel.onboard.healthHistory') }}</h3><p>{{ t('tunnel.onboard.healthHistoryHint') }}</p><el-button native-type="button" :disabled="busy || !available" @click="showHealth">{{ t('tunnel.onboard.healthHistory') }}</el-button></section>
        <section class="tunnel-maintenance-task tunnel-maintenance-danger" :aria-labelledby="`${id}-unapprove`"><h3 :id="`${id}-unapprove`">{{ t('tunnel.onboard.pause') }}</h3><p>{{ t('tunnel.onboard.impact', { site: setup.site.title, agent: setup.agent.title }) }}</p><el-button v-if="can('agents', 'unapprove', setup.agent)" native-type="button" type="danger" plain :disabled="!usable || busy || reading || confirmingMaintenance || !!unknown || !currentStatus || !status.approvalVersion" @click="unapprove">{{ t('tunnel.onboard.withdraw') }}</el-button><p v-else class="tunnel-help">{{ t('tunnel.onboard.withdrawAccess') }}</p></section>
      </section>
      <HealthPanel ref="healthPanel" :application="setup.application" :active="panel === 'health'" :admitted="admitted" :blocked="blocked || !!unknown || !!setupUnknown" :connection-stamp="targetStamp()" @back="showMaintenance" @busy="healthBusy = $event" @dirty="healthDirty = $event" />
      <section v-show="panel === 'steps'" class="tunnel-card tunnel-step-card" :aria-label="t('tunnel.setup.wizard')">
        <nav :aria-label="t('tunnel.setup.stepList')"><ol class="tunnel-step-list"><li v-for="item in steps" :key="item.id"><button type="button" :aria-label="`${item.id}. ${item.title}`" :aria-current="step === item.id ? 'step' : undefined" :disabled="busy || !available" @click="changeStep(item.id)"><span class="tunnel-step-number">{{ item.id }}</span>{{ item.title }}</button></li></ol></nav>
        <div class="tunnel-step-status"><span v-if="currentStatus">{{ t('tunnel.setup.deviceValue', { state: stateText(status.state) }) }}</span><span v-else>{{ t('tunnel.setup.unconfirmed') }}</span><el-button native-type="button" text :disabled="busy || reading || !available" @click="unknown ? recover() : refresh()">{{ unknown ? t('tunnel.setup.checkPrevious') : t('tunnel.setup.refresh') }}</el-button><el-button v-if="busy" native-type="button" @click="cancelOperation">{{ t('tunnel.setup.cancel') }}</el-button></div>
    <article v-if="step === 1">
      <h2 ref="stepHeading" tabindex="-1">{{ t('tunnel.setup.prepare') }}</h2><p class="tunnel-help">{{ t('tunnel.setup.prepareHost', { site: setup.site.title }) }}</p>
      <p v-if="!can('agents', 'artifact', setup.agent)">{{ t('tunnel.setup.artifactRole') }} <EntityId :value="setup.agent.id" /></p>
      <template v-else-if="preparation">
        <p v-if="!preparation.artifact">{{ t('tunnel.setup.missingArtifact') }}</p>
        <template v-else>
          <p v-if="installCommands">{{ t('tunnel.setup.architecture', { arch: preparation.build.goarch }) }}</p>
          <p v-else role="alert">{{ t('tunnel.setup.invalidBuild') }}</p>
          <el-button native-type="button" :disabled="!installCommands || !usable || busy || reading" @click="downloadArtifact">{{ t('tunnel.setup.download') }}</el-button>
          <p v-if="artifactChecked">{{ t('tunnel.setup.checked') }}</p>
        </template>
        <form method="post" :action="preparationAction" :aria-labelledby="`${id}-acl`" @submit.prevent="downloadConfig">
          <h3 :id="`${id}-acl`">{{ t('tunnel.setup.config') }}</h3>
          <p :id="`${id}-acl-help`">{{ preparation.acl.host }}:{{ preparation.acl.port }} · {{ preparation.acl.needsLocalDNS ? t('tunnel.setup.dns') : t('tunnel.setup.exact') }} {{ t('tunnel.setup.aclLocal') }}</p>
          <!-- Encode the pattern colon so UnoCSS does not extract it as a utility. -->
          <fieldset :disabled="!usable || busy || reading"><legend>{{ t('tunnel.setup.aclLegend') }}</legend><div class="tunnel-field"><label :for="`${id}-cidr`">{{ t('tunnel.setup.aclInput') }}</label><input :id="`${id}-cidr`" v-model="cidr" name="cidr" required maxlength="100" pattern="[0-9A-Fa-f&#58;.]+/[0-9]{1,3}" autocorrect="off" autocapitalize="none" :spellcheck="false" :aria-describedby="`${id}-acl-help`" :placeholder="preparation.acl.suggestedCIDR || t('tunnel.setup.aclPlaceholder')" /></div>
            <div class="tunnel-checkbox"><input :id="`${id}-acl-confirm`" v-model="localACL" name="localACL" type="checkbox" required /><label :for="`${id}-acl-confirm`">{{ t('tunnel.setup.aclConfirm') }}</label></div>
            <el-button native-type="submit" :disabled="busy">{{ t('tunnel.setup.downloadConfig') }}</el-button>
          </fieldset>
        </form>
        <details class="tunnel-help-disclosure"><summary>{{ t('tunnel.setup.privateFiles') }}</summary>
          <p>{{ t('tunnel.setup.binaryOnly') }}</p>
        <p>{{ t('tunnel.setup.reuse') }}</p>
        <p>{{ t('tunnel.setup.trust') }} <code>{{ preparation.config.credentialFile }}</code></p>
</details>
        <details v-if="installCommands"><summary>{{ t('tunnel.setup.foreground') }}</summary>
          <p>{{ t('tunnel.setup.foregroundPath') }} <code>~/.config/starteredge/{{ setup.agent.id }}/edge.json</code> {{ t('tunnel.setup.foregroundDir') }}</p>
        </details>
        <details v-if="installCommands" class="tunnel-install"><summary>{{ t('tunnel.setup.systemd') }}</summary><p>{{ t('tunnel.setup.install') }}</p><p>{{ t('tunnel.setup.originMove') }}</p><p>{{ t('tunnel.onboard.privateDirectory') }}</p><pre class="tunnel-command"><code>{{ installCommands }}</code></pre><el-button native-type="button" @click="copyText(installCommands, t('tunnel.setup.installCommand'))">{{ t('tunnel.setup.copyInstall') }}</el-button><p>{{ t('tunnel.setup.approve') }}</p></details>
      </template>
      <div v-if="can('agents', 'credential', setup.agent)" class="tunnel-checkbox"><input :id="`${id}-prepared`" v-model="localPrepared" name="localPrepared" type="checkbox" :disabled="!usable || busy || reading || !!unknown" /><label :for="`${id}-prepared`">{{ t('tunnel.setup.confirmed') }}</label></div>
      <p v-if="can('agents', 'credential', setup.agent)">{{ t('tunnel.setup.handoff') }}</p>
      <div class="tunnel-step-footer"><el-button native-type="button" :disabled="busy" @click="showOverview">{{ t('tunnel.setup.backOverview') }}</el-button><el-button type="primary" native-type="button" :disabled="busy || !available" @click="changeStep(2)">{{ t('tunnel.setup.nextRegister') }}</el-button></div>
    </article>
    <article v-if="step === 2">
      <h2 ref="stepHeading" tabindex="-1">{{ t('tunnel.setup.register') }}</h2>
      <p v-if="!blockedReason && !hasCredential && !can('agents', 'credential', setup.agent)">{{ t('tunnel.enroll.noPermission') }} <EntityId :value="setup.agent.id" /></p>
      <template v-if="can('agents', 'credential', setup.agent)">
        <p v-if="firstRegistration">{{ t('tunnel.enroll.prepare') }}</p>
        <p v-if="registration">{{ t('tunnel.enroll.record', { state: t(`tunnel.enroll.status.${registration.state}`) }) }} · {{ t('tunnel.enroll.generation', { generation: registration.generation }) }}</p>
        <div class="tunnel-actions">
          <el-button v-if="!blockedReason" :type="firstRegistration ? 'primary' : 'default'" native-type="button" :disabled="!usable || busy || reading || !!unknown || !localPrepared || !currentStatus || !setup.site.enabled || !setup.agent.enabled" @click="issueMaterial">{{ issueLabel }}</el-button>
          <el-button native-type="button" :disabled="!usable || busy || reading || !!unknown" @click="checkRegistration">{{ t('tunnel.enroll.check') }}</el-button>
        </div>
        <p v-if="!blockedReason && !localPrepared" class="tunnel-help">{{ t(hasCredential ? 'tunnel.enroll.rotationPreparation' : 'tunnel.enroll.needsPreparation') }}</p>
      </template>
      <p v-if="!blockedReason && currentStatus && status.state === 'pending'">{{ t(can('agents', 'verify', setup.agent) ? 'tunnel.setup.verifyNext' : 'tunnel.setup.verifyHandoff') }}</p>
      <p v-else-if="!blockedReason && hasCredential && (!currentStatus || !status.online)">{{ t('tunnel.setup.offlineAction') }}</p>
      <p v-else-if="!blockedReason && (!currentStatus || !status.online)">{{ t('tunnel.enroll.restart') }}</p>
      <details v-if="startCommands">
        <summary>{{ t('tunnel.enroll.start') }}</summary>
        <p>{{ t('tunnel.enroll.beforeStart') }}</p>
        <pre class="tunnel-command"><code>{{ startCommands }}</code></pre>
      </details>
      <div class="tunnel-step-footer"><el-button native-type="button" :disabled="busy" @click="changeStep(1)">{{ t('tunnel.setup.backPrepare') }}</el-button><el-button type="primary" native-type="button" :disabled="busy || !available || !!blockedReason" @click="changeStep(3)">{{ t('tunnel.setup.nextVerify') }}</el-button></div>
    </article>
    <article v-if="step === 3">
      <h2 ref="stepHeading" tabindex="-1">{{ t('tunnel.setup.verifyHeading') }}</h2>
      <p>{{ t('tunnel.setup.verifyHelp') }}</p>
      <p v-if="!can('agents', 'verify', setup.agent)">{{ t('tunnel.setup.verifyRole') }} <EntityId :value="setup.agent.id" /></p>
      <p v-if="verification">{{ verification.state === 'admitted' ? admitted ? t('tunnel.setup.verified') : t('tunnel.setup.verifiedOnce') : t('tunnel.setup.pending') }} {{ verification.code }} / {{ verification.stage }} · {{ t('tunnel.setup.reference') }} <EntityId :value="verification.requestId" /></p>
      <p v-if="verification && verification.state !== 'admitted'">{{ t('tunnel.setup.verifyAdvice') }}</p>
      <div v-if="verification?.failureApplicationId" class="tunnel-failure" role="group" :aria-label="t('tunnel.setup.failedApp')"><p>{{ t('tunnel.setup.failureTarget') }} <EntityId :value="verification.failureApplicationId" /><span v-if="failureApplication"> · {{ failureApplication.title }}</span> {{ t('tunnel.setup.failureExplain') }}</p><p v-if="!diagnosticTarget || !can('applications', 'diagnostics', diagnosticTarget)">{{ t('tunnel.setup.failureRole') }}</p></div>
      <DiagnosisResult v-if="diagnosis" :key="diagnosis.requestId" :result="diagnosis" />
      <div class="tunnel-actions"><el-button v-if="diagnosticTarget && can('applications', 'diagnostics', diagnosticTarget)" native-type="button" :disabled="!usable || busy || reading || !!unknown" @click="diagnose">{{ verification?.failureApplicationId ? t('tunnel.setup.diagnoseFailure') : t('tunnel.setup.diagnose') }}</el-button><el-button v-if="!blockedReason && can('agents', 'verify', setup.agent)" native-type="button" :disabled="!usable || busy || reading || !!unknown || !statusReady || !status?.online" @click="verify">{{ t('tunnel.setup.verify') }}</el-button><el-button v-if="can('applications', 'connect', setup.application)" native-type="button" type="primary" :disabled="!usable || busy || reading || !!unknown || !admitted" @click="launch">{{ t('tunnel.setup.open') }}</el-button></div>
      <p>{{ t('tunnel.setup.reconnect') }}</p>
      <div class="tunnel-step-footer"><el-button native-type="button" :disabled="busy" @click="changeStep(2)">{{ t('tunnel.setup.backRegister') }}</el-button><el-button native-type="button" :disabled="busy" @click="showOverview">{{ t('tunnel.setup.backOverview') }}</el-button></div>
    </article>

      </section>
      <details v-if="preparation?.artifact" class="tunnel-card tunnel-deployment"><summary>{{ t('tunnel.setup.deployment') }} · {{ preparation.build?.goos }}/{{ preparation.build?.goarch }}</summary><dl class="tunnel-summary"><dt>Source</dt><dd><EntityId :value="preparation.build.revision" /></dd><dt>Build</dt><dd><EntityId :value="preparation.build.buildId" /></dd><dt>SHA256</dt><dd><EntityId :value="preparation.artifact.sha256" /></dd><dt>{{ t('tunnel.setup.size') }}</dt><dd>{{ preparation.artifact.size }} bytes</dd></dl><p class="tunnel-help">{{ t('tunnel.setup.checkManifest') }}</p></details>
    </div><slot name="summary" /></div>
    <EnrollmentDialog ref="materialDialog" @checked="registrationChecked" />
    <dialog ref="copyDialog" class="tunnel-copy-dialog" :aria-labelledby="`${id}-copy-title`" @close="closeCopy"><h2 :id="`${id}-copy-title`">{{ copyLabel }}</h2><p>{{ copyFallback ? t('tunnel.setup.manual') : t('tunnel.setup.copied') }}</p><label :for="`${id}-copy-value`">{{ t('tunnel.setup.rawValue', { label: copyLabel }) }}</label><textarea :id="`${id}-copy-value`" ref="copyInput" :value="copyValue" readonly rows="7" @focus="$event.target.select()" /><el-button native-type="button" @click="copyDialog?.close()">{{ t('tunnel.setup.back') }}</el-button></dialog>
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
import { installAgentCommands, matchesIssuance, registrationBlock, validAgentId } from '@/starter/tunnel-install'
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
const steps = computed(() => ['prepare', 'register', 'verifyStep'].map((key, index) => ({ id: index + 1, title: t(`tunnel.setup.${key}`) })))
const targetObservation = ref(null), statusReady = ref(false)
const copyDialog = ref(null), copyInput = ref(null), copyValue = ref(''), copyLabel = ref(''), copyFallback = ref(false), copyOpen = ref(false)
useModalPause(copyOpen)
const currentStatus = computed(() => !unknown.value && !props.setupUnknown && statusReady.value && !!status.value)
const blockedReason = computed(() => registrationBlock({
  site: props.setup.site, agent: props.setup.agent, status: status.value, record: registration.value
}))
// Disabling a site leaves the Agent version unchanged. A later registration
// or setup read can invalidate a connection, but cannot restore admission.
watch([blockedReason, status, statusReady], ([reason, connection, ready]) => {
  if (ready && reason && !registrationBlock({ status: connection })) statusReady.value = false
}, { flush: 'sync' })
const hasCredential = computed(() => currentStatus.value
  ? status.value.online || status.value.state === 'offline'
  : registration.value?.state === 'registered')
const firstRegistration = computed(() => !blockedReason.value && currentStatus.value && status.value.state === 'unregistered' &&
  (registration.value?.generation ?? props.setup.agent.generation) === 1)
const admitted = computed(() => !blockedReason.value && currentStatus.value && status.value.state === 'admitted')
const suggestedStep = computed(() => !status.value || status.value.state === 'unregistered' ? 1 : !status.value.online ? 2 : 3)
const summary = computed(() => ({ label: unknown.value || props.setupUnknown ? t('tunnel.setup.unknownState') : !statusReady.value ? t('tunnel.setup.stateUnknown') : admitted.value ? t('tunnel.setup.ready') : ({ disabled: t('tunnel.setup.disabled'), site_disabled: t('tunnel.setup.siteDisabled'), recovering: t('tunnel.setup.rechecking') })[status.value.state] || t('tunnel.setup.incomplete'), tone: admitted.value ? 'success' : unknown.value || props.setupUnknown ? 'warning' : 'neutral', busy: busy.value || healthBusy.value || confirmingMaintenance.value }))
const targetStamp = () => JSON.stringify([props.setup.application.id, props.setup.application.routingRevision, status.value?.agentVersion, status.value?.approvalVersion, status.value?.state, statusReady.value, unknown.value, props.setupUnknown])
const targetFact = computed(() => {
  const seen = targetObservation.value
  if (!statusReady.value || unknown.value || props.setupUnknown || !seen || seen.stamp !== targetStamp()) return { label: t('tunnel.setup.unchecked'), tone: 'neutral' }
  return { label: seen.reachable ? seen.kind === 'verify' ? t('tunnel.setup.reachableVerify') : t('tunnel.setup.reachableDiagnostic') : t('tunnel.setup.unreachable'), tone: seen.reachable ? 'success' : 'warning' }
})
watch(summary, value => emit('state', value), { immediate: true })
watch(targetStamp, () => { targetObservation.value = null; diagnosis.value = null }, { flush: 'sync' })
// Finite POST feedback is not a connection proof. Read/unknown transitions may
// hide current admission, but only these identity/configuration boundaries expire it.
watch([tenant, principal, () => epochs.sessionEpoch, () => epochs.viewEpoch, () => props.setup.setup.id, () => props.setup.site.id, () => props.setup.agent.id, () => props.setup.application.id, () => props.setup.application.routingRevision, () => status.value?.agentVersion, () => status.value?.approvalVersion], () => { verification.value = null; failureApplication.value = null }, { flush: 'sync' })
async function copyText(value, label) {
  const stamp = session.capture()
  try { await navigator.clipboard.writeText(value); if (mounted && session.current(stamp)) message.value = t('tunnel.setup.copiedValue', { label }) }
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
const stateText = value => ({ admitted: t('tunnel.setup.onlineAdmitted'), pending: t('tunnel.setup.onlinePending'), recovering: t('tunnel.setup.onlineRecovering'), offline: t('tunnel.setup.offline'), unregistered: t('tunnel.setup.unregistered'), disabled: t('tunnel.setup.unavailable'), site_disabled: t('tunnel.setup.disabledSite') })[value] || t('tunnel.setup.check')
const issueLabel = computed(() => t(firstRegistration.value ? 'tunnel.enroll.issue' : 'tunnel.enroll.rotate'))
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
      if (current()) {
        if (registration.value && (registration.value.agentVersion !== result.data.agentVersion ||
          (registration.value.siteEnabled === false && result.data.state !== 'site_disabled'))) registration.value = null
        status.value = result.data; statusReady.value = true; statusCheckedAt.value = new Date().toISOString()
      }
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
  if (!usable.value || busy.value || reading.value || !unknown.value) return
  const kind = unknown.value, id = props.setup.agent.id
  const own = { stamp: session.capture(), abort: new AbortController() }
  operation = own; revision++; busy.value = true; error.value = ''; message.value = ''
  try {
    let record
    if (kind === 'material') {
      statusReady.value = false
      registration.value = null
      record = (await registrationStatus(tenant.value, id, own.abort.signal)).data
      if (!owns(own)) return
    }
    const { data } = await agentStatus(tenant.value, id, own.abort.signal)
    if (!owns(own)) return
    // A rotation or registration in a second session can advance the version
    // between these reads. Leave the explicit check in place on disagreement.
    if (kind === 'material') {
      if (!record || record.agentVersion !== data.agentVersion) {
        error.value = t('tunnel.onboard.refreshRegistration')
        return
      }
      registration.value = record
    }
    status.value = data; statusReady.value = true; statusCheckedAt.value = new Date().toISOString()
    unknown.value = ''; message.value = t('tunnel.setup.recovered')
  } catch (err) {
    if (owns(own)) error.value = errorText(err)
  } finally {
    if (operation === own) { operation = null; if (mounted) busy.value = false }
  }
}
function cancelOperation() { if (!operation) return; if (operation.mutation) unknown.value = operation.confirmed ? `${operation.mutation}-status` : operation.mutation; operation.abort.abort(); message.value = operation.confirmed ? t('tunnel.setup.checkingCancelled') : operation.mutation ? t('tunnel.setup.operationCancelled') : t('tunnel.setup.readCancelled') }
async function unapprove(event) {
  if (!usable.value || busy.value || reading.value || unknown.value || confirmingMaintenance.value || !currentStatus.value || !status.value.approvalVersion || !can('agents', 'unapprove', props.setup.agent)) return
  const stamp = session.capture(), version = status.value.approvalVersion, agent = props.setup.agent.id
  const selection = () => JSON.stringify([props.setup.setup.id, props.setup.site.id, props.setup.agent.id, props.setup.application.id, props.setup.application.routingRevision])
  const selected = selection(), invoker = event?.currentTarget
  let confirmed = false
  confirmingMaintenance.value = true
  try {
    await confirmAction(t('tunnel.onboard.confirmWithdrawal', { site: props.setup.site.title, agent: props.setup.agent.title }), t('tunnel.onboard.withdrawQuestion'), discardOptions({ confirmButtonText: t('tunnel.onboard.withdraw'), cancelButtonText: t('tunnel.onboard.keep'), onVnodeUnmounted: () => {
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
      if (owns(own)) { status.value = latest.data; statusReady.value = true; statusCheckedAt.value = new Date().toISOString(); unknown.value = ''; message.value = t('tunnel.onboard.withdrawn') }
    }, 'unapprove')
  } catch (err) { if (mounted && session.current(stamp) && err !== 'cancel' && err !== 'close') error.value = errorText(err) }
  finally { confirmingMaintenance.value = false }
}
async function changeStep(value) { if (busy.value || !available.value) return; const stamp = session.capture(); panel.value = 'steps'; step.value = value; await nextTick(); if (mounted && session.current(stamp)) stepHeading.value?.focus() }
async function downloadArtifact() {
  if (!can('agents', 'artifact', props.setup.agent) || !installCommands.value) return
  await action(signal => agentArtifact(tenant.value, props.setup.agent.id, signal), async (response, own) => {
    const expected = preparation.value.artifact
    if (response.data.size !== expected.size || response.headers['x-starter-artifact-sha256'] !== expected.sha256) throw new Error(t('tunnel.setup.sizeMismatch'))
    if (!crypto.subtle) { saveBlob(response.data, 'starteredge'); artifactChecked.value = false; message.value = t('tunnel.setup.cannotCheck'); return }
    const digest = Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', await response.data.arrayBuffer())), b => b.toString(16).padStart(2, '0')).join('')
    if (!owns(own)) return
    if (digest !== expected.sha256) throw new Error(t('tunnel.setup.digestMismatch'))
    saveBlob(response.data, 'starteredge'); artifactChecked.value = true; message.value = t('tunnel.setup.downloaded')
  })
}
function downloadConfig() {
  if (!usable.value || busy.value || reading.value || !preparation.value || !localACL.value) return
  const config = { ...preparation.value.config, rules: [{ ...preparation.value.config.rules[0], cidr: cidr.value.trim() }] }
  saveBlob(new Blob([JSON.stringify(config, null, 2)], { type: 'application/json' }), `starteredge-config-${props.setup.agent.id}.json`)
  baseline = cidr.value; emit('dirty', healthDirty.value); message.value = t('tunnel.setup.savedConfig')
}
function registrationChecked(data, agentId) {
  if (agentId !== props.setup.agent.id) return
  registration.value = data
  if (data.agentVersion !== status.value?.agentVersion) statusReady.value = false
}
async function checkRegistration() {
  if (!can('agents', 'credential', props.setup.agent)) return
  const id = props.setup.agent.id
  await action(signal => registrationStatus(tenant.value, id, signal), result => registrationChecked(result.data, id))
}
async function issueMaterial(event) {
  if (!can('agents', 'credential', props.setup.agent) || !localPrepared.value || !currentStatus.value ||
      !usable.value || busy.value || reading.value || blockedReason.value || !props.setup.site.enabled || !props.setup.agent.enabled) return
  const invoker = event.currentTarget, stamp = session.capture()
  try {
    const agent = props.setup.agent
    const version = status.value.agentVersion
    await confirmAction(t('tunnel.enroll.confirm'), issueLabel.value, { type: 'warning', confirmButtonText: t('tunnel.site.ok'), cancelButtonText: t('tunnel.site.cancel') })
    if (!mounted || !session.current(stamp) || !currentStatus.value || agent.id !== props.setup.agent.id ||
        blockedReason.value || !props.setup.site.enabled || !props.setup.agent.enabled ||
        !can('agents', 'credential', agent) || status.value.agentVersion !== version || !localPrepared.value) return
    let material
    await action(signal => rotateAgent(tenant.value, { id: agent.id, version }, signal), result => {
      const prepared = preparation.value?.config
      if (!matchesIssuance(result.data, {
        tenantId: tenant.value, siteId: props.setup.site.id, agentId: agent.id, version,
        controlOrigin: prepared?.controlURL ?? registration.value?.controlOrigin
      }) || (prepared && prepared.agentId !== agent.id)) {
        unknown.value = 'material'
        statusReady.value = false
        error.value = t('tunnel.setup.wrongIssuance')
        return
      }
      material = result.data
      status.value = { ...status.value, online: false, state: 'unregistered', agentVersion: material.version }
      registration.value = { state: 'issued', controlOrigin: material.controlOrigin, agentVersion: material.version, generation: material.generation, expiresAt: material.expiresAt }
    }, 'material')
    await nextTick()
    if (material && mounted && session.current(stamp) && usable.value && material.agentId === props.setup.agent.id && material.siteId === props.setup.site.id && can('agents', 'credential', props.setup.agent)) materialDialog.value.show(material, invoker)
  } catch (err) { if (mounted && session.current(stamp) && err !== 'cancel' && err !== 'close') error.value = errorText(err) }
}
async function verify() {
  if (blockedReason.value || !can('agents', 'verify', props.setup.agent) || !statusReady.value || !status.value?.online) return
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
      catch { if (owns(own)) message.value = t('tunnel.setup.verifyFailure') }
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
  if (blockedReason.value || !validAgentId(agent)) return ''
  return `sudo ./starteredge service-status -instance ${agent}
sudo ./starteredge service-start -instance ${agent} -version N

./starteredge run -instance ${agent}`
})
async function launch() {
  if (!usable.value || busy.value || reading.value || unknown.value || !admitted.value || !can('applications', 'connect', props.setup.application)) return
  const popup = window.open('about:blank', '_blank'); if (!popup) { error.value = t('tunnel.setup.popup'); return } popup.opener = null
  let opened = false
  await action(() => launchApplication(tenant.value, props.setup.application), response => { const url = new URL(response.data.entryURL); if (url.protocol !== 'https:' || url.host !== props.setup.application.publicHost || url.pathname !== '/_starter/entry' || url.username || url.password) throw new Error(t('tunnel.setup.entryMismatch')); popup.location.replace(url.href); opened = true })
  if (!opened) popup.close()
}
function reset() { sequence++; revision++; operation?.abort.abort(); operation = null; busy.value = false; preparation.value = null; targetObservation.value = null; panel.value = 'overview'; statusReady.value = false; statusCheckedAt.value = ''; status.value = null; registration.value = null; verification.value = null; diagnosis.value = null; failureApplication.value = null; unknown.value = ''; cidr.value = ''; baseline = ''; localACL.value = false; localPrepared.value = false; artifactChecked.value = false; step.value = 1; materialDialog.value?.close(); copyDialog.value?.close(); closeCopy(); clearURL(); emit('dirty', healthDirty.value); refresh() }
watch([cidr, healthDirty], () => emit('dirty', healthDirty.value || !!preparation.value && cidr.value !== baseline))
watch([tenant, principal, () => props.setup.setup.id], reset)
watch(() => props.setup, (saved, previous) => {
  // Re-enabling a site need not change the Agent or routing revision.
  // Identity and route changes already refresh through their own resets.
  if (saved.setup.id === previous.setup.id && saved.application.routingRevision === previous.application.routingRevision) refresh()
})
watch(() => props.setup.application.routingRevision, () => {
  sequence++; revision++; operation?.abort.abort(); if (operation?.mutation) unknown.value = operation.mutation; operation = null; busy.value = false; targetObservation.value = null; verification.value = null; diagnosis.value = null; failureApplication.value = null; statusReady.value = false; status.value = null
  // The operator may have approved an ACL for a different destination.
  preparation.value = null; cidr.value = ''; baseline = ''
  localACL.value = false; localPrepared.value = false; artifactChecked.value = false
  materialDialog.value?.close(); copyDialog.value?.close(); closeCopy(); clearURL()
  panel.value = 'steps'; step.value = 3; refresh()
})
usePageLoader(refresh)
onMounted(refresh)
onBeforeUnmount(() => { mounted = false; sequence++; operation?.abort.abort(); operation = null; materialDialog.value?.close(); copyDialog.value?.close(); closeCopy(); clearURL(); emit('dirty', false) })
defineExpose({ showPreparation: () => changeStep(1) })
</script>
