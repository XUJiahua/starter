<template>
  <PageContainer class="tunnel-page tunnel-onboarding-page" :title="saved ? saved.application.title : t('tunnel.onboard.title')" :description="saved ? t('tunnel.site.space', { tenant }) : t('tunnel.onboard.description', { tenant })" :notice="notice">
    <template #actions><StatusBadge v-if="saved && domain.managementOnly" :label="t('identity.modules.management')" tone="warning" />
      <StatusBadge v-else-if="saved" :label="unknown ? t('tunnel.setup.unknownState') : connectionView.label" :tone="unknown ? 'warning' : connectionView.tone" /></template>
    <RouterLink class="tunnel-back" :to="{ name: 'StarterTunnel', query: { tenant } }">{{ t('tunnel.site.backToSites') }}</RouterLink>
    <p v-if="!readable">{{ t('tunnel.onboard.read') }}</p>
    <p v-else-if="loading && !initialized" role="status">{{ t('tunnel.site.checkingSaved') }}</p>
    <template v-else>
      <p v-if="loading" class="tunnel-help" role="status">{{ t('tunnel.site.checkingSaved') }}</p>
      <p v-if="error && !editing" ref="errorSummary" class="tunnel-notice is-error" role="alert" tabindex="-1">{{ error }}</p>
      <div v-if="unknown && !editing" class="tunnel-notice" role="status"><p>{{ t('tunnel.onboard.unknown') }}</p><el-button v-if="saved" :disabled="busy || !available" @click="reloadSaved">{{ t('tunnel.site.checkSaved') }}</el-button></div>
      <div v-if="!saved && conflict" class="tunnel-notice" role="status"><p>{{ t('tunnel.onboard.conflict') }}</p><RouterLink v-if="confirmedRequest" :to="{ name: 'StarterTunnelOnboarding', query: { tenant, setup: confirmedRequest } }">{{ t('tunnel.onboard.openSaved') }}</RouterLink></div>
      <p v-if="domain.managementOnly" class="tunnel-notice" role="status">{{ t('tunnel.management') }}</p>
      <p v-if="!saved && !domain.suffix && !entries.length && !error">{{ t('tunnel.onboard.noEntry') }}</p>
      <form v-if="!saved && (domain.suffix || entries.length)" ref="form" class="tunnel-editor tunnel-create" method="post" :action="formAction" :aria-labelledby="`${id}-form-title`" @submit.prevent="submit">
        <h2 :id="`${id}-form-title`">{{ t('tunnel.onboard.create') }}</h2>
        <fieldset :disabled="busy || !available || unknown"><legend>{{ t('tunnel.onboard.where') }}</legend>
          <div class="tunnel-field"><label :for="`${id}-title`">{{ t('tunnel.onboard.appTitle') }}</label><el-input :id="`${id}-title`" v-model="fields.title" name="title" required maxlength="200" /></div>
          <div class="tunnel-field"><label :for="`${id}-target`">{{ t('tunnel.onboard.target') }}</label><el-input :id="`${id}-target`" v-model="fields.targetURL" name="targetURL" type="url" required maxlength="2048" autocorrect="off" autocapitalize="none" :spellcheck="false" :aria-describedby="`${id}-target-help`" /><small :id="`${id}-target-help`">{{ t('tunnel.onboard.targetHelp') }}</small></div>
          <ApplicationSlug v-if="domain.suffix" v-model="fields.slug" :suffix="domain.suffix" />
          <div v-else class="tunnel-field"><label :for="`${id}-entry`">{{ t('tunnel.onboard.entry') }}</label><select :id="`${id}-entry`" v-model="fields.entryId" name="entryId" required><option value="" disabled>{{ t('tunnel.onboard.chooseEntry') }}</option><option v-for="entry in entries" :key="entry.id" :value="entry.id" :disabled="usedEntries.has(entry.id)">{{ entry.publicHost }} · {{ usedEntries.has(entry.id) ? t('tunnel.onboard.used') : entry.profile === 'example-shared-v1' ? t('tunnel.onboard.shared') : t('tunnel.onboard.independent') }}</option></select><small>{{ t('tunnel.onboard.approved') }}</small></div>
          <div class="tunnel-field"><label :for="`${id}-site`">{{ t('tunnel.site.place') }}</label><select :id="`${id}-site`" v-model="fields.siteId" name="siteId" @change="selectSite"><option value="">{{ domain.managementOnly ? t('tunnel.onboard.newSite') : t('tunnel.onboard.installSite') }}</option><option v-for="site in sites" :key="site.id" :value="site.id">{{ t('tunnel.onboard.existing', { site: site.title }) }}</option></select></div>
          <p v-if="sharedEntry" class="tunnel-help">{{ t('tunnel.onboard.sharedPlace', { place: approvedPlace?.title || t('tunnel.onboard.approvedSite') }) }}</p>
          <p v-else-if="domain.managementOnly && !fields.siteId" class="tunnel-help">{{ t('tunnel.onboard.management') }}</p>
          <p v-else-if="!fields.siteId" class="tunnel-help">{{ t('tunnel.onboard.newSiteHelp') }}</p>
          <p v-else class="tunnel-help">{{ selectedAgent ? t('tunnel.onboard.reuse', { agent: selectedAgent.title }) : t('tunnel.onboard.noDevice') }}</p>
          <p v-if="fields.siteId && sites.length >= 20" class="tunnel-help">{{ t('tunnel.onboard.otherSites') }}</p>
        </fieldset>
        <p v-if="!writable" role="status">{{ t('tunnel.onboard.viewOnly') }}</p>
        <div class="tunnel-actions"><el-button native-type="submit" type="primary" :disabled="!writable || !available || busy || unknown || conflict || Boolean(sharedEntry && fields.siteId !== sharedEntry.approvedSiteId)" :loading="busy">{{ t('tunnel.onboard.save') }}</el-button></div>
      </form>
      <details v-if="requestId && !saved" class="tunnel-request" :open="unknown || conflict">
        <summary>{{ t('tunnel.onboard.checkQuestion') }}</summary>
        <div class="tunnel-actions"><EntityId :value="requestId" /><el-button :disabled="busy || !available" @click="recover">{{ conflict ? t('tunnel.onboard.checkSite') : t('tunnel.onboard.checkRequest') }}</el-button></div>
      </details>
      <OnboardingSteps v-if="saved" :key="String(domain.managementOnly)" :management-only="domain.managementOnly" ref="installation" :setup="saved" :blocked="busy || unknown || dirty" :setup-unknown="unknown" @dirty="installationDirty = $event" @state="connectionView = $event">
        <template #summary><aside class="tunnel-card tunnel-config-summary" :aria-label="t('tunnel.site.summary')">
          <header><h2>{{ t('tunnel.site.configuration') }}</h2><el-button ref="editInvoker" native-type="button" text :disabled="busy || !available || connectionView.busy" @click="openEditor">{{ t('tunnel.site.editConfig') }}</el-button></header>
          <dl><dt>{{ t('tunnel.site.place') }}</dt><dd>{{ saved.site.title }}</dd><dt>{{ t('tunnel.site.appTarget') }}</dt><dd><code>{{ saved.application.targetURL }}</code></dd><dt>{{ domain.suffix ? t('tunnel.site.appAddress') : t('tunnel.site.allowed') }}</dt><dd><code>{{ saved.application.publicHost }}</code></dd><dt>{{ t('tunnel.site.agent') }}</dt><dd>{{ saved.agent.title }}</dd></dl>
          <RouterLink v-if="domain.managementOnly" :to="{ name: 'StarterTunnelSite', params: { id: saved.site.id }, query: { tenant } }">{{ t('tunnel.site.viewSite') }}</RouterLink>
          <p v-else class="tunnel-help">{{ t('tunnel.site.appAuth') }}</p>
          <el-button v-if="!editing && !unknown" native-type="button" text :disabled="busy || !available" @click="reloadSaved">{{ t('tunnel.site.checkSaved') }}</el-button>
        </aside></template>
      </OnboardingSteps>
      <section v-if="!saved && recent.length" class="tunnel-section" :aria-labelledby="`${id}-recent`"><h2 :id="`${id}-recent`">{{ t('tunnel.onboard.recent') }}</h2><ul class="tunnel-list"><li v-for="row in recent" :key="row.id"><RouterLink :to="{ name: 'StarterTunnelOnboarding', query: { tenant, setup: row.id } }"><strong>{{ row.applicationTitle }}</strong><br>{{ row.siteTitle }}</RouterLink><EntityId :value="row.applicationId" :reveal-label="t('identity.common.viewId')" /></li></ul></section>
    </template>
    <el-drawer v-model="editing" append-to-body destroy-on-close class="starter-application starter-record-editor tunnel-page tunnel-setup-drawer" size="min(36rem, 100vw)" :title="t('tunnel.onboard.edit')" :close-on-click-modal="false" :close-on-press-escape="!busy" :show-close="!busy" :before-close="beforeEditorClose" @opened="focusEditor" @closed="returnEditorFocus">
      <div v-if="!available" class="tunnel-notice" role="status"><p>{{ contextError || t('tunnel.onboard.rightsUnknown') }}</p><el-button native-type="button" :disabled="busy" @click="recoverContext">{{ t('tunnel.onboard.refresh') }}</el-button></div>
      <p v-if="error" ref="errorSummary" class="tunnel-notice is-error" role="alert" tabindex="-1">{{ error }}</p>
      <div v-if="unknown || conflict" class="tunnel-notice" role="status"><p>{{ unknown ? t('tunnel.onboard.checkVersion') : t('tunnel.onboard.versionChanged') }}</p></div>
      <form v-if="saved" ref="form" class="tunnel-setup-edit-form" method="post" :action="formAction" @submit.prevent="submit">
        <fieldset :disabled="busy || !available || unknown"><legend>{{ t('tunnel.onboard.config') }}</legend>
          <div class="tunnel-field"><label :for="`${id}-edit-title`">{{ t('tunnel.onboard.appTitle') }}</label><el-input :id="`${id}-edit-title`" v-model="fields.title" name="title" required maxlength="200" /></div>
          <div class="tunnel-field"><label :for="`${id}-edit-target`">{{ t('tunnel.onboard.target') }}</label><el-input :id="`${id}-edit-target`" v-model="fields.targetURL" name="targetURL" type="url" :readonly="saved.application.shared" required maxlength="2048" autocorrect="off" autocapitalize="none" :spellcheck="false" /><small v-if="saved.application.shared">{{ t('tunnel.onboard.sharedEdit') }}</small><small v-else>{{ t('tunnel.setup.targetChanges') }} {{ t('tunnel.site.renamed') }}</small></div>
        </fieldset><p v-if="!writable">{{ t('tunnel.onboard.cannotEdit') }}</p>
        <el-button native-type="button" text :disabled="busy || !available" @click="reloadSaved">{{ t('tunnel.site.checkSaved') }}</el-button>
        <button type="submit" hidden tabindex="-1" aria-hidden="true" :disabled="!writable || !available || busy || unknown || conflict" />
      </form>
      <template #footer><div class="tunnel-actions tunnel-drawer-actions"><el-button native-type="button" :disabled="busy" @click="beforeEditorClose(() => { editing = false })">{{ t('tunnel.site.cancel') }}</el-button><el-button native-type="button" type="primary" :disabled="!writable || !available || busy || unknown || conflict" :loading="busy" @click="form?.requestSubmit()">{{ t('tunnel.onboard.saveChanges') }}</el-button></div></template>
    </el-drawer>
  </PageContainer>
</template>
<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useId, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import PageContainer from '@/components/starter/PageContainer.vue'
import StatusBadge from '@/components/starter/StatusBadge.vue'
import { useModalPause, discardOptions, needsDrawerFocus } from '@/starter/presentation'
import EntityId from '@/components/starter/EntityId.vue'
import { canAct } from '@/starter/permissions'
import { usePageContext, usePageLoader, useDirty, errorText, confirmAction } from '@/starter/page'
import { session } from '@/starter/session'
import { refreshContext } from '@/starter/context'
import { t } from '@/starter/locale'
import { slugError } from '@/starter/tunnel-domain'
import ApplicationSlug from './ApplicationSlug.vue'
import { getTunnelDomain, listEntries, listSetups, listSites, listChildren, getSite, getSetup, confirmSetup, saveSetup, editSetup } from '@/api/starter/tunnel'
import './tunnel.css'
import OnboardingSteps from './OnboardingSteps.vue'
const { tenant, principal, available, contextError } = usePageContext(), route = useRoute(), router = useRouter(), id = useId()
const loading = ref(true), initialized = ref(false), busy = ref(false), unknown = ref(false), error = ref(''), notice = ref(''), errorSummary = ref(null), form = ref(null)
const domain = ref({})
const entries = ref([]), sites = ref([]), recent = ref([]), saved = ref(null), selectedAgent = ref(null), requestId = ref(''), confirmedRequest = ref('')
const usedEntries = computed(() => new Set(recent.value.map(row => row.entryId)))
const fields = reactive({ slug: '', title: '', targetURL: '', entryId: '', siteId: '' })
const sharedEntry = computed(() => entries.value.find(entry => entry.id === fields.entryId && entry.profile === 'example-shared-v1'))
const approvedPlace = computed(() => sites.value.find(site => site.id === sharedEntry.value?.approvedSiteId))
let mounted = true, sequence = 0, revision = 0, operation = null
const baseline = ref(JSON.stringify(fields)), dirty = computed(() => JSON.stringify(fields) !== baseline.value)
const installationDirty = ref(false)
const installation = ref(null), editing = ref(false), editInvoker = ref(null), conflict = ref(false)
const connectionView = ref({ label: t('tunnel.onboard.checking'), tone: 'neutral', busy: false })
useModalPause(editing)
async function openEditor() { if (!saved.value || busy.value || !available.value || connectionView.value.busy) return; editing.value = true; await nextTick(); focusEditor() }
async function recoverContext() {
  const stamp = session.capture()
  try { await refreshContext() } catch (err) { if (mounted && session.current(stamp)) error.value = errorText(err) }
}
function focusEditor() { if (needsDrawerFocus(form.value)) document.getElementById(`${id}-edit-title`)?.focus() }
function returnEditorFocus() { editInvoker.value?.$el?.focus() }
async function beforeEditorClose(done) {
  if (busy.value) return
  const stamp = session.capture()
  if (dirty.value) {
    try { await confirmAction(t('tunnel.onboard.discardHint'), t('tunnel.onboard.discardQuestion'), discardOptions({ confirmButtonText: t('tunnel.onboard.discard'), cancelButtonText: t('tunnel.onboard.continue') })) }
    catch { if (session.current(stamp)) focusEditor(); return }
    if (!session.current(stamp)) return
    fields.title = saved.value.application.title; fields.targetURL = saved.value.application.targetURL; baseline.value = JSON.stringify(fields)
  }
  done()
}
const readable = computed(() => ['sites', 'agents', 'applications'].every(kind => canAct('tunnel', `${kind}.read`)))
const writable = computed(() => saved.value ? canAct('tunnel', 'applications.update', saved.value.application) : canAct('tunnel', 'applications.create') && (fields.siteId || canAct('tunnel', 'sites.create')) && (selectedAgent.value || canAct('tunnel', 'agents.create')))
const formAction = computed(() => `/api/starter/tenants/${encodeURIComponent(tenant.value)}/tunnel/setups${saved.value ? `/${saved.value.setup.id}` : ''}`)
useDirty(() => (!busy.value && dirty.value) || installationDirty.value)
const current = (seq, stamp) => mounted && seq === sequence && session.current(stamp)
// Reads supersede reads. An operation owns its lock independently, so an
// ordinary permission refresh cannot strand it or release a different action.
function beginOperation() {
  if (!available.value || busy.value) return null
  const own = { stamp: session.capture() }; operation = own; revision++; busy.value = true
  return own
}
const ownsOperation = own => !!own && mounted && operation === own && session.current(own.stamp)
function finishOperation(own) { if (operation === own) { operation = null; if (mounted) busy.value = false } }
function accept(value) { revision++; saved.value = value; fields.title = value.application.title; fields.targetURL = value.application.targetURL; fields.siteId = value.site.id; fields.entryId = value.application.entryId; selectedAgent.value = value.agent; unknown.value = false; conflict.value = false; confirmedRequest.value = ''; baseline.value = JSON.stringify(fields) }
async function load() {
  const seq = ++sequence, stamp = session.capture(), observedRevision = revision, draft = JSON.stringify(fields), initial = !initialized.value
  if (!available.value || !readable.value) { loading.value = false; return }
  loading.value = true; error.value = ''
  try {
    const [info, approved, places, history] = await Promise.all([getTunnelDomain(tenant.value), listEntries(tenant.value), listSites(tenant.value), listSetups(tenant.value)])
    if (!current(seq, stamp)) return
    // Preserve the already-authorized selected row as draft, even when UUID
    // pagination moves it beyond the first page. Save still rechecks its version.
    const selectedPlace = sites.value.find(site => site.id === fields.siteId)
    domain.value = info.data; entries.value = approved.data; sites.value = places.data; recent.value = history.data
    if (!saved.value && selectedPlace && !sites.value.some(site => site.id === selectedPlace.id)) sites.value.push(selectedPlace)
    // Background refresh updates the catalogue/list, never an existing editor
    // or an in-flight action. Initial/unknown-create confirmation may adopt a
    // record only if no newer action or user edit has occurred since this read.
    const canAdopt = () => current(seq, stamp) && !operation && !saved.value && revision === observedRevision && JSON.stringify(fields) === draft && (!dirty.value || unknown.value)
    if (canAdopt() && route.query.setup) { const found = await getSetup(tenant.value, route.query.setup); if (canAdopt()) accept(found.data) }
    else if (!saved.value && route.query.request) { requestId.value = route.query.request; if (canAdopt()) { try { const found = await confirmSetup(tenant.value, requestId.value); if (canAdopt()) accept(found.data) } catch (err) { if (err.response?.status !== 404) throw err } } }
    if (!current(seq, stamp)) return
    if (initial && !saved.value && route.query.site && revision === observedRevision && JSON.stringify(fields) === draft) { const place = (await getSite(tenant.value, route.query.site)).data; if (!current(seq, stamp) || revision !== observedRevision || JSON.stringify(fields) !== draft) return; if (!sites.value.some(s => s.id === place.id)) sites.value.push(place); fields.siteId = place.id; await selectSite() }
  } catch (err) { if (current(seq, stamp)) error.value = errorText(err) } finally { if (current(seq, stamp)) { loading.value = false; initialized.value = true } }
}
async function selectSite() {
  if (!available.value || busy.value) return
  const place = fields.siteId
  selectedAgent.value = null
  if (!place) return
  const own = beginOperation()
  try { const found = await listChildren(tenant.value, place, 'agents'); if (ownsOperation(own) && place === fields.siteId) selectedAgent.value = found.data[0] || null } catch (err) { if (ownsOperation(own)) error.value = errorText(err) } finally { finishOperation(own) }
}
async function reloadSaved() {
  if (!saved.value || busy.value || !available.value) return
  const own = beginOperation(); error.value = ''
  try {
    const [found, info] = await Promise.all([getSetup(tenant.value, saved.value.setup.id), getTunnelDomain(tenant.value)])
    if (ownsOperation(own)) {
      domain.value = info.data
      accept(found.data)
      notice.value = t('tunnel.onboard.readVersion')
    }
  } catch (err) { if (ownsOperation(own)) error.value = errorText(err) } finally { finishOperation(own) }
}
async function recover() {
  if (!saved.value && conflict.value) return reconcileCreateConflict()
  if (!available.value || busy.value || !requestId.value) return
  const own = beginOperation(); error.value = ''
  try { const found = await confirmSetup(tenant.value, requestId.value); if (ownsOperation(own)) { accept(found.data); notice.value = t('tunnel.onboard.confirmed') } } catch (err) { if (ownsOperation(own)) { if (err.response?.status === 404) { unknown.value = false; error.value = t('tunnel.onboard.missing') } else error.value = errorText(err) } } finally { finishOperation(own) }
}
// A create conflict has no saved setup to reload. Reconcile its original
// request and selected dependencies without replacing the user's input.
async function reconcileCreateConflict() {
  if (saved.value || !conflict.value || !requestId.value || !available.value || !readable.value || busy.value) return
  const draft = JSON.stringify(fields), request = requestId.value, site = fields.siteId, entry = fields.entryId, agent = selectedAgent.value?.id
  const own = beginOperation(); error.value = ''; confirmedRequest.value = ''
  const currentDraft = () => ownsOperation(own) && !saved.value && conflict.value && requestId.value === request && JSON.stringify(fields) === draft
  try {
    try {
      const found = await confirmSetup(tenant.value, request)
      if (currentDraft()) { confirmedRequest.value = found.data.setup.id; notice.value = t('tunnel.onboard.alreadySaved') }
      return
    } catch (err) { if (err.response?.status !== 404) throw err }
    if (!currentDraft()) return
    const approved = await listEntries(tenant.value)
    if (!currentDraft()) return
    if (!domain.value.suffix && !approved.data.some(row => row.id === entry)) { error.value = t('tunnel.onboard.unavailableEntry'); return }
    let place = null, device = null
    if (site) {
      place = (await getSite(tenant.value, site)).data
      if (!currentDraft()) return
      const devices = (await listChildren(tenant.value, site, 'agents')).data
      if (!currentDraft()) return
      device = devices[0] || null
      if (!place.enabled || agent && device?.id !== agent) { error.value = t('tunnel.onboard.siteChanged'); return }
    }
    if (!currentDraft()) return
    entries.value = approved.data
    if (place) sites.value = [...sites.value.filter(row => row.id !== place.id), place]
    selectedAgent.value = device; conflict.value = false; unknown.value = false
    notice.value = t('tunnel.onboard.verified')
  } catch (err) { if (currentDraft()) error.value = errorText(err) }
  finally { finishOperation(own) }
}
async function submit() {
  if (!writable.value || !available.value || busy.value || unknown.value || conflict.value) return
  const own = beginOperation(), target = tenant.value
  error.value = ''; notice.value = ''
  try {
    let response
    if (saved.value) response = await editSetup(target, saved.value.setup.id, { title: fields.title.trim(), targetURL: fields.targetURL.trim(), version: saved.value.setup.version, applicationVersion: saved.value.application.version })
    else { const place = sites.value.find(s => s.id === fields.siteId); response = await saveSetup(target, { requestId: requestId.value, ...(domain.value.suffix ? { slug: fields.slug.trim() } : { entryId: fields.entryId }), title: fields.title.trim(), targetURL: fields.targetURL.trim(), siteId: fields.siteId, parentVersion: place?.version || 0, agentId: selectedAgent.value?.id || '', agentVersion: selectedAgent.value?.version || 0 }) }
    if (ownsOperation(own)) { accept(response.data); editing.value = false; notice.value = t('tunnel.onboard.saved') }
  } catch (err) { if (ownsOperation(own)) { unknown.value = !err.response || err.response.status >= 500; conflict.value = err.response?.status === 409 && !slugError(err); error.value = slugError(err) ? t(slugError(err)) : errorText(err); if (saved.value && unknown.value) error.value += t('tunnel.onboard.readAgain'); await nextTick(); if (ownsOperation(own)) errorSummary.value?.focus() } } finally { finishOperation(own) }
}
function reset() { sequence++; revision++; operation = null; busy.value = false; initialized.value = false; saved.value = null; editing.value = false; conflict.value = false; connectionView.value = { label: t('tunnel.onboard.checking'), tone: 'neutral', busy: false }; selectedAgent.value = null; domain.value = {}; entries.value = []; sites.value = []; recent.value = []; unknown.value = false; requestId.value = ''; confirmedRequest.value = ''; Object.assign(fields, { slug: '', title: '', targetURL: '', siteId: '', entryId: '' }); baseline.value = JSON.stringify(fields); load() }
watch([tenant, principal], reset)
watch(() => route.query.setup, reset)
usePageLoader(load)
onMounted(async () => { if (!route.query.setup && !route.query.request) await router.replace({ query: { ...route.query, request: crypto.randomUUID() } }); if (mounted) await load() })
onBeforeUnmount(() => { mounted = false; sequence++; revision++; operation = null })
</script>
