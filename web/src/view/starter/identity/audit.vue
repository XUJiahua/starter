<template><PageContainer :title="t(application.tenant ? 'identity.audit.tenantTitle' : 'identity.audit.platformTitle')" :description="t('identity.audit.description')">
  <form class="identity-filter" :aria-label="t('identity.audit.filter')" @submit.prevent="search">
    <label class="starter-control-label">{{ t('identity.audit.eventType') }}<select v-model="filter.action" class="starter-native-field"><option value="">{{ t('identity.audit.allEvents') }}</option><optgroup v-for="group in groups" :key="group.id" :label="group.label"><option v-for="code in group.codes" :key="code" :value="code">{{ auditActionText(code) }}</option></optgroup></select></label>
    <label v-if="application.tenant && members.length" class="starter-control-label">{{ t('identity.audit.person') }}<select v-model="filter.actor" class="starter-native-field"><option value="">{{ t('identity.audit.allPeople') }}</option><option v-for="m in members" :key="m.accountId" :value="m.accountId">{{ m.displayName || m.email || t('identity.common.noDisplayName') }}</option></select></label>
    <div v-else-if="!application.tenant" class="starter-control-label identity-person"><span id="audit-person-label">{{ t('identity.audit.person') }}</span><div class="identity-person-control"><el-button aria-labelledby="audit-person-label audit-person-value" :aria-expanded="picking" aria-controls="audit-person-picker" @click="picking = !picking"><span id="audit-person-value">{{ actorChoice ? personText(actorChoice) : t('identity.audit.allPeople') }}</span></el-button><el-button v-if="filter.actor" :aria-label="t('identity.audit.clearPerson')" @click="clearActor">×</el-button></div></div>
    <label class="starter-control-label identity-date">{{ t('identity.audit.timeRange') }}<el-date-picker v-model="filter.range" type="datetimerange" :format="dateFormat" :start-placeholder="t('identity.audit.from')" :end-placeholder="t('identity.audit.to')" :range-separator="t('identity.audit.rangeSeparator')" :clearable="true" /></label>
    <label class="starter-control-label identity-object">{{ t('identity.audit.objectId') }}<input v-model="filter.resource" class="starter-native-field" maxlength="200" :placeholder="t('identity.audit.optional')"></label>
    <div class="identity-filter-actions"><el-button native-type="submit" type="primary" :disabled="busy">{{ t('identity.audit.query') }}</el-button><el-button :disabled="busy" @click="reset">{{ t('common.reset') }}</el-button></div>
  </form>
  <div v-if="!application.tenant && picking" id="audit-person-picker" class="identity-person-filter"><AccountPicker v-model="actorPick" platform /></div>
  <p v-if="error" role="alert">{{ error }}</p>
  <el-table class="identity-audit-table" size="small" :data="rows" v-loading="busy" :empty-text="t('identity.audit.empty')">
    <el-table-column :label="t('identity.audit.time')" :min-width="wide ? 150 : 110"><template #default="{ row }"><time :datetime="row.createdAt" :title="`UTC ${row.createdAt}`">{{ localTime(row.createdAt) }}</time></template></el-table-column>
    <el-table-column :label="t('identity.audit.event')" min-width="200"><template #default="{ row }"><span class="identity-cell-title">{{ auditActionText(row.action) }}</span><span class="identity-cell-sub" :title="eventSub(row)">{{ eventSub(row) }}</span></template></el-table-column>
    <el-table-column v-if="wide" :label="t('identity.audit.actor')" min-width="170"><template #default="{ row }"><span class="identity-cell-line" :title="actorText(row)">{{ actorText(row) }}</span></template></el-table-column>
    <el-table-column v-if="wide" :label="t('identity.audit.object')" min-width="170"><template #default="{ row }"><span class="identity-cell-line" :title="resourceText(row)">{{ resourceText(row) }}</span></template></el-table-column>
    <el-table-column :label="t('common.actions')" width="96" fixed="right"><template #default="{ row }"><el-button size="small" @click="selected = row; opened = true">{{ t('identity.audit.detail') }}</el-button></template></el-table-column>
  </el-table>
  <div class="identity-pager"><el-button :disabled="busy || !offset" @click="page(-25)">{{ t('common.previous') }}</el-button><el-button :disabled="busy || rows.length < 25" @click="page(25)">{{ t('common.next') }}</el-button></div>
  <el-drawer v-model="opened" :title="t('identity.audit.detailTitle')" size="min(700px, 100vw)" class="starter-application">
    <dl v-if="selected" class="identity-audit-fields">
      <dt>{{ t('identity.audit.event') }}</dt><dd>{{ auditActionText(selected.action) }} <code>{{ selected.action }}</code></dd>
      <dt>{{ t('identity.audit.time') }}</dt><dd>{{ fullTime(selected.createdAt) }}<span class="identity-cell-sub">UTC {{ selected.createdAt }}</span></dd>
      <dt>{{ t('identity.audit.actor') }}</dt><dd>{{ actorText(selected) }}<EntityId v-if="selected.actorAccountId" :value="selected.actorAccountId" /></dd>
      <dt>{{ t('identity.audit.method') }}</dt><dd>{{ methodText(selected.authMethod) }}</dd>
      <dt>{{ t('identity.audit.object') }}</dt><dd>{{ resourceText(selected) }}<EntityId v-if="selected.resourceId" :value="selected.resourceId" /></dd>
      <dt>{{ t('identity.audit.source') }}</dt><dd>{{ sourceText(selected.source) }}</dd>
      <dt>{{ t('identity.audit.reason') }}</dt><dd>{{ selected.reason || t('identity.common.notProvided') }}</dd>
      <dt>{{ t('identity.audit.before') }}</dt><dd><pre>{{ pretty(selected.before) }}</pre></dd>
      <dt>{{ t('identity.audit.after') }}</dt><dd><pre>{{ pretty(selected.after) }}</pre></dd>
      <dt>{{ t('identity.audit.requestId') }}</dt><dd><EntityId :value="selected.requestId" /></dd>
      <dt>Trace ID</dt><dd><EntityId :value="selected.traceId" /></dd>
    </dl>
  </el-drawer>
</PageContainer></template>
<script setup>
import { ref, reactive, computed, onMounted, watch } from 'vue'
import PageContainer from '@/components/starter/PageContainer.vue'
import EntityId from '@/components/starter/EntityId.vue'
import AccountPicker from '@/components/starter/identity/AccountPicker.vue'
import { application } from '@/starter/context'
import { identityAPI, tenantURL, useIdentityTask, personText, auditActionGroups, auditActionText } from '@/starter/identity'
import { namespaceCapability } from '@/starter/permissions'
import { formatTimestamp } from '@/starter/format'
import { locale, t } from '@/starter/locale'
import { useModalPause } from '@/starter/presentation'
import { useWideViewport } from '@/starter/viewport'
const rows = ref([]), offset = ref(0), selected = ref(null), opened = ref(false), members = ref([]), actorPick = ref(null), actorChoice = ref(null), picking = ref(false), wide = useWideViewport()
const blank = () => ({ action: '', actor: '', range: null, resource: '' })
const groups = computed(() => auditActionGroups())
// Element Plus formats the picker, so the displayed date follows the interface language, not the browser's.
const dateFormat = computed(() => locale.value === 'en-US' ? 'MMM D, YYYY HH:mm' : 'YYYY-MM-DD HH:mm')
const filter = reactive(blank()), applied = ref(blank())
const { error, busy, run } = useIdentityTask()
useModalPause(opened)
const sourceKeys = ['platform', 'tenant', 'business', 'local', 'oidc', 'operator'], methodKeys = ['local', 'oidc', 'operator']
const sourceText = value => sourceKeys.includes(value) ? t(`identity.audit.source.${value}`) : value || t('identity.common.notProvided')
const methodText = value => methodKeys.includes(value) ? t(`identity.audit.method.${value}`) : value || t('identity.common.notProvided')
const localTime = value => new Intl.DateTimeFormat(locale.value, { dateStyle: 'short', timeStyle: 'medium' }).format(new Date(value))
const fullTime = value => formatTimestamp(value, locale.value) || value
const actorText = row => row.actorLabel ? personText(row.actorLabel) : row.actorAccountId ? t('identity.audit.hiddenPerson') : row.actor || t('identity.common.notProvided')
const kindKeys = ['account', 'member', 'role', 'tenant', 'provider', 'identity', 'record']
const kindText = kind => kindKeys.includes(kind) ? t(`identity.audit.kind.${kind}`) : ''
// The column heading already says "Object", so accounts show only the person; other kinds keep a short type prefix.
function resourceText(row) { const l = row.resourceLabel; if (!l) return row.resourceId || '—'; if (l.name || l.detail) return l.kind === 'account' || !kindText(l.kind) ? personText(l) : t('identity.audit.kindName', { kind: kindText(l.kind), name: personText(l) }); return kindText(l.kind) || t('identity.audit.objectFallback') }
const eventSub = row => [wide.value ? sourceText(row.source) : actorText(row), row.reason].filter(Boolean).join(' · ')
function pretty(raw) { if (!raw || raw === 'null') return t('identity.common.none'); try { return JSON.stringify(JSON.parse(raw), null, 2) } catch { return raw } }
function query() {
  const f = applied.value, params = new URLSearchParams({ limit: '25', offset: String(offset.value) })
  if (f.action) params.set('action', f.action)
  if (f.actor) params.set('actor', f.actor)
  if (f.resource) params.set('resourceId', f.resource)
  if (f.range?.[0]) params.set('from', new Date(f.range[0]).toISOString())
  if (f.range?.[1]) params.set('to', new Date(f.range[1]).toISOString())
  return params.toString()
}
const reload = () => run(async () => { rows.value = (await identityAPI(`${application.tenant ? tenantURL('/audit') : '/platform/audit'}?${query()}`)).data })
function search() {
  applied.value = { ...filter, resource: filter.resource.trim() }; offset.value = 0; reload()
}
function reset() { Object.assign(filter, blank()); actorPick.value = null; actorChoice.value = null; picking.value = false; search() }
function clearActor() { actorPick.value = null; actorChoice.value = null; filter.actor = ''; search() }
watch(actorPick, value => { if (!value) return; filter.actor = value.id; actorChoice.value = { kind: 'account', name: value.displayName, detail: value.email }; picking.value = false; search() })
function page(n) { offset.value += n; reload() }
onMounted(async () => {
  if (application.tenant && namespaceCapability()?.permissions['members.read']) { try { members.value = (await identityAPI(tenantURL('/members?limit=100&offset=0'))).data } catch { members.value = [] } }
  reload()
})
</script>
<style scoped>
.identity-filter { display: flex; align-items: end; gap: .75rem 1rem; flex-wrap: wrap; margin-block-end: .75rem; }
.identity-filter .starter-control-label { flex: 1 1 11rem; min-inline-size: 0; }
.identity-filter .starter-native-field { inline-size: 100%; }
.identity-filter .identity-date { flex: 1 1 22rem; }
.identity-filter .identity-object { flex-basis: 9rem; }
.identity-filter .identity-person { flex: 1 1 11rem; }
.identity-person-control { display: flex; gap: .25rem; }
.identity-person-control .el-button { margin: 0; max-inline-size: 100%; }
.identity-filter :deep(.el-date-editor) { inline-size: 100%; }
.identity-filter-actions { display: flex; gap: .75rem; }
.identity-filter-actions .el-button, .identity-person-filter .el-button, .identity-pager .el-button { margin: 0; }
.identity-person-filter { margin-block-end: .75rem; padding: .75rem 1rem; border: 1px solid var(--starter-border); border-radius: var(--starter-radius); }
.identity-person-filter summary { min-block-size: 44px; display: flex; align-items: center; cursor: pointer; color: var(--starter-accent); font-weight: 600; }
.identity-cell-title { display: block; line-height: 1.3; }
.identity-cell-line { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.identity-audit-table :deep(.el-table__cell) { padding-block: 3px; }
.identity-audit-table :deep(.cell) { line-height: 1.3; }
.identity-cell-sub { display: block; color: var(--starter-muted); font-size: .8125rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; line-height: 1.3; }
.identity-pager { display: flex; gap: .75rem; margin-block-start: 1rem; }
.identity-audit-fields { display: grid; grid-template-columns: minmax(5rem, 8rem) minmax(0, 1fr); gap: .75rem 1rem; margin: 0; }
.identity-audit-fields dt { color: var(--starter-muted); font-size: .875rem; }
.identity-audit-fields dd { margin: 0; overflow-wrap: anywhere; min-inline-size: 0; }
.identity-audit-fields code { color: var(--starter-muted); font-size: .8125rem; }
pre { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; font-size: .8125rem; background: var(--starter-raised); padding: .5rem .75rem; border-radius: var(--starter-control-radius); }
@media (max-width: 30rem) { .identity-audit-fields { grid-template-columns: 1fr; gap: .125rem; } .identity-audit-fields dd { margin-block-end: .625rem; } }
</style>
