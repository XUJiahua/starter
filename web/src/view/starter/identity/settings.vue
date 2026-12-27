<template><PageContainer :title="t('identity.settings.title')" :notice="notice"><p v-if="error" role="alert">{{ error }}</p><form v-if="row" @submit.prevent="save"><label class="starter-control-label">{{ t('identity.tenants.name') }}<input v-model="name" class="starter-native-field" required maxlength="100" :readonly="!canAct('tenant', 'update')"></label><p class="identity-break">{{ t('identity.settings.id') }}{{ row.id }} <el-button @click="copy(row.id)">{{ t('identity.settings.copyId') }}</el-button></p><p>{{ t('identity.settings.idHint', { status: t(row.enabled ? 'identity.common.enabled' : 'identity.common.disabled') }) }}</p><label v-if="canAct('tenant', 'update')" class="starter-control-label">{{ t('identity.settings.reason') }}<input v-model="reason" class="starter-native-field" required maxlength="500"></label><el-button v-if="canAct('tenant', 'update')" native-type="submit" type="primary" :disabled="busy">{{ t('common.save') }}</el-button><el-button @click="reload">{{ t('identity.common.refresh') }}</el-button></form></PageContainer></template>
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
<style scoped>form { max-inline-size: 40rem; display: grid; gap: 1rem; }.identity-break { overflow-wrap: anywhere; }</style>
