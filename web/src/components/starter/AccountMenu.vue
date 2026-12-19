<template>
  <div ref="root" class="starter-account" @focusout="onFocusout">
    <button ref="trigger" type="button" class="account-trigger" :aria-label="t('shell.accountMenu', { name })" :aria-controls="id" :aria-expanded="opened" :popovertarget="nativePopover ? id : undefined" :style="{ anchorName: anchor }" @focus="dismissActionHints" @click="toggleFallback"><el-icon aria-hidden="true"><User /></el-icon></button>
    <div ref="panel" :id="id" class="account-panel" :popover="nativePopover ? 'auto' : undefined" :hidden="!nativePopover && !opened" :style="{ positionAnchor: anchor, '--account-top': top, '--account-end': end }" @beforetoggle="beforeToggle" @toggle="onToggle">
      <p>{{ t('shell.account') }}<strong>{{ name }}</strong></p>
      <div v-if="$slots.default" class="account-settings"><slot /></div>
      <div class="account-actions">
        <el-button :disabled="busy" :loading="busy" @click="signOut">{{ t('shell.logout') }}</el-button>
        <el-button v-if="unifiedLogoutAvailable" :disabled="busy" plain @click="unifiedSignOut">{{ t('shell.unifiedLogout') }}</el-button>
      </div>
    </div>
  </div>
</template>
<script setup>
import { nextTick, onMounted, onUnmounted, ref, useId } from 'vue'
import { User } from '@element-plus/icons-vue'
import { dismissActionHints } from './IconAction.vue'
import { t } from '@/starter/locale'
import { useModalPause } from '@/starter/presentation'
defineProps({ name: { type: String, required: true }, busy: Boolean, unifiedLogoutAvailable: Boolean })
const emit = defineEmits(['logout', 'unified-logout'])
const id = useId(), anchor = '--account-' + id.replace(/[^a-zA-Z0-9_-]/g, '')
const root = ref(), trigger = ref(), panel = ref(), opened = ref(false), top = ref('4rem'), end = ref('.5rem')
const nativePopover = typeof HTMLElement !== 'undefined' && Object.hasOwn(HTMLElement.prototype, 'popover')
useModalPause(opened)
function place() {
  if (!opened.value || (nativePopover && CSS.supports('position-area', 'block-end'))) return
  const button = trigger.value?.getBoundingClientRect(), box = panel.value?.getBoundingClientRect()
  if (!button || !box) return
  const below = button.bottom + 8
  top.value = Math.max(8, below + box.height <= innerHeight ? below : button.top - box.height - 8) + 'px'
  end.value = Math.max(8, Math.min(innerWidth - box.width - 8, innerWidth - button.right)) + 'px'
}
function beforeToggle(event) { if (event.newState === 'open') opened.value = true }
function onToggle(event) { opened.value = event.newState === 'open'; if (opened.value) nextTick(place) }
function hide() {
  if (nativePopover && panel.value?.matches(':popover-open')) panel.value.hidePopover()
  opened.value = false
}
function toggleFallback() { if (!nativePopover) { opened.value = !opened.value; if (opened.value) nextTick(place) } }
function onFocusout(event) { if (event.relatedTarget && !root.value?.contains(event.relatedTarget)) hide() }
function dismiss(event) { if (!root.value?.contains(event.target)) hide() }
function fallbackKey(event) { if (opened.value && event.key === 'Escape') { event.preventDefault(); hide(); trigger.value?.focus() } }
function signOut() { hide(); trigger.value?.focus(); emit('logout') }
function unifiedSignOut() { hide(); trigger.value?.focus(); emit('unified-logout') }
onMounted(() => {
  window.addEventListener('resize', place)
  window.addEventListener('scroll', place, { capture: true, passive: true })
  if (!nativePopover) { window.addEventListener('pointerdown', dismiss); window.addEventListener('keydown', fallbackKey) }
})
onUnmounted(() => {
  window.removeEventListener('resize', place); window.removeEventListener('scroll', place, true)
  if (!nativePopover) { window.removeEventListener('pointerdown', dismiss); window.removeEventListener('keydown', fallbackKey) }
})
</script>
<style scoped>
.starter-account { position: relative; flex: none; }
.account-trigger { display: inline-flex; align-items: center; justify-content: center; min-inline-size: max(44px, 2.75rem); min-block-size: max(44px, 2.75rem); border: 1px solid var(--starter-input-border); border-radius: 50%; background: var(--starter-tint); color: var(--starter-accent); cursor: pointer; font: inherit; }
.account-panel { position: fixed; inset: auto; inset-block-start: var(--account-top); inset-inline-end: var(--account-end); box-sizing: border-box; inline-size: min(18rem, calc(100dvw - 1rem)); max-block-size: calc(100dvh - 1rem); margin: 0; padding: 1rem; border: 1px solid var(--starter-border); border-radius: .75rem; background: var(--starter-surface); color: var(--starter-text); box-shadow: 0 .5rem 1.5rem #09142626; overflow: auto; z-index: 2006; }
.account-panel p { margin: 0 0 .75rem; overflow-wrap: anywhere; }
.account-panel strong { display: block; }
.account-settings { border-block: 1px solid var(--starter-border); padding-block: .75rem; margin-block-end: .75rem; }
.account-settings :slotted(a) { display: flex; align-items: center; min-block-size: max(44px, 2.75rem); overflow-wrap: anywhere; }
.account-actions { display: grid; gap: .5rem; }
.account-actions .el-button { margin-inline-start: 0; white-space: normal; overflow-wrap: anywhere; height: auto; min-height: max(44px, 2.75rem); padding-block: .5rem; line-height: 1.35; }
.account-actions .el-button > span { white-space: normal; overflow-wrap: anywhere; line-height: 1.35; }
@supports (position-area: block-end) {
  .account-panel[popover] { inset: auto; position-area: block-end span-inline-start; position-try-fallbacks: flip-block, flip-inline; margin-block-start: .5rem; }
}
@media (forced-colors: active) { .account-trigger, .account-panel { border-color: ButtonText; } }
</style>
