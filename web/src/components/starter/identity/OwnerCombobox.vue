<!-- Type-ahead account search for choosing one account (the first tenant owner). Searches the
     platform account directory after two characters; the server stays authoritative. -->
<template>
  <div class="identity-combobox">
    <div v-if="modelValue" class="identity-combobox-chip">
      <span class="identity-combobox-name">{{ accountLabel(modelValue) }}</span>
      <AccountReference :value="modelValue.id" :peers="selectedPeers" />
      <el-button @click="change">{{ t('identity.combobox.change') }}</el-button>
    </div>
    <template v-else>
      <label class="starter-control-label" :for="inputId"><span>{{ t('identity.combobox.label') }}<span class="identity-required" aria-hidden="true"> *</span><span class="identity-sr"> {{ t('identity.common.required') }}</span></span></label>
      <input :id="inputId" ref="input" v-model="query" class="starter-native-field" role="combobox" autocomplete="off" maxlength="100" aria-autocomplete="list" :aria-expanded="open" :aria-controls="listId" :aria-activedescendant="active >= 0 ? `${listId}-${active}` : undefined" :aria-invalid="invalid || undefined" :aria-describedby="describedby" :placeholder="t('identity.combobox.placeholder')" @input="onInput" @keydown="onKey" @blur="onBlur">
      <ul v-show="open && rows.length" :id="listId" class="identity-combobox-list" role="listbox" :aria-label="t('identity.combobox.results')">
        <li v-for="(row, index) in rows" :id="`${listId}-${index}`" :key="row.accountId || row.id" role="option" :aria-selected="index === active" :aria-disabled="disabled(row) || undefined" :class="{ active: index === active, off: disabled(row) }" @mousedown.prevent="pick(row)">
          <span>{{ accountLabel(row, accountIds) }}</span><em v-if="disabled(row)">{{ t('identity.combobox.disabled') }}</em>
        </li>
      </ul>
      <p class="identity-sr" role="status" aria-live="polite">{{ status }}</p>
      <p v-if="short" class="identity-hint">{{ t('identity.combobox.minChars') }}</p>
      <p v-else-if="searched && !rows.length && !pending" class="identity-hint">{{ t('identity.combobox.empty') }}</p>
      <p v-if="error" role="alert" class="identity-error">{{ error }}</p>
    </template>
  </div>
</template>
<script setup>
import { ref, computed, nextTick, onUnmounted, useId } from 'vue'
import { t } from '@/starter/locale'
import { accountLabel, identityAPI, identityErrorText } from '@/starter/identity'
import AccountReference from './AccountReference.vue'
defineProps({ modelValue: { type: Object, default: null }, invalid: Boolean, describedby: { type: String, default: undefined } })
const emit = defineEmits(['update:modelValue'])
const query = ref(''), rows = ref([]), open = ref(false), active = ref(-1), searched = ref(false), pending = ref(false), error = ref(''), input = ref(null), inputId = useId(), listId = useId()
const short = computed(() => query.value !== '' && [...query.value.trim()].length < 2)
const status = computed(() => open.value ? t('identity.combobox.count', { n: rows.value.length }) : '')
const disabled = row => row.enabled === false
const accountIds = computed(() => rows.value.map(row => row.accountId || row.id))
const selectedPeers = ref([])
let timer, seq = 0
function onInput() {
  clearTimeout(timer); const q = query.value.trim(), mine = ++seq
  // Invalidate even during debounce. Neither click nor ArrowDown + Enter
  // may select a result belonging to the previous search.
  rows.value = []; open.value = false
  active.value = -1; error.value = ''
  if ([...q].length < 2 || [...q].length > 100) { searched.value = false; pending.value = false; return }
  pending.value = true
  timer = setTimeout(async () => {
    try {
      const result = await identityAPI(`/platform/accounts?q=${encodeURIComponent(q)}&limit=8&offset=0`)
      if (mine !== seq) return
      rows.value = result.data
      searched.value = true
      open.value = !!rows.value.length && document.activeElement === input.value
    }
    catch (err) { if (mine === seq) { rows.value = []; error.value = identityErrorText(err) } }
    finally { if (mine === seq) pending.value = false }
  }, 250)
}
function pick(row) {
  if (pending.value || !rows.value.includes(row) || disabled(row)) return
  selectedPeers.value = accountIds.value
  emit('update:modelValue', { id: row.accountId || row.id, username: row.username, displayName: row.displayName, email: row.email, emailUnverified: row.emailUnverified })
  open.value = false; rows.value = []; query.value = ''
}
function move(delta) {
  if (!rows.value.length) return
  open.value = true
  active.value = (active.value + delta + rows.value.length) % rows.value.length
  nextTick(() => {
    if (open.value) document.getElementById(`${listId}-${active.value}`)?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  })
}
function onKey(event) {
  if (event.key === 'ArrowDown') { event.preventDefault(); move(1) }
  else if (event.key === 'ArrowUp') { event.preventDefault(); move(-1) }
  else if (event.key === 'Enter') { event.preventDefault(); if (open.value && active.value >= 0) pick(rows.value[active.value]) }
  else if (event.key === 'Escape' && open.value) { event.stopPropagation(); open.value = false }
}
const onBlur = () => { open.value = false; active.value = -1 }
function change() { emit('update:modelValue', null); setTimeout(() => input.value?.focus(), 0) }
defineExpose({ focus: () => input.value?.focus() })
onUnmounted(() => { clearTimeout(timer); seq++ })
</script>
<style scoped>
.identity-combobox { position: relative; display: grid; gap: .35rem; min-inline-size: 0; }
.identity-combobox-chip { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem .75rem; padding: .5rem .75rem; border: 1px solid var(--starter-border); border-radius: var(--starter-control-radius); background: var(--starter-raised); }
.identity-combobox-chip .el-button { margin: 0; }
.identity-combobox-name { flex: 1 1 12rem; overflow-wrap: anywhere; }
.identity-combobox-list { position: absolute; inset-inline: 0; inset-block-start: 100%; z-index: 5; margin: .25rem 0 0; padding: .25rem; list-style: none; max-block-size: 16rem; overflow: auto; background: var(--starter-surface); border: 1px solid var(--starter-border); border-radius: var(--starter-control-radius); box-shadow: 0 8px 24px rgb(0 0 0 / 14%); }
.identity-combobox-list li { display: flex; flex-wrap: wrap; gap: .25rem .75rem; align-items: baseline; padding: .5rem .75rem; min-block-size: 44px; border-radius: .25rem; cursor: pointer; overflow-wrap: anywhere; }
.identity-combobox-list li span { color: var(--starter-muted); font-size: .875rem; }
.identity-combobox-list li.active, .identity-combobox-list li:hover { background: var(--starter-raised); outline: 1px solid var(--starter-accent); }
.identity-combobox-list li.off { opacity: .6; cursor: not-allowed; }
.identity-combobox-list em { font-style: normal; font-size: .8125rem; color: var(--starter-warning); }
.identity-required, .identity-error { color: var(--starter-danger); }
.identity-error { margin: 0; }
.identity-hint { margin: 0; color: var(--starter-muted); font-size: .875rem; }
.identity-sr { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); }
</style>
