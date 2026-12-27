<template>
  <form ref="form" class="tunnel-editor" @submit.prevent="submit">
    <h2>{{ heading }}</h2>
    <p v-if="error" role="alert">{{ error }}</p>
    <div class="tunnel-field">
      <label :for="`${id}-title`">{{ t('tunnel.site.nameLabel', { kind: label }) }}</label>
      <el-input :id="`${id}-title`" v-model="fields.title" required maxlength="200" autocomplete="off" />
    </div>
    <template v-if="kind === 'applications'">
      <ApplicationSlug v-if="suffix && !row" v-model="fields.slug" :suffix="suffix" />
      <p v-else-if="suffix">{{ t('tunnel.site.entryLabel') }} · <code>{{ row.publicHost }}</code></p>
      <div v-else class="tunnel-field">
        <label :for="`${id}-host`">{{ t('tunnel.site.hostLabel') }}</label>
        <el-input :id="`${id}-host`" v-model="fields.publicHost" required maxlength="259" autocomplete="off" :aria-describedby="`${id}-host-help`" placeholder="edge.example.com" />
        <small :id="`${id}-host-help`">{{ t('tunnel.site.hostHint') }}</small>
      </div>
      <div class="tunnel-field">
        <label :for="`${id}-target`">{{ t('tunnel.site.edgeTarget') }}</label>
        <el-input :id="`${id}-target`" v-model="fields.targetURL" type="url" required maxlength="2048" autocomplete="off" :aria-describedby="`${id}-target-help`" placeholder="https://app.internal:8443" />
        <small :id="`${id}-target-help`">{{ t('tunnel.site.edgeTargetHint') }}</small>
      </div>
    </template>
    <label class="tunnel-checkbox" :for="`${id}-enabled`"><input :id="`${id}-enabled`" v-model="fields.enabled" type="checkbox">{{ t('tunnel.site.enableLabel', { kind: label }) }}</label>
    <p v-if="kind === 'applications' && (fields.enabled || row?.enabled) && (fields.enabled !== row?.enabled || fields.targetURL.trim() !== row?.targetURL)" class="tunnel-help">{{ t('tunnel.setup.targetChanges') }}</p>
    <p v-if="kind === 'agents' && row && fields.enabled !== row.enabled" class="tunnel-help">{{ t(fields.enabled ? 'tunnel.site.enableAgentHint' : 'tunnel.site.disableAgentHint') }}</p>
    <p v-if="kind === 'sites'" class="tunnel-help">{{ t('tunnel.site.disableSiteHint') }}</p>
    <div class="tunnel-actions">
      <el-button native-type="submit" type="primary" :loading="busy" :disabled="!available || busy">{{ t('tunnel.site.saveLabel', { kind: label }) }}</el-button>
      <el-button :disabled="busy" @click="$emit('cancel')">{{ t('tunnel.site.cancel') }}</el-button>
    </div>
  </form>
</template>
<script setup>
import { computed, nextTick, onMounted, reactive, ref, useId, watch } from 'vue'
import ApplicationSlug from './ApplicationSlug.vue'
import { t } from '@/starter/locale'
import { useDirty } from '@/starter/page'
const props = defineProps({ suffix: { type: String, default: '' }, kind: { type: String, required: true }, row: { type: Object, default: null }, available: Boolean, busy: Boolean, error: { type: String, default: '' } })
const emit = defineEmits(['save', 'cancel'])
const id = useId(), form = ref(null)
// Mount occurs only after an explicit editor-open action, not background reload.
onMounted(async () => { await nextTick(); if (props.available && !props.busy) form.value?.querySelector('input')?.focus() })
const fields = reactive({ slug: '', title: '', enabled: true, publicHost: '', targetURL: '' })
const initial = () => ({ slug: '', title: props.row?.title || '', enabled: props.row?.enabled ?? true, publicHost: props.row?.publicHost || '', targetURL: props.row?.targetURL || '' })
watch(() => props.row, () => Object.assign(fields, initial()), { immediate: true })
const label = computed(() => t(({ sites: 'tunnel.site.site', agents: 'tunnel.setup.device', applications: 'tunnel.setup.app' })[props.kind]))
const heading = computed(() => t(props.row ? 'tunnel.site.edit' : 'tunnel.site.new', { kind: label.value }))
useDirty(() => JSON.stringify(fields) !== JSON.stringify(initial()))
function submit() {
  if (!props.available || props.busy) return
  const value = { title: fields.title.trim(), enabled: fields.enabled }
  if (!value.title || [...value.title].length > 200) return
  if (props.kind === 'applications') {
    value.targetURL = fields.targetURL.trim()
    if (!props.suffix) value.publicHost = fields.publicHost.trim()
    else if (!props.row) value.slug = fields.slug.trim()
  }
  emit('save', value)
}
</script>
