<template>
  <form ref="form" class="tunnel-editor" @submit.prevent="submit">
    <h2>{{ heading }}</h2>
    <p v-if="error" role="alert">{{ error }}</p>
    <div class="tunnel-field">
      <label :for="`${id}-title`">{{ label }}名称</label>
      <el-input :id="`${id}-title`" v-model="fields.title" required maxlength="200" autocomplete="off" />
    </div>
    <template v-if="kind === 'applications'">
      <ApplicationSlug v-if="suffix && !row" v-model="fields.slug" :suffix="suffix" />
      <p v-else-if="suffix">公网入口：<code>{{ row.publicHost }}</code></p>
      <div v-else class="tunnel-field">
        <label :for="`${id}-host`">公网应用 Host</label>
        <el-input :id="`${id}-host`" v-model="fields.publicHost" required maxlength="259" autocomplete="off" :aria-describedby="`${id}-host-help`" placeholder="edge.example.com" />
        <small :id="`${id}-host-help`">只填受审入口目录中的主机名及可选端口，不含协议或路径。每个应用使用独立主机名。</small>
      </div>
      <div class="tunnel-field">
        <label :for="`${id}-target`">边缘内网目标</label>
        <el-input :id="`${id}-target`" v-model="fields.targetURL" type="url" required maxlength="2048" autocomplete="off" :aria-describedby="`${id}-target-help`" placeholder="https://app.internal:8443" />
        <small :id="`${id}-target-help`">仅 HTTP/HTTPS origin，不含尾部斜杠、路径、查询或片段；由 Agent 本地 host、CIDR、端口上限再次校验。HTTPS 验证目标证书。</small>
      </div>
    </template>
    <label class="tunnel-checkbox" :for="`${id}-enabled`"><input :id="`${id}-enabled`" v-model="fields.enabled" type="checkbox">启用{{ label }}</label>
    <p v-if="kind === 'applications' && (fields.enabled || row?.enabled) && (fields.enabled !== row?.enabled || fields.targetURL.trim() !== row?.targetURL)" class="tunnel-help">{{ t('tunnel.setup.targetChanges') }}</p>
    <p v-if="kind === 'sites'" class="tunnel-help">停用会拒绝新连接并结束相关访问，保留站点与设备数据。</p>
    <div class="tunnel-actions">
      <el-button native-type="submit" type="primary" :loading="busy" :disabled="!available || busy">保存{{ label }}</el-button>
      <el-button :disabled="busy" @click="$emit('cancel')">取消</el-button>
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
const label = computed(() => ({ sites: '站点', agents: '设备', applications: '应用' })[props.kind])
const heading = computed(() => `${props.row ? '编辑' : '新建'}${label.value}`)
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
