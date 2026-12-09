import test from 'node:test'
import assert from 'node:assert/strict'
import { formatListTime } from '../../src/starter/format.js'

test('list time is relative within a day and a date after that; invalid values stay null', () => {
  const now = Date.parse('2026-12-09T12:00:00Z')
  assert.equal(formatListTime('2026-12-09T11:58:00Z', 'en-US', now, 'UTC'), '2 minutes ago')
  assert.equal(formatListTime('2026-12-09T09:00:00Z', 'en-US', now, 'UTC'), '3 hours ago')
  assert.equal(formatListTime('2026-12-01T09:00:00Z', 'en-US', now, 'UTC'), 'Dec 1, 2026')
  assert.equal(formatListTime('2026-12-09T09:00:00Z', 'zh-CN', now, 'UTC'), '3小时前')
  for (const bad of ['', 'yesterday', '2026-12-09', null]) assert.equal(formatListTime(bad, 'en-US', now, 'UTC'), null)
})
