<template>
  <PageContainer class="starter-settings" :title="t('identity.modules.title')" :notice="notice">
    <template #actions><el-button text :icon="Refresh" :disabled="busy" @click="reload">{{ t('identity.common.refresh') }}</el-button></template>
    <p v-if="error" role="alert">{{ error }}</p>
    <section v-if="row" class="module-panel" aria-labelledby="tunnel-heading">
      <header class="module-head">
        <h2 id="tunnel-heading">{{ t('identity.modules.name.tunnel') }}</h2>
        <StatusBadge :tone="tone" :label="moduleText(status)" />
      </header>
      <p class="hint">{{ t('identity.modules.description.tunnel') }}</p>
      <p v-if="row.enabled && !row.running" role="alert">{{ t('identity.modules.restoreFailed') }}</p>
      <p v-if="row.running" class="hint">{{ t('identity.modules.next') }}</p>
      <p v-if="row.catalog && row.localConsole" class="warning">{{ t('identity.error.domain_https_required') }}</p>
      <p v-else-if="row.noAgentBuild && (row.catalog || result === 'passed')" class="warning">{{ t('identity.error.domain_no_agent') }}</p>
      <p v-if="row.catalog">{{ t('identity.modules.catalog') }}</p>
      <p v-else-if="reviewRequired" role="status" class="warning">{{ t('identity.modules.reviewRequired') }}</p>
      <template v-else>
        <section class="step">
          <h3>{{ t('identity.modules.domainStep') }}</h3>
          <label v-if="canManage && !row.enabled && !row.suffixLocked" class="starter-control-label">
            {{ t('identity.modules.suffix') }}
            <input v-model="suffix" @input="notice = ''" class="starter-native-field" :disabled="busy" maxlength="189" autocomplete="off" placeholder="apps.example.net" aria-describedby="suffix-help" @keydown.enter.prevent="check">
          </label>
          <strong v-else>{{ row.suffix || t('identity.modules.unset') }}</strong>
          <p id="suffix-help" class="hint">{{ t('identity.modules.suffixHelp', { host: '*.' + (suffix.trim() || 'apps.example.net') }) }}</p>
          <p v-if="row.suffixLocked" class="hint">{{ t('identity.modules.locked') }}</p>
        </section>
        <section class="step" aria-live="polite">
          <header class="module-head">
            <h3>{{ t('identity.modules.checkStep') }}</h3>
            <RecordTime v-if="row.checkedAt && !changed" :value="row.checkedAt" />
          </header>
          <template v-if="canManage && !row.enabled">
            <label class="starter-control-label">{{ t('identity.common.changeReason') }} *
              <input v-model="reason" class="starter-native-field" required :disabled="busy" maxlength="500" aria-describedby="probe-effect">
            </label>
            <p id="probe-effect" class="hint">{{ t('identity.modules.checkEffect') }}</p>
            <div class="module-actions">
              <el-button :type="ready ? 'default' : 'primary'" :disabled="busy || !suffix.trim()" :loading="checking" @click="check">
                {{ t(changed || !row.suffix ? 'identity.modules.saveCheck' : 'identity.modules.recheck') }}
              </el-button>
            </div>
          </template>
          <ul class="checks">
            <li v-for="(step, i) in domainSteps" :key="step">
              <span>{{ moduleText(step) }}</span>
              <StatusBadge :tone="stageTone[stages[i]]" :label="moduleText(stages[i])" />
            </li>
          </ul>
          <p v-if="result && result !== 'passed'" class="warning">{{ moduleText('fix.' + result) }}</p>
          <p v-if="row.enabled" class="hint">{{ t('identity.modules.stopFirst') }}</p>
        </section>
      </template>
      <section v-if="row.enabled || (!reviewRequired && (!row.catalog || ready))" class="step">
        <h3>{{ t(row.catalog ? 'identity.modules.switch' : 'identity.modules.enableStep') }}</h3>
        <template v-if="canManage">
          <label v-if="row.enabled || row.catalog" class="starter-control-label">{{ t('identity.common.changeReason') }} *
            <input v-model="reason" class="starter-native-field" required :disabled="busy" maxlength="500" aria-describedby="module-effect">
          </label>
          <p id="module-effect" class="hint">{{ t(effect) }}</p>
          <div class="module-actions">
            <el-button v-if="row.enabled || ready || management" :type="row.enabled ? 'danger' : management ? 'default' : 'primary'" :plain="row.enabled" :disabled="busy" @click="toggle">{{ t(button) }}</el-button>
          </div>
        </template>
        <p v-else>{{ t('identity.modules.readOnly') }}</p>
        <p v-if="row.updatedAt" class="hint">{{ t('identity.modules.updatedAt') }} <RecordTime class="inline-time" :value="row.updatedAt" /></p>
      </section>
    </section>
  </PageContainer>
</template>
<script setup>
import { Refresh } from '@element-plus/icons-vue'
import { computed, onMounted, ref } from 'vue'
import PageContainer from '@/components/starter/PageContainer.vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import RecordTime from '@/components/starter/RecordTime.vue'
import { t } from '@/starter/locale'
import { identityAPI, useIdentityTask, refreshIdentity } from '@/starter/identity'
import { confirmAction } from '@/starter/page'
import { application } from '@/starter/context'
import { checkStage, domainSteps, tunnelActivation } from '@/starter/tunnel-domain'

const moduleText = key => t(`identity.modules.${key}`)
const row = ref(null), suffix = ref(''), reason = ref(''), checking = ref(false)
const { error, busy, notice, run } = useIdentityTask()
const canManage = computed(() => !!application.context?.capabilities.spaces.find(space => space.kind === 'platform')?.actions.platform?.['modules.manage'])
const reviewRequired = computed(() => !row.value.catalog && !row.value.suffix && row.value.suffixLocked)
const changed = computed(() => suffix.value.trim() !== row.value.suffix)
const result = computed(() => changed.value ? '' : row.value.check)
const stages = computed(() => domainSteps.map((_, i) => checkStage(result.value, i)))
const stageTone = { pending: 'neutral', passed: 'success', failed: 'danger' }
const activation = computed(() => tunnelActivation(row.value, result.value))
const ready = computed(() => activation.value.ready)
const management = computed(() => activation.value.management)
const status = computed(() => activation.value.status)
const tone = computed(() => ({ disabled: 'neutral', stopped: 'danger', enabled: 'success', management: 'warning' })[status.value])
const button = computed(() => 'identity.modules.' + (row.value.enabled ? 'disable' : management.value ? 'enableManagement' : 'enable'))
const effect = computed(() => 'identity.modules.' + (row.value.enabled ? 'disableEffect' : ready.value ? 'enableEffect' : management.value ? 'managementEffect' : 'waiting'))
async function load() {
  row.value = (await identityAPI('/platform/modules')).data.find(item => item.id === 'tunnel')
  suffix.value = row.value?.suffix || ''
}
const reload = () => run(async () => {
  notice.value = ''
  await load()
})
async function check() {
  if (!canManage.value || busy.value || row.value.enabled || !suffix.value.trim()) return
  if (!reason.value.trim()) { error.value = t('identity.common.needChangeReason'); return }
  if (changed.value && row.value.suffix && suffix.value.trim().toLowerCase() !== row.value.suffix) {
    const previous = row.value, requested = suffix.value
    try {
      await confirmAction(t('identity.modules.replace', { previous: previous.suffix, next: requested.trim() }), t('identity.modules.saveCheck'), { type: 'warning', confirmButtonText: t('identity.common.confirm'), cancelButtonText: t('common.cancel') })
    } catch { return }
    if (previous !== row.value || requested !== suffix.value) return
  }
  await run(async () => {
    checking.value = true
    notice.value = ''
    try {
      const response = await identityAPI('/platform/modules/tunnel/domain', 'post', { suffix: suffix.value.trim(), version: row.value.version, reason: reason.value.trim() })
      row.value = response.data
      suffix.value = row.value.suffix
      notice.value = t(ready.value ? 'identity.modules.ready' : 'identity.modules.saved')
    } finally { checking.value = false }
  })
}
async function toggle() {
  const current = row.value, enabling = !current.enabled, only = enabling && management.value
  if (!canManage.value || busy.value || (enabling && !ready.value && !only)) return
  const why = reason.value.trim()
  if (!why) { error.value = t('identity.common.needChangeReason'); return }
  try {
    await confirmAction(t(only ? 'identity.modules.managementEffect' : enabling ? 'identity.modules.confirmEnable' : 'identity.modules.confirmDisable'), t(button.value), { confirmButtonText: t('identity.common.confirm'), cancelButtonText: t('common.cancel'), type: enabling ? 'info' : 'warning' })
  } catch { return }
  if (current !== row.value) return
  await run(async () => {
    notice.value = ''
    const response = await identityAPI('/platform/modules/tunnel/state', 'post', { enabled: enabling, managementOnly: only, version: current.version, reason: why })
    row.value = response.data
    reason.value = ''
    notice.value = t(only ? 'identity.modules.managementNotice' : enabling ? 'identity.modules.enabledNotice' : 'identity.modules.disabledNotice')
    await refreshIdentity()
  })
}
onMounted(reload)
</script>
<style scoped>
.module-panel, .step { display: grid; gap: calc(1.5 * var(--starter-space)); min-inline-size: 0; overflow-wrap: anywhere; }
.module-head, .module-actions { display: flex; flex-wrap: wrap; align-items: center; gap: calc(1.5 * var(--starter-space)); }
.module-head { justify-content: space-between; }
.module-panel :is(h2, h3, p, ul) { margin: 0; }
.module-panel h2 { font-size: var(--starter-font-group); font-weight: 650; }
.module-panel h3 { font-size: var(--starter-font-section); font-weight: 600; }
.step { border-block-start: 1px solid var(--starter-border); padding-block-start: calc(2 * var(--starter-space)); }
.hint, .warning { font-size: var(--starter-font-small); line-height: 1.6; color: var(--starter-muted); }
.warning { color: var(--starter-warning); }
.checks { display: grid; list-style: none; padding: 0; gap: var(--starter-space); grid-template-columns: repeat(auto-fit, minmax(min(100%, 9rem), 1fr)); }
.checks li { display: grid; justify-items: start; gap: var(--starter-space); font-size: var(--starter-font-small); }
.module-actions :deep(.el-button) { margin: 0; }
.inline-time { display: inline; }
</style>
