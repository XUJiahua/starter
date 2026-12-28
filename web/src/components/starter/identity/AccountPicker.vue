<template>
  <section class="identity-account-picker" :aria-label="t('identity.picker.label')">
    <div class="identity-search-fields" @keydown.enter.stop.prevent="search(0)">
      <label class="starter-control-label">
        {{ t('identity.picker.query') }}
        <input v-model="query" class="starter-native-field" minlength="2" maxlength="100" :placeholder="t('identity.picker.placeholder')" :disabled="disabled" required @input="clearResults">
      </label>
      <el-button :disabled="disabled" :loading="busy" @click="search(0)">{{ t('identity.picker.search') }}</el-button>
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
    <p v-if="searched && !rows.length">{{ t('identity.picker.empty') }}</p>
    <ul>
      <li v-for="row in rows" :key="row.accountId || row.id">
        <label>
          <input
            type="radio" :name="group" :value="row.accountId || row.id"
            :checked="modelValue?.id === (row.accountId || row.id)" :disabled="disabled || row.inTenant || row.enabled === false"
            :aria-label="accountLabel(row, accountIds) + (row.inTenant ? ' · ' + t('identity.picker.inTenant') : '')"
            @change="pick(row)"
          >
          <span>{{ accountLabel(row) }} <span v-if="row.inTenant">{{ t('identity.picker.inTenant') }}</span></span>
        </label>
        <AccountReference :value="row.accountId || row.id" :peers="accountIds" />
      </li>
    </ul>
    <div v-if="searched && (offset || rows.length === 25)">
      <el-button :disabled="disabled || busy || !offset" @click="search(offset - 25)">{{ t('common.previous') }}</el-button>
      <el-button :disabled="disabled || busy || rows.length < 25" @click="search(offset + 25)">{{ t('common.next') }}</el-button>
    </div>
    <div v-if="modelValue" class="selection">
      <strong>{{ t('identity.picker.selected') }}{{ accountLabel(modelValue) }}</strong>
      <AccountReference :value="modelValue.id" :peers="accountIds" />
    </div>
  </section>
</template>

<script setup>
import { computed, ref, useId } from 'vue'
import { t } from '@/starter/locale'
import { accountLabel, identityAPI, tenantURL, useIdentityTask } from '@/starter/identity'
import { shortReference } from '@/starter/identifiers'
import AccountReference from './AccountReference.vue'

const props = defineProps({ modelValue: { type: Object, default: null }, platform: Boolean, disabled: Boolean })
const emit = defineEmits(['update:modelValue'])
const group = useId()
const query = ref(''), rows = ref([]), searched = ref(false), offset = ref(0)
const { run, error, busy } = useIdentityTask()
const accountIds = computed(() => [...rows.value.map(row => row.accountId || row.id), props.modelValue?.id])
defineExpose({ selectedLabel: computed(() => props.modelValue && accountLabel(props.modelValue, accountIds.value)) })
function clearResults() {
  rows.value = []
  searched.value = false
  offset.value = 0
}
function pick(row) {
  const id = row.accountId || row.id
  emit('update:modelValue', {
    id, shortId: shortReference(id, accountIds.value), displayName: row.displayName, username: row.username,
    email: row.email, emailUnverified: row.emailUnverified
  })
}
const search = value => run(async () => {
  const q = query.value
  if ([...q].length < 2 || [...q].length > 100) { error.value = t('identity.error.search_length'); return }
  const path = props.platform ? '/platform/accounts' : tenantURL('/account-search')
  const result = await identityAPI(`${path}?q=${encodeURIComponent(q)}&limit=25&offset=${value}`)
  if (query.value !== q) return
  rows.value = result.data
  searched.value = true
  offset.value = value
})
</script>

<style scoped>
.identity-search-fields { display: flex; flex-wrap: wrap; align-items: end; gap: .75rem; }
ul { list-style: none; padding: 0; }
li { padding-block: var(--starter-space-xs); border-block-end: 1px solid var(--starter-border); }
li, .selection { display: flex; flex-wrap: wrap; gap: 0 var(--starter-space-sm); align-items: center; overflow-wrap: anywhere; }
li label, .selection strong { flex: 1 1 15rem; }
li label { display: flex; gap: .5rem; align-items: center; cursor: pointer; min-block-size: max(44px, var(--starter-control-height)); }
li input { flex-shrink: 0; }
</style>
