import test from 'node:test'
import assert from 'node:assert/strict'
import { messages } from '../../src/starter/locales/messages.js'
import { checkStage, domainSteps, slugError, tunnelActivation } from '../../src/starter/tunnel-domain.js'

test('ingress stages report only observed successes with localized recovery guidance', () => {
  const matrix = {
    '': '----', local: '----', dns: 'x---', unsafe: 'x---', connect: 'v-x-',
    tls: 'vx--', route: 'vvx-', instance: 'vvvx', passed: 'vvvv'
  }
  for (const [result, summary] of Object.entries(matrix)) {
    const states = domainSteps.map((_, i) => checkStage(result, i))
    assert.equal(states.map(state => ({ pending: '-', failed: 'x', passed: 'v' })[state]).join(''), summary)
    for (const locale of Object.values(messages)) {
      for (const key of [...states, ...domainSteps]) assert.ok(locale['identity.modules.' + key], key)
      if (result && result !== 'passed') assert.ok(locale['identity.modules.fix.' + result], result)
    }
  }
})

test('only known slug errors become messages in both languages', () => {
  for (const tunnelCode of ['slug_invalid', 'slug_console', 'slug_reserved', 'slug_taken', 'slug_cooling']) {
    const key = slugError({ response: { data: { tunnelCode } } })
    for (const locale of Object.values(messages)) assert.ok(locale[key], key)
  }
  assert.equal(slugError({ response: { data: { tunnelCode: 'constructor' } } }), '')
  assert.equal(slugError({}), '')
})

test('saved mode, running state and activation prerequisites are independent', () => {
  const row = { enabled: true, running: true, managementOnly: true }
  assert.deepEqual(tunnelActivation(row, 'passed'), { ready: true, management: false, status: 'management' })
  assert.equal(tunnelActivation({ ...row, running: false }, 'passed').status, 'stopped')
  assert.deepEqual(tunnelActivation({ noAgentBuild: true }, 'passed'), { ready: false, management: true, status: 'disabled' })
  assert.deepEqual(tunnelActivation({ noAgentBuild: true, catalog: true }, ''), { ready: false, management: false, status: 'disabled' })
  assert.deepEqual(tunnelActivation({ localConsole: true, catalog: true }, ''), { ready: false, management: false, status: 'disabled' })
  assert.equal(tunnelActivation({ localConsole: true, noAgentBuild: true }, 'local').management, true)
  assert.equal(tunnelActivation({}, '').management, false)
  assert.equal(tunnelActivation({}, 'tls').management, true)
  for (const locale of Object.values(messages)) {
    assert.match(locale['tunnel.slug.created'], /\{host\}/)
    assert.ok(locale['identity.error.domain_no_agent'])
  }
})
