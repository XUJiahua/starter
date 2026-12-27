<template><section class="identity-matrix"><h2>{{ t('identity.matrix.business') }}</h2><p>{{ t('identity.matrix.businessHint') }}</p><p v-if="globalLimit">{{ t('identity.matrix.globalLimit', { range: rangeName(globalLimit) }) }}</p><div class="identity-matrix-scroll"><table><thead><tr><th scope="col">{{ t('identity.matrix.module') }}</th><th v-for="action in actions" :key="action.key" scope="col">{{ action.label }}</th></tr></thead><tbody><tr v-for="module in business" :key="module.id"><th scope="row">{{ moduleName(module.id) }}<small v-if="!globalLimit">{{ t('identity.matrix.limit', { range: rangeName(rowLimit(module)) }) }}</small></th><td v-for="action in actions" :key="action.key"><template v-if="permission(module, action.key)"><label><span class="identity-mobile-label" aria-hidden="true">{{ action.label }}</span><select class="starter-native-field" :aria-label="`${moduleName(module.id)} · ${action.label}`" :value="modelValue[`${module.id}.${action.key}`] || 'none'" :disabled="readonly" @change="set(`${module.id}.${action.key}`, $event.target.value)"><option v-for="range in ranges" :key="range" :value="range" :disabled="blocked(permission(module, action.key), range)" :title="why(permission(module, action.key), range)">{{ rangeName(range) }}{{ blocked(permission(module, action.key), range) ? t('identity.matrix.notGrantable') : '' }}</option></select></label><small>{{ module.id }}.{{ action.key }}</small><small v-if="(ceilings[`${module.id}.${action.key}`] || 'none') !== (globalLimit || rowLimit(module))">{{ t('identity.matrix.limit', { range: rangeName(ceilings[`${module.id}.${action.key}`] || 'none') }) }}</small></template></td></tr></tbody></table></div><template v-if="commands.length"><h2>{{ t('identity.matrix.commands') }}</h2><p>{{ t('identity.matrix.commandsHint') }}</p><div class="identity-management-grid"><label v-for="item in commands" :key="item.key" class="starter-control-label"><span>{{ item.key }}</span><select class="starter-native-field" :aria-label="item.key" :value="modelValue[item.key] || 'none'" :disabled="readonly" @change="set(item.key, $event.target.value)"><option v-for="range in ranges" :key="range" :value="range" :disabled="blocked(item, range)" :title="why(item, range)">{{ rangeName(range) }}{{ blocked(item, range) ? t('identity.matrix.notGrantable') : '' }}</option></select><small>{{ t('identity.matrix.limit', { range: rangeName(ceilings[item.key] || 'none') }) }}</small></label></div></template><h2>{{ t('identity.matrix.management') }}</h2><p>{{ t('identity.matrix.managementHint') }}</p><div class="identity-management-grid"><label v-for="item in management" :key="item.key" class="starter-control-label"><span>{{ managementName(item.key) }}</span><small>{{ item.key }}</small><select class="starter-native-field" :value="modelValue[item.key] || 'none'" :aria-label="managementName(item.key)" :disabled="readonly" @change="set(item.key, $event.target.value)"><option value="none">{{ t('identity.matrix.none') }}</option><option value="tenant" :disabled="blocked(item, 'tenant')" :title="why(item, 'tenant')">{{ t('identity.matrix.tenantAll') }}{{ blocked(item, 'tenant') ? t('identity.matrix.notGrantable') : '' }}</option></select><small v-if="blocked(item, 'tenant')">{{ t('identity.matrix.cannotGrant') }}</small></label></div><p v-if="readonly">{{ readonlyReason || t('identity.matrix.readonly') }}</p></section></template>
<script setup>
import { computed } from 'vue'
import { t } from '@/starter/locale'
const props = defineProps({ modelValue: { type: Object, required: true }, catalog: { type: Object, required: true }, ceilings: { type: Object, required: true }, readonly: Boolean, readonlyReason: { type: String, default: '' } })
const emit = defineEmits(['update:modelValue'])
const actionKeys = ['read', 'create', 'update', 'delete'], ranges = ['none', 'own', 'tenant']
const actions = computed(() => actionKeys.map(key => ({ key, label: t(`identity.matrix.action.${key}`) })))
const moduleName = id => moduleNames.value[id] || id
const moduleNames = computed(() => ({ projects: t('identity.matrix.module.projects'), workorders: t('identity.matrix.module.workorders'), customers: t('identity.matrix.module.customers'), attachments: t('identity.matrix.module.attachments') }))
const managementKeys = ['tenant.read', 'tenant.update', 'members.read', 'members.manage', 'accounts.search', 'accounts.create', 'roles.read', 'roles.manage', 'assignments.read', 'assignments.manage', 'audit.read']
const managementName = key => managementKeys.includes(key) ? t(`identity.matrix.mgmt.${key}`) : key
const business = computed(() => props.catalog.modules.filter(module => module.permissions.some(permission => permission.mode !== 'manage') && module.id !== 'platform'))
const commands = computed(() => business.value.flatMap(module => module.permissions).filter(item => !actionKeys.some(action => item.key.endsWith('.' + action))))
const management = computed(() => props.catalog.modules.flatMap(module => module.permissions).filter(permission => permission.mode === 'manage' && !permission.key.startsWith('platform.')))
const rank = range => ({ none: 0, own: 1, tenant: 2 })[range] || 0
const rangeName = range => t(`identity.matrix.range.${range}`)
const permission = (module, action) => module.permissions.find(permission => permission.key === `${module.id}.${action}`)
function blocked(item, range) { return range !== 'none' && (!item.ranges.includes(range) || rank(range) > rank(props.ceilings[item.key])) }
function why(item, range) { return !item.ranges.includes(range) ? t('identity.matrix.unsupportedRange') : rank(range) > rank(props.ceilings[item.key]) ? t('identity.matrix.aboveCeiling', { range: rangeName(props.ceilings[item.key] || 'none') }) : '' }
function rowLimit(module) { const counts = new Map(); for (const item of module.permissions) { const limit = props.ceilings[item.key] || 'none'; counts.set(limit, (counts.get(limit) || 0) + 1) } return [...counts].sort((a, b) => b[1] - a[1])[0]?.[0] || 'none' }
const globalLimit = computed(() => { const rows = business.value.map(rowLimit); return rows.length && rows.every(limit => limit === rows[0]) ? rows[0] : '' })
function set(key, value) { const next = { ...props.modelValue }; if (value === 'none') delete next[key]; else next[key] = value; emit('update:modelValue', next) }
</script>
<style scoped>
.identity-matrix { min-inline-size: 0; container-type: inline-size; }
.identity-matrix h2 { font-size: var(--starter-font-section); margin-block: var(--starter-space-xl) var(--starter-space); }
.identity-matrix p { margin-block: var(--starter-space) var(--starter-space-md); color: var(--starter-muted); }
.identity-matrix-scroll { border: 1px solid var(--starter-border); border-radius: var(--starter-radius); }
table { border-collapse: collapse; inline-size: 100%; table-layout: fixed; }
th, td { text-align: start; padding: var(--starter-space-sm); vertical-align: top; overflow-wrap: anywhere; }
th { font-weight: 600; }
thead th { background: var(--starter-raised); font-size: var(--starter-font-small); color: var(--starter-muted); }
tbody :is(th, td) { border-block-start: 1px solid var(--starter-border); }
small { display: block; font-weight: normal; color: var(--starter-muted); margin-block-start: .35rem; overflow-wrap: anywhere; }
.identity-management-grid { min-inline-size: 0; display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 13rem), 1fr)); gap: var(--starter-space-md); }
.identity-management-grid > label { align-content: start; padding: var(--starter-space-sm); background: var(--starter-raised); border-radius: var(--starter-radius); overflow-wrap: anywhere; }
.identity-management-grid span { color: var(--starter-text); font-weight: 600; }
.identity-mobile-label { display: none; }
.identity-matrix select.starter-native-field { inline-size: 100%; min-inline-size: 0; }
@container (max-width: 52rem) {
  .identity-matrix-scroll { border: 0; }
  thead { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); }
  table, tbody { display: block; }
  tbody tr {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 13rem), 1fr));
    gap: var(--starter-space-md);
    padding: var(--starter-card-gap);
    border: 1px solid var(--starter-border);
    border-radius: var(--starter-radius);
  }
  tbody tr + tr { margin-block-start: var(--starter-space-sm); }
  tbody :is(th, td) { padding: 0; border: 0; min-inline-size: 0; }
  th { grid-column: 1 / -1; }
  td:empty { display: none; }
  .identity-mobile-label { display: block; font-size: var(--starter-font-small); margin-block-end: var(--starter-space-xs); }
}
</style>
