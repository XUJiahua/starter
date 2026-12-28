import { computed, onUnmounted, reactive, watch } from 'vue'

// Presentation only: this never changes routing, session epochs or permissions.
const modals = reactive(new Set())
export const modalOpen = computed(() => modals.size > 0)
export function pauseForModal() {
  const token = Symbol('modal')
  modals.add(token)
  return () => modals.delete(token)
}
export function useModalPause(open) {
  let release
  watch(open, (value) => {
    release?.()
    release = value ? pauseForModal() : undefined
  }, { immediate: true, flush: 'sync' })
  onUnmounted(() => release?.())
}

// Element Plus parks focus on a hidden span until the drawer finishes opening.
// Only replace that initial focus. A user can already be on a control or in another dialog.
export function needsDrawerFocus(content) {
  const drawer = content?.closest('[role="dialog"]')
  if (!drawer) return false
  const { activeElement: active, body } = drawer.ownerDocument
  return active === body || active === drawer ||
    (active?.matches('.el-drawer__sr-focus') && active.closest('[role="dialog"]') === drawer)
}

// Discard-changes confirmations: the destructive choice is a danger outline button and focus starts
// on the safe "continue editing" choice, so Enter never discards input by accident.
export function discardOptions(extra = {}) {
  let tries = 0
  const focusSafe = () => {
    const button = document.querySelector('.starter-discard .el-message-box__btns .el-button:not(.el-button--danger)')
    if (button) button.focus(); else if (++tries < 20) requestAnimationFrame(focusSafe)
  }
  requestAnimationFrame(focusSafe)
  return { customClass: 'starter-application starter-confirmation starter-discard', confirmButtonClass: 'el-button--danger is-plain', autofocus: false, type: 'warning', ...extra }
}
