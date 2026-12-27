<template>
  <dialog ref="dialog" class="tunnel-material tunnel-page" :aria-labelledby="`${id}-title`" @cancel="clear" @close="closed">
    <h2 tabindex="-1" autofocus :id="`${id}-title`">{{ t('tunnel.enroll.title') }}</h2>
    <template v-if="material">
      <p class="tunnel-help">{{ material.agentId }} · {{ t('tunnel.enroll.generation', { generation: material.generation }) }}</p>
      <div class="tunnel-field">
        <label :for="`${id}-mode`">{{ t('tunnel.enroll.mode') }}</label>
        <select :id="`${id}-mode`" v-model="mode" @change="commandMessage = ''">
          <option value="service">{{ t('tunnel.enroll.service') }} (systemd)</option>
          <option value="foreground">{{ t('tunnel.enroll.foreground') }}</option>
        </select>
      </div>
      <div class="tunnel-field">
        <label :for="`${id}-command`">{{ t('tunnel.enroll.command') }}</label>
        <textarea :id="`${id}-command`" ref="commandInput" :value="command" rows="7" readonly spellcheck="false" />
        <el-button native-type="button" type="primary" @click="copyCommand">{{ t('tunnel.enroll.copyCommand') }}</el-button>
        <p ref="commandResult" role="status">{{ commandMessage && t(commandMessage) }}</p>
      </div>
    </template>
    <div v-show="material" class="tunnel-field">
      <label :for="`${id}-code`">{{ t('tunnel.enroll.code') }}</label>
      <p :id="`${id}-instructions`">{{ t('tunnel.enroll.paste') }}</p>
      <input :id="`${id}-code`" :key="displayGeneration" ref="tokenInput" :value="code" :type="manual ? 'text' : 'password'"
        :aria-describedby="`${id}-instructions ${id}-expiry`" readonly autocomplete="off" spellcheck="false" />
      <p :id="`${id}-expiry`" class="tunnel-help">{{ expiry }}</p>
      <div class="tunnel-actions">
        <el-button native-type="button" :aria-disabled="checking" @click="checkCode(true)">{{ t('tunnel.enroll.copy') }}</el-button>
        <el-button native-type="button" :aria-disabled="checking" @click="checkCode(false)">{{ t('tunnel.enroll.check') }}</el-button>
      </div>
    </div>
    <p ref="codeResult" role="status">{{ message && t(message) }}</p>
    <div class="tunnel-actions close-actions">
      <el-button ref="closeButton" native-type="button" @click="close">{{ t('tunnel.enroll.close') }}</el-button>
    </div>
  </dialog>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, useId, watch } from 'vue'
import { registrationStatus } from '@/api/starter/tunnel'
import { locale, t } from '@/starter/locale'
import { usePageContext } from '@/starter/page'
import { useModalPause } from '@/starter/presentation'
import { epochs } from '@/starter/session'
import { enrollmentCode, registerAgentCommand, registrationBlock } from '@/starter/tunnel-install'

const emit = defineEmits(['cleared', 'checked'])
const id = useId()
const dialog = ref(null), tokenInput = ref(null), commandInput = ref(null)
const material = shallowRef(null), mode = ref('service'), message = ref('')
const commandMessage = ref(''), commandResult = ref(null), codeResult = ref(null), closeButton = ref(null)
const code = ref(''), manual = ref(false), displayGeneration = ref(0)
const { tenant, available, capabilities } = usePageContext()
const open = ref(false), checking = ref(false)
const command = computed(() => material.value ? registerAgentCommand(material.value, mode.value === 'service') : '')
const expiry = computed(() => {
  if (!material.value) return ''
  const time = new Date(material.value.expiresAt).toLocaleTimeString(locale.value)
  return t('tunnel.enroll.expires', { time })
})
let expiryTimer, request
useModalPause(open)

watch([commandMessage, message], ([commandText, codeText], [oldCommand]) => {
  const result = commandText && commandText !== oldCommand ? commandResult : codeText ? codeResult : null
  if (open.value) result?.value?.scrollIntoView({ block: 'nearest' })
}, { flush: 'post' })

function erase() {
  clearTimeout(expiryTimer)
  request?.abort()
  request = undefined
  checking.value = false
  material.value = null
  commandMessage.value = ''
  code.value = ''
  manual.value = false
  // Vue patches asynchronously. Erase the actual field before hiding or replacing it.
  const input = tokenInput.value
  if (input) {
    input.value = ''
    input.defaultValue = ''
    input.removeAttribute('value')
  }
}

function clear() {
  const wasOpen = open.value
  erase()
  message.value = ''
  open.value = false
  if (wasOpen) emit('cleared')
}

function close() {
  clear()
  dialog.value?.close()
}

function closed() {
  if (!dialog.value?.open) clear()
  if (dialog.value) dialog.value.returnValue = ''
}

watch([tenant, available, capabilities, () => epochs.sessionEpoch, () => epochs.viewEpoch], close, { flush: 'sync' })
onBeforeUnmount(close)

function finish(reason) {
  erase()
  message.value = reason
  nextTick(() => {
    if (open.value && !material.value) closeButton.value?.$el?.focus()
  })
}

function show(value, invoker) {
  erase()
  displayGeneration.value++
  message.value = ''
  mode.value = 'service'
  const lifetime = Date.parse(value.expiresAt) - Date.now()
  const encoded = enrollmentCode(value)
  if (!encoded || value.tenantId !== tenant.value) {
    message.value = 'tunnel.enroll.invalid'
  } else if (lifetime <= 0) {
    message.value = 'tunnel.enroll.expired'
  } else {
    const { agentId, controlOrigin, expiresAt, generation } = value
    material.value = { agentId, controlOrigin, expiresAt, generation }
    code.value = encoded
    expiryTimer = setTimeout(() => finish('tunnel.enroll.expired'), Math.min(lifetime, 120000))
  }
  if (invoker?.isConnected) invoker.focus()
  dialog.value.showModal()
  open.value = true
}

async function copyCommand() {
  const owner = material.value, current = command.value
  if (!current) return
  commandMessage.value = ''
  message.value = ''
  try {
    await navigator.clipboard.writeText(current)
    if (material.value === owner && command.value === current) commandMessage.value = 'tunnel.enroll.copiedCommand'
  } catch {
    if (material.value !== owner || command.value !== current) return
    commandInput.value?.focus()
    commandInput.value?.select()
    commandMessage.value = 'tunnel.enroll.manual'
  }
}

async function checkCode(copy) {
  const current = material.value
  if (!current || checking.value) return
  checking.value = true
  commandMessage.value = ''
  manual.value = false
  message.value = ''
  request = new AbortController()
  try {
    const { data } = await registrationStatus(tenant.value, current.agentId, request.signal)
    if (material.value !== current) return
    emit('checked', data, current.agentId)
    if (data.agentEnabled !== true || data.siteEnabled !== true) {
      return finish(registrationBlock({ record: data }) || 'tunnel.enroll.invalid')
    }
    if (data.generation !== current.generation || data.controlOrigin !== current.controlOrigin) return finish('tunnel.enroll.stale')
    if (data.state === 'registered') return finish('tunnel.enroll.registered')
    if (data.state === 'expired' || Date.parse(current.expiresAt) <= Date.now()) return finish('tunnel.enroll.expired')
    if (data.state !== 'issued') return finish('tunnel.enroll.stale')
    if (!copy) {
      message.value = 'tunnel.enroll.checked'
      return
    }
    try {
      await navigator.clipboard.writeText(code.value)
      if (material.value === current) message.value = 'tunnel.enroll.copied'
    } catch {
      if (material.value !== current) return
      manual.value = true
      await nextTick()
      if (material.value !== current) return
      tokenInput.value.focus()
      tokenInput.value.select()
      message.value = 'tunnel.enroll.manual'
    }
  } catch (err) {
    if (material.value !== current) return
    if ([401, 403, 404].includes(err.response?.status)) return finish('tunnel.enroll.stale')
    message.value = 'tunnel.enroll.failed'
  } finally {
    if (material.value === current) checking.value = false
  }
}
defineExpose({ show, close })
</script>

<style scoped>
.tunnel-material {
  color: var(--starter-text);
  background: var(--starter-surface, var(--el-bg-color));
  inline-size: min(38rem, calc(100vw - 2rem));
  max-block-size: calc(100dvh - 2rem);
  padding: calc(var(--starter-space, .5rem) * 3);
  border: 1px solid var(--starter-border, var(--el-border-color));
  border-radius: var(--starter-radius, .75rem);
  overflow: auto;
  overscroll-behavior: contain;
}
.tunnel-material::backdrop { background: color-mix(in srgb, var(--starter-text) 32%, transparent); }
.tunnel-field, .close-actions { margin-block-start: calc(var(--starter-space) * 2); }
.tunnel-field p { margin: 0; line-height: 1.55; }
.tunnel-field > button { justify-self: start; }
.tunnel-field :is(textarea, input, select) {
  box-sizing: border-box;
  inline-size: 100%;
  min-inline-size: 0;
  padding: var(--starter-space);
  border: 1px solid var(--starter-input-border);
  border-radius: var(--starter-radius);
  background: var(--starter-raised);
  color: inherit;
}
.tunnel-field textarea { field-sizing: content; min-block-size: 3lh; resize: vertical; line-height: 1.5; overflow-wrap: anywhere; }
.tunnel-field select, .tunnel-field input { font: inherit; }
.tunnel-actions [aria-disabled="true"] { cursor: progress; }
.close-actions { justify-content: end; }
</style>
