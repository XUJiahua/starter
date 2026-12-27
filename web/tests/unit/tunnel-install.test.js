import test from 'node:test'
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { spawnSync } from 'node:child_process'
import { enrollmentCode, installAgentCommands, matchesIssuance, registerAgentCommand } from '../../src/starter/tunnel-install.js'

const id = '22222222-2222-4222-8222-222222222222'
const file = 'non-executable test bytes'
const sha256 = createHash('sha256').update(file).digest('hex')
const prep = (goarch, goos = 'linux') => ({ build: { goos, goarch }, artifact: { sha256 } })

test('only an exact Agent, digest and supported Linux build produce shell commands', () => {
  for (const bad of [null, prep('386'), prep('arm64', 'darwin'), prep('amd64\ntrue'),
    { ...prep('arm64'), artifact: { sha256: sha256 + "'; true" } }]) assert.equal(installAgentCommands(id, bad), '')
  for (const bad of [undefined, '00000000-0000-0000-0000-000000000000', id + ' $(true)', [id]]) {
    assert.equal(installAgentCommands(bad, prep('arm64')), '')
  }
})

test('the copied command checks kernel, package architecture and actual digest before any privileged step', t => {
  const cwd = mkdtempSync(join(tmpdir(), 'starter-install-'))
  t.after(() => rmSync(cwd, { recursive: true, force: true }))
  const stub = (name, script) => writeFileSync(join(cwd, name), '#!/bin/sh\n' + script + '\n', { mode: 0o700 })
  stub('sudo', 'echo "$2"; exit "$STUB_RESULT"')
  stub('uname', 'echo "$MACHINE"')
  stub('dpkg', 'echo "$ARCH"')
  for (const [arch, machine] of [['amd64', 'Linux x86_64'], ['arm64', 'Linux aarch64']]) {
    const command = installAgentCommands(id, prep(arch))
    const run = (env = {}, bytes = file) => {
      writeFileSync(join(cwd, 'starteredge'), bytes, { mode: 0o600 })
      return spawnSync('/bin/sh', ['-c', command], { cwd, encoding: 'utf8',
        env: { PATH: cwd + ':' + process.env.PATH, MACHINE: machine, ARCH: arch, STUB_RESULT: '0', ...env } })
    }
    for (const bad of [run({ MACHINE: 'Linux other' }), run({ ARCH: 'other' }), run({}, file + 'changed')]) {
      assert.notEqual(bad.status, 0)
      assert.doesNotMatch(bad.stdout, /service-/)
    }
    const failed = run({ STUB_RESULT: '7' })
    assert.equal(failed.status, 7)
    assert.doesNotMatch(failed.stdout, /service-status/)
    const ok = run()
    assert.equal(ok.status, 0, ok.stderr)
    assert.match(ok.stdout, /service-install\nservice-status\n$/)
  }
})

const issued = {
  agentId: id, siteId: '33333333-3333-4333-8333-333333333333', tenantId: 'tenant-A',
  controlOrigin: 'https://[2001:db8::1]:8443', version: 4, generation: 2,
  token: 'A'.repeat(43), expiresAt: '2030-01-02T03:04:05Z'
}

test('registration uses a shell-safe origin and leaves the one-time code out of both commands', () => {
  const payload = enrollmentCode({ ...issued, untrusted: 'never forward' })
  assert.match(payload, /^se1\.[A-Za-z0-9_-]{1,2044}$/)
  assert.deepEqual(JSON.parse(Buffer.from(payload.slice(4), 'base64url')), issued)
  for (const service of [true, false]) {
    const command = registerAgentCommand(issued, service)
    const prefix = service ? 'sudo ./starteredge service-register' : './starteredge register'
    assert.equal(command, `${prefix} -instance ${id} -control-origin '${issued.controlOrigin}'`)
    assert.ok(!command.includes(issued.token) && !command.includes(payload))
  }
  for (const value of ['http://console.test', 'https://console.test:443', 'https://console.test:0', 'https://example.test/', "https://a'$(id)", 'https://foo\nbar', 'https://[::1]#', 'https://-bad.host', 'https://host..name']) {
    const bad = { ...issued, controlOrigin: value }
    assert.equal(registerAgentCommand(bad, true), '')
    assert.equal(enrollmentCode(bad), '')
  }
  for (const bad of [{ agentId: id + ' ' }, { siteId: 'x' }, { generation: 0 }, { version: 1.1 }, { token: 'B'.repeat(43) }, { tenantId: 'α' }, { expiresAt: null }]) {
    assert.equal(enrollmentCode({ ...issued, ...bad }), '')
  }
})

test('only an issuance for the selected tenant, site, Agent, version and approved origin can be displayed', () => {
  const selection = { ...issued, version: 3 }
  assert.ok(matchesIssuance(issued, selection))
  for (const change of [{ tenantId: 'other' }, { agentId: issued.siteId }, { siteId: id }, { version: 5 }, { controlOrigin: 'https://other.test' }]) {
    assert.ok(!matchesIssuance({ ...issued, ...change }, selection))
  }
})
