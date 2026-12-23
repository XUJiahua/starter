<template><el-dialog :model-value="modelValue" :title="t('identity.createAccount.title')" width="min(35rem, calc(100vw - 1rem))" class="starter-application" :close-on-click-modal="false" @close="close"><template v-if="password"><p>{{ t('identity.createAccount.done') }}</p><OncePassword :password="password" /><div class="identity-actions"><el-button @click="close">{{ t('identity.once.saved') }}</el-button></div></template><form v-else @submit.prevent="submit"><label class="starter-control-label">{{ t('identity.createAccount.username') }}<input v-model="form.username" class="starter-native-field" required pattern="[a-z0-9][a-z0-9._\-]{4,63}" autocomplete="off" aria-describedby="identity-username-hint"></label><p id="identity-username-hint" class="identity-hint">{{ t('identity.createAccount.usernameHint') }}</p><label class="starter-control-label">{{ t('identity.common.displayName') }}<input v-model="form.displayName" class="starter-native-field" maxlength="100"></label><label class="starter-control-label">{{ t('identity.createAccount.emailOptional') }}<input v-model="form.email" class="starter-native-field" type="email" maxlength="320"></label><p class="identity-hint">{{ t('identity.createAccount.passwordHint') }}</p><label class="starter-control-label">{{ t('identity.common.createReason') }}<input v-model="form.reason" class="starter-native-field" required maxlength="500"></label><p v-if="error" role="alert">{{ error }}</p><div class="identity-actions"><el-button :disabled="busy" @click="close">{{ t('common.cancel') }}</el-button><el-button type="primary" native-type="submit" :loading="busy">{{ t('identity.createAccount.submit') }}</el-button></div></form></el-dialog></template>
<script setup>
import { reactive, ref, watch, onUnmounted } from 'vue'
import { t } from '@/starter/locale'
import { identityAPI, useIdentityTask } from '@/starter/identity'
import { useModalPause } from '@/starter/presentation'
import OncePassword from './OncePassword.vue'
const props = defineProps({ modelValue: Boolean, endpoint: { type: String, default: '/platform/accounts' } })
const emit = defineEmits(['update:modelValue', 'created'])
const form = reactive({ username: '', displayName: '', email: '', reason: '' }), password = ref('')
const { error, busy, run } = useIdentityTask()
useModalPause(() => props.modelValue)
function clear() { password.value = ''; Object.assign(form, { username: '', displayName: '', email: '', reason: '' }); error.value = '' }
function close() { if (busy.value) return; clear(); emit('update:modelValue', false) }
function submit() { return run(async () => { const { temporaryPassword, ...account } = (await identityAPI(props.endpoint, 'post', { ...form })).data; password.value = temporaryPassword; emit('created', account) }) }
watch(() => props.modelValue, value => { if (!value) clear() })
onUnmounted(clear)
</script>
<style scoped>.identity-required { color: var(--starter-danger); }form { display: grid; gap: 1rem; }.identity-hint { margin: -.5rem 0 0; color: var(--starter-muted); font-size: .875rem; }.identity-actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: .75rem; margin-block-start: 1rem; }.identity-actions .el-button { margin: 0; }</style>
