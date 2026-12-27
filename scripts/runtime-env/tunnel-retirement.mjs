import {registrationCommand} from './tunnel-registration.mjs'
// Stop-exact-owned-runtime retirement seam for the finite tunnel fixture.
// Journal is the single authoritative fact; descriptor fields are projections.
import * as fs from 'node:fs/promises'
import { spawn } from 'node:child_process'
import { join } from 'node:path'
import { hash, uuid, fail } from './core.mjs'
import { loadArtifact, releasePath } from './artifact.mjs'
import { TunnelResources } from './tunnel-resources.mjs'
import { TunnelMaterials, readTunnelPrivate, validateRetainedCertificateValidity } from './tunnel-materials.mjs'
import { tunnelFixtureProfile } from './tunnel-profile.mjs'
import { liveTunnelDatabases, credentialSeal, directorySeal } from './tunnel-lifecycle.mjs'
import { isDeepStrictEqual } from 'node:util'
import { requireFixtureOwner } from './tunnel-identity.mjs'

export const retirementFormat = 'starter-tunnel-retirement/v1'
export const retirementOperation = 'retire-stop'
const idPattern = /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/
const componentKeys = new Set(['browser','idp','starter-control','starter-a','starter-b','pg-control','pg-a','pg-b','agent-a','agent-b','front','edge-tls-a','edge-tls-b','echo-a','echo-b'])
const exact = (a, b) => JSON.stringify(a) === JSON.stringify(b)
const plainMap = value => Boolean(value) && typeof value === 'object' && !Array.isArray(value)
// JSON object maps are key-set collections; compare every key by content while
// keeping nested array order and strict value semantics. Use only for maps whose
// values are JSON-persisted or fixed-field records; do not replace exact() on
// records with optional/undefined fields (for example refSnapshot).
function compareMap(actual, expected, message, compare = exact) {
  if (!plainMap(actual) || !plainMap(expected)) fail(message)
  const actualKeys = Object.keys(actual).sort(), expectedKeys = Object.keys(expected).sort()
  if (actualKeys.length !== expectedKeys.length || actualKeys.some((key, index) => key !== expectedKeys[index])) fail(message)
  for (const key of actualKeys) if (!compare(actual[key], expected[key])) fail(message)
}
const clone = value => structuredClone(value)
const isUuid = value => typeof value === 'string' && idPattern.test(value) && value !== '00000000-0000-0000-0000-000000000000'
export const retirementPath = d => join(d.root, 'private/tunnel/retirement.json')

export function retirementSummary(journal) {
  const state = journal.state === 'completed' ? 'retired-stopped' : journal.state === 'blocked' ? 'retirement-blocked' : 'retiring'
  const nextAction = state === 'retired-stopped' ? 'retained retired-stopped; no normal lifecycle actions through retire-stop'
    : state === 'retirement-blocked' ? 'review retirement blocked journal; no automatic retry'
    : `retire-stop --instance ${journal.instanceId} --allocation ${journal.allocationId} --operation ${journal.operationId}`
  return {
    format: retirementFormat, operationId: journal.operationId, state, phase: journal.state,
    source: journal.source, buildId: journal.buildId,
    realmProof: 'not-observed', postStopLogicalRestoreVerified: false,
    nextAction,
    progress: journal.progress || {},
    pending: journal.pending || null
  }
}

export async function readRetirementJournal(d, { optional = true } = {}) {
  const file = retirementPath(d)
  let raw
  try {
    raw = await readTunnelPrivate(file)
  } catch (error) {
    if (optional && error?.code === 'ENOENT') return null
    throw error
  }
  let journal
  try { journal = JSON.parse(raw) } catch { fail('retirement-journal-invalid') }
  validateJournalShape(journal, d)
  return journal
}

export async function writeRetirementJournal(d, journal) {
  validateJournalShape(journal, d)
  const directory = join(d.root, 'private/tunnel')
  const stat = await fs.lstat(directory).catch(() => null)
  if (!stat || !stat.isDirectory() || stat.isSymbolicLink() || await fs.realpath(directory) !== directory || stat.uid !== process.getuid() || (stat.mode & 0o077)) fail('retirement journal directory ownership/mode invalid')
  const file = retirementPath(d), temporary = file + '.' + uuid() + '.tmp'
  let handle
  try {
    handle = await fs.open(temporary, 'wx', 0o600)
    await handle.writeFile(JSON.stringify(journal, null, 2) + '\n')
    await handle.sync()
    await handle.close(); handle = null
    await fs.rename(temporary, file)
  } finally {
    if (handle) await handle.close().catch(() => {})
    await fs.rm(temporary, { force: true }).catch(() => {})
  }
}

function validateJournalShape(journal, d) {
  if (!journal || typeof journal !== 'object' || Array.isArray(journal) || journal.format !== retirementFormat) fail('retirement-journal-invalid')
  if (journal.instanceId !== d.instanceId || journal.allocationId !== d.allocationId || journal.root !== d.root) fail('retirement-journal-owner-mismatch')
  if (!isUuid(journal.operationId) || !['stopping','blocked','completed'].includes(journal.state)) fail('retirement-journal-invalid')
  if (!journal.source || typeof journal.source !== 'object' || Array.isArray(journal.source) || !journal.buildId || !Array.isArray(journal.containers) || !Array.isArray(journal.networks)) fail('retirement-journal-invalid')
  for (const key of ['preflights','sourcePins','originalHashes','artifactPins','agents','directories','databases','progress']) if (!plainMap(journal[key])) fail('retirement-journal-invalid')
  if (!Array.isArray(journal.referencedBuildIds)) fail('retirement-journal-invalid')
  if (journal.containers.some(entry => !entry || !componentKeys.has(entry.key) || !/^[a-f0-9]{64}$/.test(entry.containerId || '') || !entry.preflight || !entry.ref)) fail('retirement-journal-invalid')
  if (journal.networks.some(net => !net || !net.key || !/^[a-f0-9]{64}$/.test(net.id || ''))) fail('retirement-journal-invalid')
}

export async function retirementEffectiveState(d) {
  const journal = await readRetirementJournal(d)
  if (!journal) {
    if (['retiring','retirement-blocked','retired-stopped'].includes(d.state) || d.tunnel?.retirement) fail('retirement-journal-missing; fail closed')
    return d.state
  }
  return journal.state === 'completed' ? 'retired-stopped' : journal.state === 'blocked' ? 'retirement-blocked' : 'retiring'
}

export async function retirementGuard(d) {
  const journal = await readRetirementJournal(d)
  if (journal) {
    const error = new Error('retirement active; only explicit retire-stop/status routes allowed')
    error.retirementState = journal.state === 'completed' ? 'retired-stopped' : journal.state === 'blocked' ? 'retirement-blocked' : 'retiring'
    error.retirementOperation = journal.operationId
    throw error
  }
  if (['retiring','retirement-blocked','retired-stopped'].includes(d.state) || d.tunnel?.retirement) fail('retirement-journal-missing; fail closed')
}

async function projectRetirement(manager, d, journal) {
  const backup = { state: d.state, readiness: clone(d.readiness), tunnel: clone(d.tunnel) }
  const state = retirementSummary(journal).state
  try {
    d.state = state
    d.readiness = { ...d.readiness, local: 'not-ready' }
    d.tunnel = { ...d.tunnel, retirement: retirementSummary(journal), readiness: { ...d.tunnel.readiness, url: 'configured', processes: state === 'retired-stopped' ? 'stopped' : state === 'retiring' ? 'stopping' : 'blocked', static: 'not-checked', smoke: 'not-run' } }
    await manager.save(d)
  } catch (error) {
    Object.assign(d, backup)
    error.retirementOperation = journal.operationId
    throw error
  }
}

function referencedBuildIds(d) {
  const ids = new Set()
  const add = value => {
    if (!value || typeof value !== 'object') return
    if (typeof value.buildId === 'string' && isUuid(value.buildId)) ids.add(value.buildId)
    if (Array.isArray(value)) value.forEach(add)
  }
  add(d.build); add(d.previousBuild); add(d.tunnel?.componentBuilds); add(d.tunnel?.fixtureBuild)
  if (d.tunnel?.refreshJournal) { add(d.tunnel.refreshJournal.buildId); add(d.tunnel.refreshJournal.oldRefs); add(d.tunnel.refreshJournal.newRefs) }
  return [...ids].sort()
}

async function originalConfiguration(d) {
  const read = async name => {
    const raw = await readTunnelPrivate(join(d.root, 'private/tunnel', name))
    return { raw, value: JSON.parse(raw) }
  }
  const lifecycle = await read('lifecycle.json'), config = await read('config.json'), materials = await read('materials.json'), runtimeSources = await read('runtime-sources.json')
  if (!d.tunnel?.lifecycleSHA256 || hash(lifecycle.raw) !== d.tunnel.lifecycleSHA256) fail('original lifecycle seal changed')
  if (!d.tunnel?.operatorConfigSHA256 || hash(config.raw) !== d.tunnel.operatorConfigSHA256) fail('original operator configuration changed')
  if (!d.tunnel?.materialsSHA256 || hash(materials.raw) !== d.tunnel.materialsSHA256) fail('retained material source identity mismatch')
  if (!d.tunnel?.runtimeSourcesSHA256 || hash(runtimeSources.raw) !== d.tunnel.runtimeSourcesSHA256) fail('retained material source identity mismatch')
  const seal = lifecycle.value
  if (seal.format !== 'starter-tunnel-lifecycle/v1' || seal.instanceId !== d.instanceId || seal.allocationId !== d.allocationId || seal.datasetId !== d.dataset?.datasetId) fail('retained lifecycle owner mismatch')
  validateRetainedCertificateValidity({ descriptor: d.tunnel, config: config.value, seal })
  return { seal, config: config.value, hashes: { lifecycleSHA256: hash(lifecycle.raw), operatorConfigSHA256: hash(config.raw), materialsSHA256: hash(materials.raw), runtimeSourcesSHA256: hash(runtimeSources.raw) } }
}

async function loadOriginalArtifacts(d, expectedPins, deps) {
  const pins = {}, builds = {}
  const current = await deps.loadArtifactImpl(releasePath(d.build, 'manifest.json'))
  if (current.buildId !== d.build.buildId || current.artifactSHA256 !== d.build.artifactSHA256 || current.source.sourceHash !== d.build.source.sourceHash) fail('retained build artifact changed')
  pins.current = { buildId: current.buildId, artifactSHA256: current.artifactSHA256, sourceHash: current.source.sourceHash }
  if (!d.tunnel?.componentBuilds || typeof d.tunnel.componentBuilds !== 'object') fail('missing retained component builds')
  for (const [key, expected] of Object.entries(d.tunnel.componentBuilds)) {
    if (!componentKeys.has(key) || !expected || !expected.buildId || !expected.artifactSHA256 || !expected.source?.sourceHash) fail('missing retained component Build')
    const artifact = await deps.loadArtifactImpl(releasePath(expected, 'manifest.json'))
    if (artifact.buildId !== expected.buildId || artifact.artifactSHA256 !== expected.artifactSHA256 || artifact.source.sourceHash !== expected.source.sourceHash || artifact.source.commit !== expected.source.commit) fail('retained component artifact changed')
    const pin = { buildId: artifact.buildId, artifactSHA256: artifact.artifactSHA256, sourceHash: artifact.source.sourceHash }
    pins[key] = pin; builds[key] = artifact
  }
  if (expectedPins) compareMap(pins, expectedPins, 'original artifact pin changed')
  const browser = builds.browser || current
  return { pins, builds, current, sourceFiles: browser.source.files }
}

async function verifyAgentProvenance(d, resources, seal, deps, { initial, stored = null }) {
  const profile = tunnelFixtureProfile(d.fixture || 'tunnel/v1')
  const keys = profile.components.filter(key => key.startsWith('agent-'))
  let commands = []
  try {
    commands = JSON.parse(await readTunnelPrivate(join(d.root, 'private/tunnel/commands.json')))
  } catch (error) {
    if (error?.code === 'ENOENT') fail('original agent registration provenance unknown')
    throw error
  }
  if (!Array.isArray(commands)) fail('original agent journal unavailable')
  if (!d.tunnel?.registrations || typeof d.tunnel.registrations !== 'object' || !d.tunnel?.startedAgents || typeof d.tunnel.startedAgents !== 'object') fail('original agent registration provenance unknown')
  const agents = {}
  for (const key of keys) {
    const ref = d.tunnel.containers.find(item => item.key === key)
    const registration = d.tunnel.registrations[key], started = d.tunnel.startedAgents[key]
    if (!ref || !registration || !started) fail('original agent registration provenance unknown')
    if (registration.instanceId !== d.instanceId || registration.allocationId !== d.allocationId || registration.component !== key || registration.containerId !== ref.id || !registration.credential) fail('original agent registration provenance mismatch')
    if (!['agent-a','agent-b'].includes(key) || !isUuid(started.agentId)) fail('original agent startup provenance invalid')
    const credential = await deps.credentialSealImpl(d, key)
    if (!credential) fail('original registered credential missing')
    if (!exact(registration.credential, credential) || started.agentId !== credential.agentId || started.generation !== credential.generation) fail('credential lacks original registration provenance')
    if (seal.agents && Object.hasOwn(seal.agents, key)) {
      const pinned = seal.agents[key]
      if (!pinned || pinned.started !== true || !exact(pinned.credential, credential)) fail('sealed agent credential differs from original registration')
    }
    const registerEntry = commands.find(entry => entry?.component === key && entry.exit === 0 && exact(entry.command, registrationCommand(credential.agentId, d.tunnel.origins.control)))
    if (!registerEntry || !/^[a-f0-9]{64}$/.test(registerEntry.outputSHA256 || '')) fail('original successful agent registration journal missing')
    if (initial) {
      let marker = true
      try { await resources.exec(ref, ['test','-e','/tmp/start-agent']) } catch (error) { if (error.exitCode !== 1) throw error; marker = false }
      if (marker !== true) fail('original started agent marker missing')
      const sql = "SELECT a.generation||':'||a.credential_hash FROM starter_tunnel_agents a JOIN starter_tunnel_sites s ON s.id=a.site_id AND s.tenant_id=a.tenant_id AND s.owner_id=a.owner_id WHERE a.id='" + credential.agentId + "' AND a.enabled=true AND a.deleted=false AND s.enabled=true AND s.deleted=false;"
      const actual = (await resources.exec(d.tunnel.containers.find(item => item.key === 'pg-control'), ['psql','-X','-U','operator','-d','business','-At','-v','ON_ERROR_STOP=1'], { input: sql })).toString().trim()
      if (actual !== String(credential.generation) + ':' + credential.credentialHash) fail('original registered credential not accepted by control')
    }
    const pin = { component: key, containerId: ref.id, registration: clone(registration), started: clone(started), credential: clone(credential), registerEntry: { id: registerEntry.id, outputSHA256: registerEntry.outputSHA256 } }
    const prior = stored?.[key]
    if (prior && !exact(prior, pin)) fail('original agent registration proof changed')
    agents[key] = pin
  }
  if (stored) compareMap(agents, stored, 'original agent registration proof inventory changed')
  return agents
}

function containerLabels(actual) {
  const labels = actual.Config?.Labels || {}
  return { task: labels.task, purpose: labels.purpose, 'starter.manager': labels['starter.manager'], 'starter.allocation': labels['starter.allocation'], 'starter.instance': labels['starter.instance'] }
}

function stopSignalRecipe(actual) {
  const raw = actual?.Config?.StopSignal
  if (raw === undefined || raw === null || raw === '') return { raw: '', effective: 'SIGTERM', explicit: false }
  if (typeof raw !== 'string' || raw.length > 64 || /\s/.test(raw)) fail('actual StopSignal recipe invalid')
  return { raw, effective: raw, explicit: true }
}

function storedStopSignal(entry) {
  if (entry.stopSignalRecipe) return entry.stopSignalRecipe
  const raw = typeof entry.stopSignalRaw === 'string' ? entry.stopSignalRaw : ''
  const effective = typeof entry.stopSignal === 'string' && entry.stopSignal ? entry.stopSignal : raw || 'SIGTERM'
  const explicit = typeof entry.stopSignalExplicit === 'boolean' ? entry.stopSignalExplicit : Boolean(raw)
  return { raw, effective, explicit }
}

export function verifyEndpointIdentity(entry, ref, actual, endpoints) {
  const expected = entry.endpoints || []
  const current = Array.isArray(endpoints) ? endpoints : []
  if (current.length !== expected.length || current.length !== (ref.expectedNetworks || []).length) fail('owned component endpoints changed')
  const expectedIds = expected.map(item => item.networkId)
  if (new Set(expectedIds).size !== expectedIds.length || expectedIds.some(id => !(ref.expectedNetworks || []).includes(id))) fail('owned component endpoints changed')
  for (const item of expected) {
    const found = current.find(value => value.networkId === item.networkId)
    if (!found || found.ipv6 !== null || item.ipv6 !== null) fail('owned component endpoints changed')
    if (ref.networkAddresses?.[item.networkId] !== item.ipv4) fail('owned component fixed endpoint changed')
    if (actual.State?.Running) {
      if (found.ipv4 !== item.ipv4) fail('owned component endpoints changed')
    } else {
      // Docker keys NetworkSettings.Networks by network name, not network ID;
      // locate the exact configured network by its independent NetworkID value
      // and require exactly one match (never fall back to keys or guessed IPs).
      const matches = Object.values(actual.NetworkSettings?.Networks || {}).filter(network => network?.NetworkID === item.networkId)
      if (matches.length !== 1) fail('owned component fixed endpoint changed')
      const configured = matches[0]?.IPAMConfig?.IPv4Address
      if (configured !== item.ipv4) fail('owned component fixed endpoint changed')
      if (found.ipv4 !== '' && found.ipv4 !== item.ipv4) fail('owned component endpoints changed')
    }
  }
  if (current.some(item => !expectedIds.includes(item.networkId))) fail('owned component endpoints changed')
}

function refSnapshot(ref) {
  return {
    key: ref.key, id: ref.id, name: ref.name, task: ref.task, managerId: ref.managerId, allocationId: ref.allocationId,
    buildId: ref.buildId, sourceHash: ref.sourceHash,
    expectedNetworks: clone(ref.expectedNetworks || []), networkAddresses: clone(ref.networkAddresses || {}),
    recipe: clone(ref.recipe)
  }
}

function networkSnapshot(net) { return { key: net.key, id: net.id, name: net.name, subnet: net.subnet } }

function pgDataDirectory(d, entry) {
  const binding = entry.preflight.bindings?.find(item => item.target === '/var/lib/postgresql/data')
  if (!binding || !/^(pg-control|pg-a|pg-b)$/.test(entry.key)) return null
  const expected = join(d.root, 'private/tunnel-data', entry.key)
  if (binding.source !== expected) fail('retained PG data directory binding changed')
  return expected
}

async function verifyInspectContainer(resources, d, entry, materials, { allowStopped }) {
  const currentRef = d.tunnel.containers.filter(ref => ref.key === entry.key)
  if (currentRef.length !== 1 || !exact(refSnapshot(currentRef[0]), entry.ref)) fail('retained component ownership/recipe changed')
  const ref = currentRef[0]
  const actual = await resources.inspectContainer(ref, { allowAbsent: true })
  if (!actual) fail('owned component container missing; fail closed')
  if (actual.Id !== entry.containerId) fail('owned component full ID changed')
  if (!exact(containerLabels(actual), entry.labels)) fail('owned component labels changed')
  if (!exact(stopSignalRecipe(actual), storedStopSignal(entry)) || actual.Image !== entry.image || actual.Config?.Image !== entry.configImage) fail('owned component StopSignal/image changed')
  if (!actual.State || actual.State.StartedAt !== entry.startedAt) fail('owned component start identity changed')
  if (!actual.State.Running) {
    if (!allowStopped) fail('retained component not running')
    if (actual.State.Pid && actual.State.Pid !== entry.pid) fail('stopped owned component PID identity changed')
  } else {
    if (actual.State.Pid !== entry.pid) fail('running owned component PID changed')
    const identity = await resources.identity(ref, entry.identityPhase, { record: false })
    if (!exact(identity, entry.identity)) fail('running owned component live identity changed')
  }
  const endpoints = await resources.endpoints(ref, { allowStopped: true })
  verifyEndpointIdentity(entry, ref, actual, endpoints)
  await materials.boundary.retained(entry.key, actual, entry.preflight)
  return { ref, actual }
}

async function validateRetirement(d, journal, deps, { initial }) {
  const { seal, config, hashes } = await originalConfiguration(d)
  if (journal) compareMap(hashes, journal.originalHashes, 'original retained receipts changed after retirement intent')
  if (journal && (d.tunnel?.lifecycleSHA256 !== journal.originalHashes.lifecycleSHA256 || d.tunnel?.materialsSHA256 !== journal.originalHashes.materialsSHA256 || d.tunnel?.runtimeSourcesSHA256 !== journal.originalHashes.runtimeSourcesSHA256 || d.tunnel?.operatorConfigSHA256 !== journal.originalHashes.operatorConfigSHA256)) fail('retained hash projection changed')
  const artifacts = await loadOriginalArtifacts(d, journal?.artifactPins || null, deps)
  const proofList = journal ? Object.values(journal.preflights) : d.tunnel.preflights
  if (!Array.isArray(proofList)) fail('original preflight proof missing')
  const profile = tunnelFixtureProfile(d.fixture || 'tunnel/v1')
  if (!exact([...d.tunnel.containers.map(ref => ref.key)].sort(), [...profile.components].sort())) fail('retained active component inventory changed')
  const proofs = {}
  for (const component of profile.components) {
    const matches = proofList.filter(proof => proof?.component === component && proof.status === 'passed-before-start')
    if (matches.length !== 1) fail('original preflight proof missing or duplicated')
    proofs[component] = clone(matches[0])
  }
  if (journal) {
    compareMap(proofs, journal.preflights, 'original preflight proof changed after retirement intent', isDeepStrictEqual)
    for (const component of profile.components) {
      const entries = journal.containers.filter(entry => entry.key === component)
      if (entries.length !== 1) fail('retained component inventory invalid')
      if (!isDeepStrictEqual(entries[0].preflight, proofs[component])) fail('original preflight proof changed after retirement intent')
    }
  }
  let collectedPins
  const materials = await deps.materialsFactory(d).restore({
    historicalSource: true,
    preflights: Object.values(proofs),
    sourceFiles: artifacts.sourceFiles,
    sourcePins: journal?.sourcePins || null,
    onSourcePins: pins => { collectedPins = pins }
  })
  if (!collectedPins || typeof collectedPins !== 'object' || !Object.keys(collectedPins).length) fail('original source material proof missing')
  if (journal) compareMap(collectedPins, journal.sourcePins, 'original source material proof changed after retirement intent')
  const resources = deps.resourcesFactory(d.manager, d)
  resources.materials = materials
  const networks = []
  for (const key of d.tunnel.networks.map(net => net.key).sort()) {
    const matches = d.tunnel.networks.filter(net => net.key === key)
    if (matches.length !== 1) fail('retained network inventory invalid')
    const net = matches[0]
    await resources.inspectNetwork(net)
    networks.push(networkSnapshot(net))
  }
  if (journal && !exact(networks, journal.networks)) fail('original network proof changed after retirement intent')
  for (const [component, pin] of Object.entries(seal.directories || {})) {
    if (!componentKeys.has(component)) fail('unknown retained directory component')
    const actual = await directorySeal(join(d.root, 'private/tunnel-data', component))
    if (!exact(actual, pin)) fail('retained mutable directory replaced')
    if (journal && !exact(actual, journal.directories[component])) fail('retained directory proof changed after retirement intent')
  }
  if (journal) compareMap(seal.directories, journal.directories, 'original directory seal changed')
  const agents = await verifyAgentProvenance(d, resources, seal, deps, { initial, stored: journal?.agents || null })
  const entries = []
  const actuals = {}
  const order = journal?.containers.map(entry => entry.key) || d.tunnel.containers.map(ref => ref.key)
  if (!exact([...order].sort(), [...profile.components].sort()) || new Set(order).size !== order.length) fail('retained component order inventory invalid')
  for (const key of order) {
    const ref = d.tunnel.containers.find(item => item.key === key)
    let entry = journal?.containers.find(item => item.key === key)
    let actual
    if (entry) {
      const inspected = await verifyInspectContainer(resources, d, entry, materials, { allowStopped: true })
      actual = inspected.actual; ref && (entry.ref && exact(refSnapshot(ref), entry.ref) || fail('retained component ownership/recipe changed'))
    } else {
      actual = await resources.inspectContainer(ref)
      if (!actual || !actual.State?.Running) fail('retained component not running at initial preflight')
      const endpoints = (await resources.endpoints(ref, { allowStopped: false })).map(value => clone(value)).sort((a, b) => a.networkId.localeCompare(b.networkId))
      const identityPhase = ref.key === 'browser' ? 'ready' : 'started'
      const identity = await resources.identity(ref, identityPhase, { record: false })
      await materials.boundary.retained(ref.key, actual, proofs[ref.key])
      const signal = stopSignalRecipe(actual)
      entry = {
        key: ref.key, containerId: actual.Id, ref: refSnapshot(ref), labels: containerLabels(actual),
        startedAt: actual.State.StartedAt, pid: actual.State.Pid,
        stopSignalRaw: signal.raw, stopSignal: signal.effective, stopSignalExplicit: signal.explicit, stopSignalRecipe: signal,
        image: actual.Image, configImage: actual.Config?.Image,
        identityPhase, identity, endpoints, preflight: clone(proofs[ref.key])
      }
    }
    entries.push(entry); actuals[key] = actual
  }
  await resources.published(d.tunnel.containers.find(ref => ref.key === 'front'), '8443/tcp', d.slot, { allowStopped: !initial })
  await resources.published(d.tunnel.containers.find(ref => ref.key === 'browser'), '9223/tcp', d.slot + 200, { allowStopped: !initial })
  let databases
  if (initial) {
    databases = await deps.liveDatabases(resources, d, config, artifacts.current)
    if (!databases.control || !databases.a || !databases.b) fail('initial retained database proof incomplete')
    for (const key of ['control','a','b']) {
      if (databases[key].systemIdentifier !== seal.databases?.[key]?.systemIdentifier || databases[key].objectIdentity !== seal.databases?.[key]?.objectIdentity || databases[key].ledgerSHA256 !== seal.databases?.[key]?.ledgerSHA256 || databases[key].grantsChecked !== true) fail('initial retained database proof differs from original seal')
    }
  } else {
    databases = journal.databases
    if (!databases || !databases.control || !databases.a || !databases.b) fail('retirement journal database proof missing')
  }
  return { seal, config, hashes, artifacts, materials, resources, networks, directories: clone(seal.directories), agents, entries, actuals, databases, sourcePins: collectedPins }
}

function pendingResult(journal) {
  return { format: retirementFormat, status: 'retirement-pending', operationId: journal.operationId, state: 'retiring', nextAction: retirementSummary(journal).nextAction, pending: clone(journal.pending) }
}

function completedResult(journal) {
  return {
    format: retirementFormat, status: 'retired-stopped', operationId: journal.operationId, state: 'retired-stopped',
    source: journal.source, buildId: journal.buildId, exactContainerIds: journal.containers.map(entry => entry.containerId),
    realmProof: 'not-observed', postStopLogicalRestoreVerified: false,
    nextAction: 'retained retired-stopped; no normal lifecycle actions through retire-stop'
  }
}

async function initializeIntent(deps, d) {
  const validated = await validateRetirement(d, null, deps, { initial: true })
  const operationId = uuid()
  const journal = {
    format: retirementFormat, operationId, state: 'stopping', createdAt: new Date().toISOString(),
    instanceId: d.instanceId, allocationId: d.allocationId, managerId: d.managerId, task: d.task, root: d.root,
    source: clone(d.source), buildId: d.build.buildId,
    originalHashes: clone(validated.hashes), artifactPins: clone(validated.artifacts.pins),
    directories: clone(validated.directories), preflights: clone(Object.fromEntries(validated.entries.map(entry => [entry.key, entry.preflight]))),
    sourcePins: clone(validated.sourcePins || {}),
    containers: clone(validated.entries), networks: clone(validated.networks), agents: clone(validated.agents), databases: clone(validated.databases),
    realmProof: 'not-observed', postStopLogicalRestoreVerified: false,
    referencedBuildIds: referencedBuildIds(d), progress: {}, pending: null,
    stopPolicy: { command: 'docker stop --time -1', escalation: 'none', waitMs: deps.waitMs, cancelGraceMs: deps.cancelGraceMs }
  }
  return { journal, validated }
}

async function verifyConformance(deps, d, journal) {
  const validated = await validateRetirement(d, journal, deps, { initial: false })
  return validated
}

async function stopOne(deps, resources, ref, entry) {
  return deps.stopContainer(resources, ref, { waitMs: deps.waitMs, cancelGraceMs: deps.cancelGraceMs, spawnImpl: deps.spawnImpl })
}

async function finalizeCompleted(manager, d, journal, validated, deps) {
  const allStopped = validated.entries.every(entry => validated.actuals[entry.key] && validated.actuals[entry.key].State.Running === false && validated.actuals[entry.key].Id === entry.containerId)
  if (!allStopped) fail('retirement finalization requires every exact owned component stopped')
  for (const entry of validated.entries) {
    const dir = pgDataDirectory(d, entry)
    if (!dir) continue
    const version = await fs.lstat(join(dir, 'PG_VERSION')).catch(() => null)
    const control = await fs.lstat(join(dir, 'global/pg_control')).catch(() => null)
    if (!version || !version.isFile() || version.isSymbolicLink() || version.size < 1 || !control || !control.isFile() || control.isSymbolicLink() || control.size < 1) fail('retained PG marker files missing')
  }
  const next = {
    ...journal, state: 'completed', completedAt: new Date().toISOString(), pending: null,
    postStop: {
      containersStopped: true, exactFullIdsPreserved: true, mountsRecipesLabelsRetained: true,
      networksRetained: true, dataDirectoriesRetained: true, pgMarkerFilesPresent: true,
      postStopLogicalRestoreVerified: false, realmProof: 'not-observed',
      note: 'graceful database shutdown may write WAL/control; logical row restore is not claimed'
    }
  }
  for (const entry of validated.entries) {
    if (!next.progress[entry.key]) next.progress[entry.key] = { status: 'stopped', containerId: entry.containerId, startedAt: entry.startedAt, finishedAt: validated.actuals[entry.key].State.FinishedAt || null }
  }
  await writeRetirementJournal(d, next)
  await projectRetirement(manager, d, next)
  return next
}

export async function retireStopTunnel(manager, d, { operation = null, deps = {} } = {}) {
  const opt = {
    loadArtifactImpl: deps.loadArtifactImpl || loadArtifact,
    materialsFactory: deps.materialsFactory || (x => new TunnelMaterials(x)),
    resourcesFactory: deps.resourcesFactory || ((m, x) => new TunnelResources(m, x)),
    liveDatabases: deps.liveDatabases || liveTunnelDatabases,
    credentialSealImpl: deps.credentialSealImpl || credentialSeal,
    stopContainer: deps.stopContainer || stopContainerWithoutEscalation,
    spawnImpl: deps.spawnImpl || spawn,
    waitMs: Number.isSafeInteger(deps.waitMs) && deps.waitMs > 0 ? deps.waitMs : 15000,
    cancelGraceMs: Number.isSafeInteger(deps.cancelGraceMs) && deps.cancelGraceMs > 0 ? deps.cancelGraceMs : 1000
  }
  if (!d || d.targetKind !== 'tunnel-topology' || !d.tunnel || typeof d.tunnel !== 'object') fail('retirement requires exact finite tunnel topology')
  if (!isUuid(d.instanceId) || !isUuid(d.allocationId) || !d.tunnel) fail('retirement exact owned allocation required')
  if (!['ready','retiring','retirement-blocked','retired-stopped'].includes(d.state)) fail('retirement owned state unavailable')
  requireFixtureOwner(d.tunnel.runtimeOwner)
  let journal = await readRetirementJournal(d)
  let validated
  if (!journal) {
    if (operation) fail('retirement-operation-not-found')
    if (d.state !== 'ready' || d.cleanupJournal || d.tunnel?.retirement) fail('retirement-ready-owned-root required')
    if (!d.tunnel?.registrations || !d.tunnel?.startedAgents) fail('registration-provenance-unknown')
    const initialized = await initializeIntent(opt, d)
    journal = initialized.journal; validated = initialized.validated
    // Keep source pins from the actual restore callback on the intent.
    if (!Object.keys(journal.sourcePins).length) fail('original source material proof missing')
    await writeRetirementJournal(d, journal)
    await projectRetirement(manager, d, journal)
  } else {
    if (!operation || operation !== journal.operationId) {
      const error = new Error('retirement in progress; explicit same operation required')
      error.retirementOperation = journal.operationId
      throw error
    }
    if (journal.state === 'blocked') fail('retirement-blocked; explicit review required')
    validated = await verifyConformance(opt, d, journal)
    if (journal.state === 'completed') {
      await writeRetirementJournal(d, journal)
      await projectRetirement(manager, d, journal)
      return completedResult(journal)
    }
  }
  // Stop in reverse original order, revalidating static/process identity each step.
  const ordered = [...journal.containers].reverse()
  for (const entry of ordered) {
    const inspected = await verifyInspectContainer(validated.resources, d, entry, validated.materials, { allowStopped: true })
    if (!inspected.actual.State.Running) {
      if (!journal.progress[entry.key]) {
        journal.progress[entry.key] = { status: 'stopped', containerId: entry.containerId, startedAt: entry.startedAt, finishedAt: inspected.actual.State.FinishedAt || null, reconciled: true }
        await writeRetirementJournal(d, journal)
      }
      continue
    }
    const stop = await stopOne(opt, validated.resources, inspected.ref, entry)
    const post = await verifyInspectContainer(validated.resources, d, entry, validated.materials, { allowStopped: true })
    if (!post.actual.State.Running) {
      journal.progress[entry.key] = { status: 'stopped', containerId: entry.containerId, startedAt: entry.startedAt, finishedAt: post.actual.State.FinishedAt || null, stopCancelled: Boolean(stop.cancelled), stopSignals: stop.signalsSent || [] }
      journal.pending = null
      await writeRetirementJournal(d, journal)
      continue
    }
    journal.pending = { component: entry.key, containerId: entry.containerId, waitMs: opt.waitMs, cancelled: Boolean(stop.cancelled), signalsSent: stop.signalsSent || [], classification: 'non-escalating stop pending; explicit same-operation resume required' }
    await writeRetirementJournal(d, journal)
    await projectRetirement(manager, d, journal)
    return pendingResult(journal)
  }
  const completeValidated = await verifyConformance(opt, d, journal)
  const completed = await finalizeCompleted(manager, d, journal, completeValidated, opt)
  return completedResult(completed)
}

export async function stopContainerWithoutEscalation(resources, ref, { waitMs = 15000, cancelGraceMs = 1000, spawnImpl = spawn } = {}) {
  // Docker/Moby defines a negative stop timeout as no timeout/no forceful
  // termination; only the configured container StopSignal is sent. On our
  // finite client deadline we signal the local docker CLI child (SIGINT, then
  // bounded SIGTERM/SIGKILL to join that client process). We never send a
  // container kill and never fall back to docker kill or a positive timeout.
  const before = await resources.inspectContainer(ref, { allowAbsent: true })
  if (!before) fail('owned component container missing before stop')
  if (!before.State?.Running) return { status: 'stopped', alreadyStopped: true, cancelled: false, signalsSent: [] }
  const signal = stopSignalRecipe(before)
  if (!Number.isSafeInteger(waitMs) || waitMs < 1 || waitMs > 300000 || !Number.isSafeInteger(cancelGraceMs) || cancelGraceMs < 1 || cancelGraceMs > 5000) fail('retirement stop wait bounds invalid')
  let child
  try {
    child = spawnImpl('docker', ['stop', '--time', '-1', ref.id], { stdio: ['ignore', 'ignore', 'ignore'], shell: false })
  } catch { fail('retirement stop command unavailable') }
  if (!child || typeof child.once !== 'function' || typeof child.kill !== 'function') fail('retirement stop command unavailable')
  let spawnError = null, timedOut = false, signalsSent = []
  await new Promise((resolve, reject) => {
    let settled = false, waitTimer, cancelTimer, killTimer
    const cleanup = () => { clearTimeout(waitTimer); clearTimeout(cancelTimer); clearTimeout(killTimer); child.removeListener?.('error', onError); child.removeListener?.('close', onClose) }
    const done = () => { if (settled) return; settled = true; cleanup(); resolve() }
    const onError = error => { spawnError = error; done() }
    const onClose = () => done()
    child.once('error', onError)
    child.once('close', onClose)
    waitTimer = setTimeout(() => {
      timedOut = true
      try { child.kill('SIGINT'); signalsSent.push('SIGINT') } catch {}
      cancelTimer = setTimeout(() => {
        try { child.kill('SIGTERM'); signalsSent.push('SIGTERM') } catch {}
        killTimer = setTimeout(() => {
          try { child.kill('SIGKILL'); signalsSent.push('SIGKILL') } catch {}
        }, cancelGraceMs)
      }, cancelGraceMs)
    }, waitMs)
  })
  if (spawnError) {
    const current = await resources.inspectContainer(ref, { allowAbsent: true })
    if (!current) fail('owned component container disappeared during stop')
    if (current.State.Running) return { status: 'pending', cancelled: true, signalsSent, waitMs, cancelGraceMs, classification: 'stop-client-error-pending' }
    return { status: 'stopped', cancelled: true, signalsSent, waitMs, cancelGraceMs }
  }
  const after = await resources.inspectContainer(ref, { allowAbsent: true })
  if (!after) fail('owned component container disappeared during stop')
  if (!after.State.Running) {
    if (before.State.StartedAt !== after.State.StartedAt) fail('owned component start identity changed during stop')
    return { status: 'stopped', cancelled: false, timedOut, signalsSent, waitMs, cancelGraceMs }
  }
  return { status: 'pending', cancelled: timedOut, timedOut, signalsSent, waitMs, cancelGraceMs, classification: 'non-escalating-stop-pending' }
}
