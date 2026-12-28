<template>
  <PageContainer class="starter-settings" :title="t('identity.settings.title')" :notice="notice">
    <template #actions><el-button text :icon="Refresh" :disabled="busy" @click="reload">{{ t('identity.common.refresh') }}</el-button></template>
    <p v-if="error" role="alert">{{ error }}</p>
    <form v-if="row" @submit.prevent="save">
      <div>
        <div class="tenant-info">
          <EntityId :label="t('identity.settings.id')" :value="row.id" :reveal-label="isOpaqueName(row.id) ? t('identity.common.viewId') : ''" :copy-label="t('identity.settings.copyId')" />
          <StatusBadge :tone="row.enabled ? 'success' : 'neutral'" :label="t(row.enabled ? 'identity.common.enabled' : 'identity.common.disabled')" />
        </div>
        <p>{{ t('identity.settings.idHint') }}</p>
      </div>
      <label class="starter-control-label">
        {{ t('identity.tenants.name') }}
        <input v-model="name" class="starter-native-field" required maxlength="100" :readonly="!canAct('tenant', 'update')">
      </label>
      <template v-if="canAct('tenant', 'update')">
        <label class="starter-control-label">
          {{ t('identity.settings.reason') }}
          <input v-model="reason" class="starter-native-field" required maxlength="500">
        </label>
        <el-button native-type="submit" type="primary" :disabled="busy">{{ t('common.save') }}</el-button>
      </template>
    </form>
  </PageContainer>
</template>
<script setup>
import { ref, onMounted } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import PageContainer from '@/components/starter/PageContainer.vue'
import EntityId from '@/components/starter/EntityId.vue'
import { isOpaqueName } from '@/starter/identifiers'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import { t } from '@/starter/locale'
import { identityAPI, tenantURL, useIdentityTask, refreshIdentity } from '@/starter/identity'
import { canAct } from '@/starter/permissions'
import { useDirty } from '@/starter/page'
const row = ref(null), name = ref(''), reason = ref(''), { error, busy, notice, run } = useIdentityTask()
useDirty(() => !!row.value && (name.value !== row.value.displayName || !!reason.value))
async function load() { row.value = (await identityAPI(tenantURL())).data; name.value = row.value.displayName; reason.value = '' }
const reload = () => run(load)
function save() {
  if (!canAct('tenant', 'update')) return
  return run(async () => {
    await identityAPI(tenantURL(), 'patch', { displayName: name.value, version: row.value.version, reason: reason.value })
    notice.value = t('identity.settings.updated')
    await load()
    await refreshIdentity()
  })
}
onMounted(reload)
</script>
<style scoped>
form { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--starter-space-xl); }
form > .el-button { justify-self: start; }
.tenant-info { container-type: inline-size; display: flex; flex-wrap: wrap; align-items: center; gap: var(--starter-space-md); }
.tenant-info .entity-id { flex: 1 1 22rem; }
p { font-size: var(--starter-font-support); color: var(--starter-muted); margin: var(--starter-space-xs) 0 0; }
</style>
