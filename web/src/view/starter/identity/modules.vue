<template>
  <PageContainer :title="t('identity.modules.title')" :notice="notice">
    <template #actions><el-button :disabled="busy" @click="reload">{{ t('identity.common.refresh') }}</el-button></template>
    <p class="identity-hint">{{ t('identity.modules.summary') }}</p>
    <p v-if="error" role="alert">{{ error }}</p>
    <ul class="identity-module-list">
      <li v-for="row in rows" :key="row.id" class="identity-module-card">
        <div class="identity-module-head">
          <h2>{{ t(`identity.modules.name.${row.id}`) }}</h2>
          <StatusBadge :label="t(row.enabled ? 'identity.modules.enabled' : 'identity.modules.disabled')" :tone="row.enabled ? 'success' : 'neutral'" />
        </div>
        <p>{{ t(`identity.modules.description.${row.id}`) }}</p>
        <p v-if="row.updatedAt" class="identity-hint">{{ t('identity.modules.updatedAt') }} <RecordTime class="identity-inline-time" :value="row.updatedAt" /></p>
        <p v-if="!row.available" class="identity-warning" role="status">{{ t('identity.modules.unavailable') }}</p>
        <form v-else-if="canManage" class="identity-module-form" @submit.prevent="toggle(row)">
          <label class="starter-control-label">{{ t('identity.common.changeReason') }}<span class="identity-required" aria-hidden="true">*</span>
            <input v-model="reasons[row.id]" class="starter-native-field" required maxlength="500" :aria-describedby="`module-${row.id}-effect`">
          </label>
          <p :id="`module-${row.id}-effect`" class="identity-hint">{{ t(row.enabled ? 'identity.modules.disableEffect' : 'identity.modules.enableEffect') }}</p>
          <div class="identity-buttons"><el-button native-type="submit" :type="row.enabled ? 'danger' : 'primary'" :plain="row.enabled" :loading="busy">{{ t(row.enabled ? 'identity.modules.disable' : 'identity.modules.enable') }}</el-button></div>
        </form>
      </li>
    </ul>
  </PageContainer>
</template>
<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessageBox } from 'element-plus'
import PageContainer from '@/components/starter/PageContainer.vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import RecordTime from '@/components/starter/RecordTime.vue'
import { t } from '@/starter/locale'
import { identityAPI, useIdentityTask, refreshIdentity } from '@/starter/identity'
import { application } from '@/starter/context'
const rows = ref([]), reasons = reactive({}), { error, busy, notice, run } = useIdentityTask()
const canManage = computed(() => !!application.context?.capabilities.spaces.find(space => space.kind === 'platform')?.actions.platform?.['modules.manage'])
async function load() { rows.value = (await identityAPI('/platform/modules')).data }
const reload = () => run(load)
async function toggle(row) {
  const reason = (reasons[row.id] || '').trim()
  if (!reason) { error.value = t('identity.common.needChangeReason'); return }
  const enabling = !row.enabled
  try {
    await ElMessageBox.confirm(t(enabling ? 'identity.modules.confirmEnable' : 'identity.modules.confirmDisable'), t(enabling ? 'identity.modules.enable' : 'identity.modules.disable'), { confirmButtonText: t('identity.common.confirm'), cancelButtonText: t('common.cancel'), type: enabling ? 'info' : 'warning' })
  } catch { return }
  await run(async () => {
    await identityAPI(`/platform/modules/${encodeURIComponent(row.id)}/state`, 'post', { enabled: enabling, version: row.version, reason })
    reasons[row.id] = ''
    notice.value = t(enabling ? 'identity.modules.enabledNotice' : 'identity.modules.disabledNotice')
    await load()
    // Navigation and capabilities follow the new module state immediately.
    await refreshIdentity()
  })
}
onMounted(reload)
</script>
<style scoped>
.identity-module-list { list-style: none; padding: 0; margin: 0; display: grid; gap: 1rem; max-inline-size: 48rem; }
.identity-module-card { border: 1px solid var(--starter-border); border-radius: var(--starter-radius); background: var(--starter-surface); padding: 1.25rem; display: grid; gap: .5rem; }
.identity-module-head { display: flex; align-items: center; gap: .75rem; }
.identity-module-head h2 { margin: 0; font-size: 1.125rem; }
.identity-module-card p { margin: 0; }
.identity-module-form { display: grid; gap: .5rem; }
.identity-required { color: var(--starter-danger); margin-inline-start: .25rem; }
.identity-hint { color: var(--starter-muted); font-size: .875rem; line-height: 1.6; }
.identity-warning { color: var(--starter-warning); }
.identity-buttons { display: flex; flex-wrap: wrap; gap: .75rem; }
.identity-inline-time { display: inline; }
</style>
