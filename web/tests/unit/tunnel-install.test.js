import test from 'node:test'
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { spawnSync } from 'node:child_process'
import { installAgentCommands } from '../../src/starter/tunnel-install.js'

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
