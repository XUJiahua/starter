// Component-only synthetic state. No login, API, real token or permission claim.
import { createApp, h, nextTick, ref } from 'vue'
import ElementPlus from 'element-plus'
import 'element-plus/dist/index.css'
import '../../src/style/reset.scss'
import '../../src/style/starter-application.scss'
import '../../src/view/starter/tunnel/tunnel.css'
import { setLocale } from '../../src/starter/locale'
import EnrollmentDialog from '../../src/view/starter/tunnel/EnrollmentDialog.vue'
import { application } from '../../src/starter/context'
import { epochs, session } from '../../src/starter/session'
import { modalOpen } from '../../src/starter/presentation'

setLocale('zh-CN')
application.tenant = 'component-fixture'
application.context = { authentication: 'local', principal: { subject: 'synthetic-component-only' }, capabilities: { format: 'starter-capabilities/v4', spaces: [] } }
application.status = 'ready'
session.confirm(application.context)
const mounted = ref(true), component = ref(null)
let cleared = 0, copies = 0, retainedInput, cancelCleared = false, resolveCopy
const blobURLs = new Set(), createURL = URL.createObjectURL.bind(URL), revokeURL = URL.revokeObjectURL.bind(URL)
URL.createObjectURL = (blob) => { const url = createURL(blob); blobURLs.add(url); return url }
URL.revokeObjectURL = (url) => { blobURLs.delete(url); revokeURL(url) }
Object.defineProperty(navigator, 'clipboard', { value: { writeText: () => { copies++; if (location.search === '?preview') return Promise.resolve(); return new Promise(resolve => { resolveCopy = resolve }) } }, configurable: true })
document.addEventListener('click', event => { if (event.target.closest('a[download]')) event.preventDefault() }, true)
const button = label => [...document.querySelectorAll('dialog button')].find(node => node.textContent.trim() === label)
const show = () => component.value.show({
  token: 'x'.repeat(42) + 'A', tenantId: application.tenant, siteId: '33333333-3333-4333-8333-333333333333',
  agentId: '22222222-2222-4222-8222-222222222222', controlOrigin: 'https://console.example.test',
  generation: 2, version: 2, expiresAt: new Date(Date.now() + 120000).toISOString()
}, document.querySelector('#invoker'))
const app = createApp({ setup: () => () => h('section', { class: 'starter-application tunnel-page' }, [h('h1', 'Agent 注册预览 · 模拟设备、登记状态和剪贴板'), h('button', { id: 'invoker', type: 'button', onClick: show }, '打开合成材料'), mounted.value ? h(EnrollmentDialog, { ref: component, onCleared: () => cleared++ }) : null]) })
app.use(ElementPlus); app.mount('#fixture')
const snapshot = () => {
  const dialog = document.querySelector('dialog'), input = dialog?.querySelector('input') || retainedInput
  return { open: Boolean(dialog?.open), blank: input?.value === '', clearEvents: cleared, copies, liveBlobs: blobURLs.size, modalPaused: modalOpen.value, invokerFocused: document.activeElement?.id === 'invoker', cancelCleared }
}
window.tunnelMaterialFixture = {
  snapshot,
  retain: () => { retainedInput = document.querySelector('dialog input'); document.querySelector('dialog').addEventListener('cancel', () => { cancelCleared = snapshot().blank && cleared > 0 }, { once: true }) },
  button: label => button(label).click(),
  close: () => component.value.close(),
  cancel: () => document.querySelector('dialog').requestClose(),
  unmount: async () => { mounted.value = false; await nextTick() },
  transition: mode => {
    if (mode === 'tenant') application.tenant = 'other-component-fixture'
    if (mode === 'unavailable') application.status = 'unavailable'
    if (mode === 'session') epochs.sessionEpoch++
    if (mode === 'permissions') application.context = { ...application.context, capabilities: { fingerprint: 'synthetic-change' } }
  },
  reopen: async () => {
    const closed = new Promise(resolve => document.querySelector('dialog').addEventListener('close', resolve, { once: true }))
    button('关闭并清除').click(); show(); await closed; await nextTick()
  },
  resolveCopy: async () => { resolveCopy?.(); await Promise.resolve(); await nextTick() },
  exerciseHiddenActions: () => { button('复制注册码')?.click(); button('复制命令')?.click() }
}
