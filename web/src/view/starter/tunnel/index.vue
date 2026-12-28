<template>
  <PageContainer class="tunnel-page" :title="t('tunnel.site.listTitle')" :description="t('tunnel.site.listHelp')" :notice="notice">
    <template #actions>
      <RouterLink class="tunnel-back" :to="{ name: 'StarterTunnelOnboarding', query: { tenant } }">{{ t('tunnel.onboard.title') }}</RouterLink>
      <el-button ref="refreshButton" :disabled="!available || loading || busy" @click="load">{{ t('tunnel.site.refreshSites') }}</el-button>
      <el-button v-if="allowed('create')" type="primary" :disabled="!available || !snapshotReady || loading || busy || !!editor" @click="edit(null, $event)">{{ t('tunnel.site.newSite') }}</el-button>
    </template>
    <p v-if="domain.managementOnly" class="tunnel-notice" role="status">{{ t('tunnel.management') }}</p>
    <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
    <RecordEditor v-if="editor" kind="sites" :row="editor.row" :available="available && snapshotReady && !loading && allowed(editor.row ? 'update' : 'create', editor.row)" :busy="busy" :error="editError" @save="save" @cancel="cancelEdit" />
    <p v-if="!hasTenant">{{ t('tunnel.site.noTenant') }}</p>
    <p v-else-if="!allowed('read')">{{ t('tunnel.site.noSiteRead') }}</p>
    <p v-else-if="loading && !rows.length" role="status">{{ t('tunnel.site.refreshed') }}</p>
    <p v-else-if="!rows.length && !error">{{ t('tunnel.site.emptyList') }}</p>
    <ul v-if="rows.length" class="tunnel-list" role="list" :aria-label="t('tunnel.site.allowedSites')">
      <li v-for="row in rows" :key="row.id" class="tunnel-card">
        <header><h2><RouterLink :to="detailLocation(row)">{{ row.title }}</RouterLink></h2><StatusBadge :tone="row.enabled ? 'success' : 'neutral'" :label="row.enabled ? t('tunnel.setup.enabled') : t('tunnel.setup.unavailable')" /></header>
        <dl><dt>{{ t('tunnel.setup.identifier') }}</dt><dd><EntityId :value="row.id" :reveal-label="t('identity.common.viewId')" /></dd><dt>{{ t('tunnel.site.updated') }}</dt><dd>{{ row.updatedAt }}</dd><dt>{{ t('tunnel.setup.version') }}</dt><dd>{{ row.version }}</dd></dl>
        <div class="tunnel-actions">
          <RouterLink class="tunnel-back" :to="detailLocation(row)" :aria-label="t('tunnel.site.viewName', { name: row.title })">{{ t('tunnel.site.view') }}</RouterLink>
          <el-button v-if="allowed('update', row)" :disabled="!available || !snapshotReady || loading || busy || !!editor" @click="edit(row, $event)">{{ t('tunnel.site.editSite') }}</el-button>
          <el-button v-if="allowed('delete', row)" type="danger" plain :disabled="!available || !snapshotReady || loading || busy || !!editor" @click="remove(row)">{{ t('tunnel.site.deleteSite') }}</el-button>
        </div>
      </li>
    </ul>
    <div v-if="allowed('read')" class="tunnel-actions tunnel-pagination" :aria-label="t('tunnel.site.sitePages')">
      <el-button :disabled="!available || !snapshotReady || loading || busy || !!editor || offset === 0" @click="page(-20)">{{ t('tunnel.site.previous') }}</el-button><span>{{ t('tunnel.site.page', { n: offset / 20 + 1 }) }}</span><el-button :disabled="!available || !snapshotReady || loading || busy || !!editor || rows.length < 20 || offset >= 100000" @click="page(20)">{{ t('tunnel.site.next') }}</el-button>
    </div>
    <p v-if="!domain.managementOnly" class="tunnel-help">{{ t('tunnel.site.listNote') }}</p>
  </PageContainer>
</template>
<script setup>
import StatusBadge from '@/components/starter/StatusBadge.vue'
import { nextTick, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import PageContainer from '@/components/starter/PageContainer.vue'
import EntityId from '@/components/starter/EntityId.vue'
import { canAct } from '@/starter/permissions'
import { session } from '@/starter/session'
import { confirmAction, errorText, usePageContext, usePageLoader } from '@/starter/page'
import { t } from '@/starter/locale'
import { getTunnelDomain, createRecord, deleteRecord, listSites, updateRecord } from '@/api/starter/tunnel'
import RecordEditor from './RecordEditor.vue'
import './tunnel.css'
const { available, hasTenant, tenant } = usePageContext()
const route = useRoute(), router = useRouter(), refreshButton = ref(null)
let editorInvoker
const snapshotReady = ref(false)
const domain = ref({})
const rows = ref([]), loading = ref(false), busy = ref(false), offset = ref(0), editor = ref(null), error = ref(''), editError = ref(''), notice = ref('')
let sequence = 0, mounted = true
const allowed = (action, row) => canAct('tunnel', `sites.${action}`, row)
async function load() {
  const seq = ++sequence
  snapshotReady.value = false
  if (!available.value || !tenant.value || !allowed('read')) return
  loading.value = true; error.value = ''
  try { const [result, info] = await Promise.all([listSites(tenant.value, offset.value), getTunnelDomain(tenant.value)]); if (mounted && seq === sequence) { domain.value = info.data; rows.value = result.data || []; snapshotReady.value = true } } catch (err) { if (mounted && seq === sequence) error.value = errorText(err) } finally { if (mounted && seq === sequence) loading.value = false }
}
function detailLocation(row) {
  return { name: 'StarterTunnelSite', params: { id: row.id }, query: { ...route.query, tenant: tenant.value }, state: { starterTunnelList: { tenant: tenant.value, offset: offset.value } } }
}
function edit(row, event) { editorInvoker = event.currentTarget; editError.value = ''; editor.value = { row: row ? { ...row } : null } }
async function cancelEdit() {
  const invoker = editorInvoker, stamp = session.capture(), target = tenant.value
  editor.value = null; editorInvoker = null
  await nextTick()
  if (mounted && session.current(stamp) && tenant.value === target) {
    const element = invoker?.isConnected && !invoker.disabled ? invoker : refreshButton.value?.$el
    element?.focus()
  }
}
function page(delta) { offset.value += delta; load() }
async function save(fields) {
  if (!editor.value) return
  const stamp = session.capture(), row = editor.value?.row, target = tenant.value
  if (busy.value || loading.value || !snapshotReady.value || !available.value || !allowed(row ? 'update' : 'create', row)) return
  busy.value = true; editError.value = ''
  try {
    if (row) await updateRecord(target, 'sites', row, fields)
    else await createRecord(target, 'sites', fields)
    if (mounted && session.current(stamp)) { editor.value = null; notice.value = t('tunnel.site.siteSaved'); await load() }
  } catch (err) { if (mounted && session.current(stamp)) editError.value = errorText(err) } finally { if (mounted) busy.value = false }
}
async function remove(row) {
  if (busy.value || loading.value || !snapshotReady.value || !available.value || !allowed('delete', row)) return
  try {
    await confirmAction(t('tunnel.site.confirmSiteDelete', { name: row.title }), t('tunnel.site.deleteSite'), { type: 'warning', confirmButtonText: t('tunnel.site.ok'), cancelButtonText: t('tunnel.site.cancel') })
    const stamp = session.capture(); busy.value = true
    await deleteRecord(tenant.value, 'sites', row)
    if (mounted && session.current(stamp)) { notice.value = t('tunnel.site.siteDeleted'); await load() }
  } catch (err) { if (mounted && err !== 'cancel' && err !== 'close') error.value = errorText(err) } finally { if (mounted) busy.value = false }
}
watch(tenant, () => { sequence++; rows.value = []; offset.value = 0; editor.value = null; error.value = ''; notice.value = ''; load() })
usePageLoader(load)
onMounted(() => {
  const state = router.options.history.state?.starterTunnelList, value = state?.tenant === tenant.value ? state.offset : 0
  if (Number.isInteger(value) && value >= 0 && value <= 100000 && value % 20 === 0) offset.value = value
  load()
})
onBeforeUnmount(() => { mounted = false; sequence++ })
</script>
