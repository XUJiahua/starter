<template>
  <div class="identity-password-wrap">
    <div class="identity-password">
      <input :id="id" class="starter-native-field" :value="modelValue" :type="shown ? 'text' : 'password'" :autocomplete="autocomplete" :required="required" :aria-label="label" :aria-describedby="rules ? hintId : undefined" maxlength="72" @input="$emit('update:modelValue', $event.target.value)">
      <button type="button" class="el-button" :aria-pressed="shown" :aria-label="t(shown ? 'identity.password.hideLabel' : 'identity.password.showLabel', { label })" @click="shown = !shown">{{ t(shown ? 'identity.password.hide' : 'identity.password.show') }}</button>
    </div>
    <template v-if="rules">
      <p :id="hintId" class="identity-password-hint" :data-ok="hint.ok">{{ t(hint.key, hint.params) }}</p>
      <!-- Announced politely and debounced so typing does not read out every keystroke. -->
      <p class="identity-password-live" role="status" aria-live="polite">{{ announced }}</p>
    </template>
  </div>
</template>
<script setup>
import { ref, useId, computed, watch, onUnmounted } from 'vue'
import { t } from '@/starter/locale'
import { passwordHint } from '@/starter/identity'
const props = defineProps({ modelValue: { type: String, default: '' }, label: { type: String, default: '' }, required: Boolean, rules: Boolean, autocomplete: { type: String, default: 'new-password' } })
defineEmits(['update:modelValue'])
const shown = ref(false), id = useId(), hintId = useId(), announced = ref('')
const hint = computed(() => passwordHint(props.modelValue))
let timer
watch(() => `${hint.value.key}:${hint.value.params.n ?? ''}`, () => { clearTimeout(timer); timer = setTimeout(() => { announced.value = props.modelValue ? t(hint.value.key, hint.value.params) : '' }, 600) })
onUnmounted(() => clearTimeout(timer))
</script>
<style scoped>
.identity-password-wrap { display: grid; gap: .35rem; min-inline-size: 0; inline-size: 100%; }
.identity-password { display: flex; align-items: center; gap: .5rem; min-inline-size: 0; inline-size: 100%; }
.identity-password input { flex: 1; min-inline-size: 0; inline-size: 100%; }
.identity-password-hint { margin: 0; color: var(--starter-muted); font-size: .875rem; line-height: 1.5; }
.identity-password-hint[data-ok="true"] { color: var(--starter-success); }
.identity-password-live { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); }
</style>
