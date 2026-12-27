<template>
  <PageContainer :title="t('identity.settings.title')" :notice="notice">
    <template #actions><el-button @click="reload">{{ t('identity.common.refresh') }}</el-button></template>
    <p v-if="error" role="alert">{{ error }}</p>
    <form v-if="row" class="starter-panel" @submit.prevent="save">
      <label class="starter-control-label">
        {{ t('identity.tenants.name') }}
        <input v-model="name" class="starter-native-field" required maxlength="100" :readonly="!canAct('tenant', 'update')">
      </label>
      <div class="identity-row">
        <span>{{ t('identity.settings.id') }}{{ row.id }}</span>
        <el-button @click="copy(row.id)">{{ t('identity.settings.copyId') }}</el-button>
      </div>
      <small>{{ t('identity.settings.idHint', { status: t(row.enabled ? 'identity.common.enabled' : 'identity.common.disabled') }) }}</small>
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
import PageContainer from '@/components/starter/PageContainer.vue'
import { t } from '@/starter/locale'
import { identityAPI, tenantURL, copy, useIdentityTask, refreshIdentity } from '@/starter/identity'
import { canAct } from '@/starter/permissions'
import { useDirty } from '@/starter/page'
const row = ref(null), name = ref(''), reason = ref(''), { error, busy, notice, run } = useIdentityTask()
useDirty(() => !!row.value && (name.value !== row.value.displayName || !!reason.value))
async function load() { row.value = (await identityAPI(tenantURL())).data; name.value = row.value.displayName; reason.value = '' }
const reload = () => run(load)
const save = () => run(async () => { await identityAPI(tenantURL(), 'patch', { displayName: name.value, version: row.value.version, reason: reason.value }); notice.value = t('identity.settings.updated'); await load(); await refreshIdentity() })
onMounted(reload)
</script>
<style scoped>
form { max-inline-size: 40rem; display: grid; gap: var(--starter-space-md); }
form > .el-button { justify-self: start; }
small { color: var(--starter-muted); }
.identity-row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--starter-space); overflow-wrap: anywhere; }
</style>
