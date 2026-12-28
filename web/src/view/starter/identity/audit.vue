<template><PageContainer :title="t(application.tenant ? 'identity.audit.tenantTitle' : 'identity.audit.platformTitle')" :description="t('identity.audit.description')">
  <form class="identity-filter" :aria-label="t('identity.audit.filter')" @submit.prevent="search">
    <div class="audit-primary">
      <label class="starter-control-label">{{ t('identity.audit.eventType') }}<select v-model="filter.action" class="starter-native-field"><option value="">{{ t('identity.audit.allEvents') }}</option><optgroup v-for="group in groups" :key="group.id" :label="group.label"><option v-for="code in group.codes" :key="code" :value="code">{{ auditActionText(code) }}</option></optgroup></select></label>
      <label v-if="application.tenant && members.length" class="starter-control-label">{{ t('identity.audit.person') }}<select v-model="filter.actor" class="starter-native-field"><option value="">{{ t('identity.audit.allPeople') }}</option><option v-for="m in members" :key="m.accountId" :value="m.accountId">{{ filterPerson(m) }}</option></select></label>
      <div v-else-if="!application.tenant" class="starter-control-label identity-person">
        <span id="audit-person-label">{{ t('identity.audit.person') }}</span>
        <div ref="personControl" class="identity-person-control">
          <el-button aria-labelledby="audit-person-label audit-person-value" :aria-expanded="picking" aria-controls="audit-person-picker" @click="picking = !picking">
            <span id="audit-person-value">
              <template v-if="actorPick">
                <span class="actor-name" :title="personName(actorPick)">{{ personName(actorPick) }}</span>
                <bdi>{{ actorPick.shortId }}</bdi>
              </template>
              <template v-else>{{ t('identity.audit.allPeople') }}</template>
            </span>
          </el-button>
          <el-button v-if="filter.actor" :aria-label="t('identity.audit.clearPerson')" @click="clearActor">×</el-button>
        </div>
      </div>
    </div>
    <button v-if="!wide" type="button" class="audit-toggle" :aria-expanded="expanded" aria-controls="audit-advanced" @click="toggleAdvanced">
      {{ t('identity.audit.more') }}<span v-if="advancedCount">{{ advancedCount }}</span>
      <el-icon aria-hidden="true"><ArrowDown /></el-icon>
    </button>
    <div v-show="wide || expanded" id="audit-advanced" ref="advanced" class="audit-advanced">
      <label v-if="wide && !partialRange" class="starter-control-label identity-date">
        {{ t('identity.audit.timeRange') }}
        <el-date-picker v-model="filter.range" type="datetimerange" :format="dateFormat" :start-placeholder="t('identity.audit.from')" :end-placeholder="t('identity.audit.to')" :range-separator="t('identity.audit.rangeSeparator')" :clearable="true" />
      </label>
      <template v-else>
        <div v-for="(key, index) in ['from', 'to']" :key="key" class="starter-control-label identity-instant">
          <label :for="'audit-' + key">{{ index === 0 ? t('identity.audit.from') : t('identity.audit.to') }}</label>
          <input
            :id="'audit-' + key" class="starter-native-field" type="datetime-local"
            :value="localInputs[index]" :min="index === 1 ? localInputs[0] : undefined"
            :max="(index === 0 && localInputs[1]) || '9999-12-31T23:59'" @input="setInstant(index, $event.target.value)"
          >
          <time v-if="localInputs[index]" :datetime="localInputs[index]" aria-hidden="true">{{ localInputs[index].replace('T', ' ') }}</time>
        </div>
      </template>
      <label class="starter-control-label identity-object">{{ t('identity.audit.objectId') }}<input v-model="filter.resource" class="starter-native-field" maxlength="200" :placeholder="t('identity.audit.optional')"></label>
    </div>
    <div class="identity-filter-actions"><el-button native-type="submit" type="primary" :disabled="busy">{{ t('identity.audit.query') }}</el-button><el-button :disabled="busy" @click="reset">{{ t('common.reset') }}</el-button></div>
  </form>
  <p v-if="activeSummary" class="audit-summary" role="status">{{ t('identity.audit.applied') }} · {{ activeSummary }}</p>
  <EntityId
    v-if="isOpaqueName(applied.resource)" class="audit-applied-id" :value="applied.resource"
    :reveal-label="t('identity.audit.appliedObject')" :copy-label="t('identity.audit.copyObject')"
  />
  <p v-if="!busy && changed" class="audit-summary pending">
    {{ t('identity.audit.pending') }}<template v-if="!wide && !expanded && advancedCount"> · {{ describeAdvanced(filter).join(' · ') }}</template>
  </p>
  <div v-if="!application.tenant && picking" id="audit-person-picker" class="identity-person-filter"><AccountPicker v-model="actorPick" platform /></div>
  <p v-if="error" role="alert">{{ error }}</p>
  <IdentityTable
    :rows="rows"
    :busy="busy"
    :label="t(application.tenant ? 'identity.audit.tenantTitle' : 'identity.audit.platformTitle')"
    :empty="t('identity.audit.empty')"
    :headings="{ time: t('identity.audit.time'), event: t('identity.audit.event'), actor: t('identity.audit.actor'), target: t('identity.audit.object') }"
  >
    <template #time="{ row }">
      <time :datetime="row.createdAt" :title="`UTC ${row.createdAt}`">{{ localTime(row.createdAt) }}</time>
    </template>
    <template #event="{ row }">
      <span class="identity-cell-title">{{ auditActionText(row.action) }}</span>
      <span class="identity-cell-sub" :title="eventSub(row)">{{ eventSub(row) }}</span>
    </template>
    <template #actor="{ row }"><span class="identity-cell-line" :title="actorText(row)">{{ actorText(row) }}</span></template>
    <template #target="{ row }"><span class="identity-cell-line" :title="resourceText(row)">{{ resourceText(row) }}</span></template>
    <template #actions="{ row }"><el-button @click="selected = row; opened = true">{{ t('identity.audit.detail') }}</el-button></template>
  </IdentityTable>
  <div class="identity-pager"><el-button :disabled="busy || !offset" @click="page(-25)">{{ t('common.previous') }}</el-button><el-button :disabled="busy || rows.length < 25" @click="page(25)">{{ t('common.next') }}</el-button></div>
  <IdentityDrawer v-model="opened" :title="t('identity.audit.detailTitle')" size="min(700px, 100vw)">
    <div v-if="selected" :key="selected.id">
      <dl class="identity-audit-fields">
        <dt>{{ t('identity.audit.event') }}</dt><dd>{{ auditActionText(selected.action) }} <code>{{ selected.action }}</code></dd>
        <dt>{{ t('identity.audit.time') }}</dt><dd>{{ fullTime(selected.createdAt) }}<span class="identity-cell-sub">UTC {{ selected.createdAt }}</span></dd>
        <dt>{{ t('identity.audit.actor') }}</dt><dd>{{ actorText(selected) }}</dd>
        <dt>{{ t('identity.audit.method') }}</dt><dd>{{ methodText(selected.authMethod) }}</dd>
        <dt>{{ t('identity.audit.object') }}</dt><dd>{{ resourceText(selected) }}</dd>
        <dt>{{ t('identity.audit.source') }}</dt><dd>{{ sourceText(selected.source) }}</dd>
        <dt>{{ t('identity.audit.reason') }}</dt><dd>{{ selected.reason || t('identity.common.notProvided') }}</dd>
      </dl>
      <details class="audit-inspect">
        <summary>{{ t('identity.audit.rawChanges') }}</summary>
        <dl class="identity-audit-fields">
          <dt>{{ t('identity.audit.before') }}</dt><dd><pre>{{ pretty(selected.before) }}</pre></dd>
          <dt>{{ t('identity.audit.after') }}</dt><dd><pre>{{ pretty(selected.after) }}</pre></dd>
        </dl>
      </details>
      <details class="audit-inspect">
        <summary>{{ t('identity.audit.diagnostics') }}</summary>
        <dl class="identity-audit-fields">
          <template v-if="selected.actorAccountId || isOpaqueName(selected.actor)">
            <dt>{{ t('identity.audit.actor') }}</dt><dd><EntityId :value="selected.actorAccountId || selected.actor" /></dd>
          </template>
          <template v-if="hasRawLabel(selected.resourceLabel)">
            <dt>{{ t('identity.audit.object') }}</dt><dd><EntityId :value="selected.resourceLabel.name" /></dd>
          </template>
          <dt>{{ t('identity.audit.objectId') }}</dt><dd><EntityId :value="selected.resourceId" /></dd>
          <dt>{{ t('identity.audit.requestId') }}</dt><dd><EntityId :value="selected.requestId" /></dd>
          <dt>Trace ID</dt><dd><EntityId :value="selected.traceId" /></dd>
        </dl>
      </details>
    </div>
  </IdentityDrawer>
</PageContainer></template>
<script setup>
import { ArrowDown } from '@element-plus/icons-vue'
import IdentityDrawer from '@/components/starter/identity/IdentityDrawer.vue'
import IdentityTable from '@/components/starter/identity/IdentityTable.vue'
import { ref, reactive, computed, nextTick, onMounted, watch } from 'vue'
import PageContainer from '@/components/starter/PageContainer.vue'
import EntityId from '@/components/starter/EntityId.vue'
import AccountPicker from '@/components/starter/identity/AccountPicker.vue'
import { hasRoleReference, isOpaqueName, roleTitle, shortReference } from '@/starter/identifiers'
import { application } from '@/starter/context'
import { identityAPI, tenantURL, useIdentityTask, personText, auditActionGroups, auditActionText } from '@/starter/identity'
import { namespaceCapability } from '@/starter/permissions'
import { formatTimestamp } from '@/starter/format'
import { locale, t } from '@/starter/locale'
import { useModalPause } from '@/starter/presentation'
import { useWideViewport } from '@/starter/viewport'
const rows = ref([]), offset = ref(0), selected = ref(null), opened = ref(false), members = ref([]), actorPick = ref(null), picking = ref(false)
const blank = () => ({ action: '', actor: '', range: null, resource: '' })
const groups = computed(() => auditActionGroups())
// Element Plus formats the picker, so the displayed date follows the interface language, not the browser's.
const dateFormat = computed(() => locale.value === 'en-US' ? 'MMM D, YYYY HH:mm' : 'YYYY-MM-DD HH:mm')
const filter = reactive(blank()), applied = ref(blank())
// The two-calendar popover is wider than a phone. Keep partial ranges editable
// across resizes and translate wall time using the selected date's UTC offset.
const wide = useWideViewport()
const partialRange = computed(() => !!filter.range?.[0] !== !!filter.range?.[1])
const expanded = ref(false), advanced = ref()
function toggleAdvanced() {
  // An invalid native input must stay visible for the browser's error and focus.
  const invalid = advanced.value?.querySelector(':invalid')
  if (expanded.value && invalid) { invalid.reportValidity(); return }
  expanded.value = !expanded.value
}
function wallTime(date) {
  if (!date) return ''
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}
const localInputs = computed(() => [0, 1].map(index => wallTime(filter.range?.[index])))
function setInstant(index, value) {
  const range = [...(filter.range || [null, null])]
  range[index] = value && Number.isFinite(Date.parse(value)) ? new Date(value) : null
  filter.range = range.some(Boolean) ? range : null
}
const { error, busy, run } = useIdentityTask()
useModalPause(opened)
const sourceKeys = ['platform', 'tenant', 'business', 'local', 'oidc', 'operator'], methodKeys = ['local', 'oidc', 'operator']
const sourceText = value => sourceKeys.includes(value) ? t(`identity.audit.source.${value}`) : value || t('identity.common.notProvided')
const methodText = value => methodKeys.includes(value) ? t(`identity.audit.method.${value}`) : value || t('identity.common.notProvided')
const localTime = value => new Intl.DateTimeFormat(locale.value, { dateStyle: 'short', timeStyle: 'medium' }).format(new Date(value))
const fullTime = value => formatTimestamp(value, locale.value) || value
const actorText = row => row.actorLabel ? personText(row.actorLabel) : row.actorAccountId ? t('identity.audit.hiddenPerson') : isOpaqueName(row.actor) ? t('identity.person.unknown') : row.actor || t('identity.common.notProvided')
const memberIds = computed(() => members.value.map(member => member.accountId))
const resourceIds = computed(() => rows.value.map(row => row.resourceId))
const personName = person => person.displayName || person.username || person.email || t('identity.common.noDisplayName')
function filterPerson(person) {
  const detail = person.username || person.email
  const name = personName(person)
  const code = person.shortId || shortReference(person.accountId, memberIds.value)
  return [name, code, detail !== name && detail].filter(Boolean).join(' · ')
}
const kindKeys = ['account', 'member', 'role', 'tenant', 'provider', 'identity', 'record']
const kindText = kind => kindKeys.includes(kind) ? t(`identity.audit.kind.${kind}`) : ''
const hasRawLabel = label => label?.kind === 'role' ? hasRoleReference(label.name) : isOpaqueName(label?.name)
// The column heading already says "Object", so accounts show only the person; other kinds keep a short type prefix.
function resourceText(row) {
  const label = row.resourceLabel
  const kind = kindText(label?.kind)
  if (!label && !isOpaqueName(row.resourceId)) return row.resourceId || '—'
  if (!label || isOpaqueName(label.name) || !label.name && !label.detail) {
    // No lookup for a missing label. Distinguish otherwise identical objects
    // using only the reference already present in this audit event.
    return [kind || t('identity.audit.objectFallback'), shortReference(row.resourceId, resourceIds.value)].filter(Boolean).join(' ')
  }
  if (label.kind === 'role') return t('identity.audit.kindName', { kind, name: roleTitle(label.name) })
  return label.kind === 'account' || !kind ? personText(label) : t('identity.audit.kindName', { kind, name: personText(label) })
}
const eventSub = row => [sourceText(row.source), row.reason].filter(Boolean).join(' · ')
function pretty(raw) { if (!raw || raw === 'null') return t('identity.common.none'); try { return JSON.stringify(JSON.parse(raw), null, 2) } catch { return raw } }
function query(f, start = 0) {
  const params = new URLSearchParams({ limit: '25', offset: String(start) })
  if (f.action) params.set('action', f.action)
  if (f.actor) params.set('actor', f.actor)
  if (f.resource) params.set('resourceId', f.resource)
  if (f.range?.[0]) params.set('from', new Date(f.range[0]).toISOString())
  if (f.range?.[1]) params.set('to', new Date(f.range[1]).toISOString())
  return params.toString()
}
function describeAdvanced(f) {
  const parts = []
  if (f.range?.[0]) parts.push(t('identity.audit.from') + ' ' + wallTime(f.range[0]).replace('T', ' '))
  if (f.range?.[1]) parts.push(t('identity.audit.to') + ' ' + wallTime(f.range[1]).replace('T', ' '))
  const id = f.resource.trim()
  const peers = [applied.value.resource, filter.resource.trim()]
  if (id) parts.push(t('identity.audit.objectId') + ' ' + (isOpaqueName(id) ? shortReference(id, peers) : id))
  return parts
}
const advancedCount = computed(() => describeAdvanced(filter).length)
const draft = computed(() => {
  const person = actorPick.value || members.value.find(item => item.accountId === filter.actor)
  const actorName = person && filterPerson(person)
  return { ...filter, resource: filter.resource.trim(), actorName }
})
const changed = computed(() => query(draft.value) !== query(applied.value))
const activeSummary = computed(() => {
  const f = applied.value
  return [f.action && auditActionText(f.action), f.actor && (f.actorName || t('identity.common.noDisplayName')), ...describeAdvanced(f)].filter(Boolean).join(' · ')
})
// The summary and offset describe the rows on screen, including after a failed request.
function reload(criteria = applied.value, start = 0) {
  return run(async () => {
    const result = await identityAPI(`${application.tenant ? tenantURL('/audit') : '/platform/audit'}?${query(criteria, start)}`)
    rows.value = result.data
    applied.value = criteria
    offset.value = start
  })
}
function search() { reload(draft.value) }
function reset() {
  // A partially typed date has an empty value even while its native editor is invalid.
  for (const input of advanced.value.querySelectorAll('input[type="datetime-local"]')) input.value = ''
  Object.assign(filter, blank())
  actorPick.value = null
  picking.value = false
  search()
}
const personControl = ref(null)
function applyActor(id) {
  filter.actor = id
  picking.value = false
  search()
  nextTick(() => personControl.value?.querySelector('button')?.focus())
}
function clearActor() { actorPick.value = null; applyActor('') }
watch(actorPick, value => { if (value) applyActor(value.id) })
function page(n) { reload(applied.value, offset.value + n) }
onMounted(async () => {
  if (application.tenant && namespaceCapability()?.permissions['members.read']) { try { members.value = (await identityAPI(tenantURL('/members?limit=100&offset=0'))).data } catch { members.value = [] } }
  reload()
})
</script>
<style scoped>
.audit-primary, .audit-advanced { display: contents; }
.audit-summary { font-size: var(--starter-font-support); margin: 0 0 var(--starter-space-md); color: var(--starter-muted); overflow-wrap: anywhere; }
.audit-summary.pending { color: var(--starter-warning); }
.audit-toggle {
  display: inline-flex; align-items: center; gap: var(--starter-space);
  min-block-size: max(44px, var(--starter-control-height)); max-inline-size: 100%;
  background: none; border: 0; padding: 0; color: var(--starter-accent); font: inherit;
  cursor: pointer; overflow-wrap: anywhere;
}
.audit-toggle span { font-weight: 650; font-variant-numeric: tabular-nums; }
.audit-toggle[aria-expanded="true"] .el-icon { transform: rotate(180deg); }
@media (max-width: 49.999rem) {
  .identity-filter .audit-primary, .identity-filter .audit-advanced {
    flex: 1 0 100%; display: flex; flex-wrap: wrap; align-items: end;
    gap: var(--starter-space-sm); min-inline-size: 0;
  }
  .identity-filter .audit-primary .starter-control-label { flex-basis: 9.5rem; }
  .identity-filter .identity-filter-actions { margin-inline-start: auto; gap: var(--starter-space); }
  .identity-filter .audit-advanced .identity-object { flex-basis: 15rem; }
  .identity-filter { gap: var(--starter-space) var(--starter-space-sm); }
}
.identity-filter .starter-control-label { flex: 1 1 11rem; min-inline-size: 0; }
.identity-filter .starter-native-field { inline-size: 100%; }
.identity-filter .identity-date { flex: 1 1 22rem; }
.identity-filter .identity-instant { flex: 1 1 17rem; container-type: inline-size; }
.identity-instant input { min-inline-size: 0; }
/* Native date segments can be clipped at high text zoom. Echo the complete
   local value without adding it to the accessible name of the editor. */
.identity-instant time { display: none; }
@container (max-width: 18rem) {
  .identity-instant time { display: block; overflow-wrap: anywhere; font-variant-numeric: tabular-nums; }
}
.identity-filter .identity-object { flex-basis: 9rem; }
.identity-filter .identity-person { flex: 1 1 11rem; }
.identity-person-control { display: flex; gap: .25rem; align-items: center; min-inline-size: 0; }
.identity-person-control .el-button { margin: 0; max-inline-size: 100%; }
.identity-person-control .el-button:first-child { min-inline-size: 0; height: auto; white-space: normal; }
.identity-person-control :deep(.el-button > span) { min-inline-size: 0; }
#audit-person-value { display: flex; align-items: center; gap: var(--starter-space-xs); min-inline-size: 0; line-height: 1.4; }
.actor-name { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
#audit-person-value bdi { flex-shrink: 0; }
.audit-applied-id { max-inline-size: 32rem; margin-block-end: var(--starter-space-md); }
.identity-filter :deep(.el-date-editor) { inline-size: 100%; }
.identity-filter-actions { display: flex; gap: .75rem; }
.identity-filter-actions .el-button, .identity-person-filter .el-button { margin: 0; }
.identity-person-filter { margin-block-end: .75rem; padding: .75rem 1rem; border: 1px solid var(--starter-border); border-radius: var(--starter-radius); }
.identity-person-filter summary { min-block-size: 44px; display: flex; align-items: center; cursor: pointer; color: var(--starter-accent); font-weight: 600; }
.identity-cell-title { display: block; line-height: 1.3; }
.identity-cell-line { display: block; overflow-wrap: anywhere; }
.identity-cell-sub { display: block; color: var(--starter-muted); font-size: var(--starter-font-caption); overflow-wrap: anywhere; line-height: 1.3; }
.audit-inspect { border-block-start: 1px solid var(--starter-border); margin-block-start: var(--starter-space-md); }
.audit-inspect summary { cursor: pointer; color: var(--starter-accent); min-block-size: max(44px, var(--starter-control-height)); align-content: center; width: fit-content; }
.identity-audit-fields { display: grid; grid-template-columns: minmax(5rem, 8rem) minmax(0, 1fr); gap: .75rem 1rem; margin: 0; }
.identity-audit-fields dt { color: var(--starter-muted); font-size: .875rem; }
.identity-audit-fields dd { margin: 0; overflow-wrap: anywhere; min-inline-size: 0; }
.identity-audit-fields code { color: var(--starter-muted); font-size: .8125rem; }
pre { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; font-size: .8125rem; background: var(--starter-raised); padding: .5rem .75rem; border-radius: var(--starter-control-radius); }
@media (max-width: 30rem) { .identity-audit-fields { grid-template-columns: 1fr; gap: .125rem; } .identity-audit-fields dd { margin-block-end: .625rem; } }
</style>
