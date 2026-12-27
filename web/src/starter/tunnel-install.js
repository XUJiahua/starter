// Every value below is copied into a shell on the Agent host.
export function validAgentId(id) {
  return typeof id === 'string' && /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(id) && id !== '00000000-0000-0000-0000-000000000000'
}

export function installAgentCommands(id, preparation) {
  const arch = preparation?.build?.goarch, sha = preparation?.artifact?.sha256
  if (!validAgentId(id) || preparation?.build?.goos !== 'linux' || !['amd64', 'arm64'].includes(arch) ||
      typeof sha !== 'string' || !/^[a-f0-9]{64}$/.test(sha)) return ''
  const machine = arch === 'arm64' ? 'aarch64' : 'x86_64'
  return `(
  set -eu
  test "$(uname -sm)" = "Linux ${machine}"
  test "$(dpkg --print-architecture)" = "${arch}"
  printf '%s  %s\\n' '${sha}' './starteredge' | sha256sum --check -
  chmod 0755 ./starteredge
  sudo ./starteredge service-install -instance ${id} -version 0 -config "$(pwd)/starteredge-config-${id}.json" -binary-sha256 ${sha} -approve-local-acl
  sudo ./starteredge service-status -instance ${id}
)`
}

// This origin goes into a shell command. Only accept the exact HTTPS origin
// emitted by the control plane, including bracketed IPv6 and non-default ports.
export function registerAgentCommand({ agentId, controlOrigin }, service) {
  if (!validAgentId(agentId) || typeof controlOrigin !== 'string' ||
      !/^https:\/\/(?:[a-z0-9.-]+|\[[a-f0-9:]+\])(?::[0-9]+)?$/.test(controlOrigin) ||
      !URL.canParse(controlOrigin) || new URL(controlOrigin).origin !== controlOrigin) return ''
  const host = new URL(controlOrigin).hostname
  if (controlOrigin.endsWith(':0') || (!host.startsWith('[') && (host.length > 253 ||
      host.split('.').some(label => !label || label.length > 63 || label.startsWith('-') || label.endsWith('-'))))) return ''
  const command = service ? 'sudo ./starteredge service-register' : './starteredge register'
  return `${command} -instance ${agentId} -control-origin '${controlOrigin}'`
}

// Disabling a site preserves credentials. Disabling an Agent revokes them.
// Keep a known block in place until the saved setup and live reads agree.
export function registrationBlock({ site, agent, status, record }) {
  if (site?.enabled === false || record?.siteEnabled === false || status?.state === 'site_disabled') return 'tunnel.enroll.siteDisabled'
  if (agent?.enabled === false || record?.agentEnabled === false || status?.state === 'disabled') return 'tunnel.enroll.agentDisabled'
  return ''
}

export function matchesIssuance(material, { tenantId, siteId, agentId, version, controlOrigin }) {
  return !!material && material.tenantId === tenantId && material.siteId === siteId &&
    material.agentId === agentId && material.version === version + 1 &&
    (controlOrigin === undefined || material.controlOrigin === controlOrigin) &&
    !!registerAgentCommand(material, false)
}

export function enrollmentCode(material) {
  const { controlOrigin, tenantId, siteId, agentId, generation, version, expiresAt, token } = material
  if (!registerAgentCommand(material, false) || !validAgentId(siteId) || typeof tenantId !== 'string' || !/^[a-zA-Z0-9][a-zA-Z0-9_-]{0,99}$/.test(tenantId) ||
      !Number.isSafeInteger(generation) || generation < 1 || !Number.isSafeInteger(version) || version < 1 ||
      typeof token !== 'string' || !/^[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/.test(token) || typeof expiresAt !== 'string' || !Number.isFinite(Date.parse(expiresAt))) return ''
  const bytes = new TextEncoder().encode(JSON.stringify({ controlOrigin, tenantId, siteId, agentId, generation, version, expiresAt, token }))
  if (bytes.length > 1533) return ''
  const encoded = btoa(String.fromCharCode(...bytes)).replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, '')
  return `se1.${encoded}`
}
