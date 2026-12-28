import test from 'node:test'
import assert from 'node:assert/strict'
import { hasRoleReference, isOpaqueName, roleTitle, shortReference } from '../../src/starter/identifiers.js'

const id = '01234567-89ab-cdef-1234-567890abcdef'

test('only whole machine-shaped names use a summary', () => {
  for (const value of [id, 'gva:' + id, id.toUpperCase(), 'a'.repeat(32), 'f'.repeat(64)]) {
    assert.equal(isOpaqueName(value), true)
  }
  for (const name of [null, '', 'alpha', '星港 24', 'gva:销售组', '客户 ' + id, id + ' 负责人', '项目管理员'.repeat(20)]) {
    assert.equal(isOpaqueName(name), false)
  }
})

test('role titles keep the readable part of a name and never reinterpret other business text', () => {
  for (const raw of [id, 'gva:' + id]) {
    assert.equal(roleTitle(raw), '')
    assert.equal(roleTitle('销售组 ' + raw), '销售组')
    assert.equal(hasRoleReference('销售组 ' + raw), true)
    assert.equal(roleTitle('销售组 ' + raw + ' 负责人'), '销售组 ' + raw + ' 负责人')
  }
  assert.equal(roleTitle('星港 24'), '星港 24')
  assert.equal(hasRoleReference('星港 24'), false)
})

test('references stay short, distinguish visible collisions and ignore duplicate appearances of one ID', () => {
  assert.equal(shortReference('alpha'), 'alpha')
  assert.equal(shortReference(id, [undefined, id, id]), '…abcdef')
  const ids = [id, id.replace('567890', '567891'), id.replace('567890', '567892')]
  const labels = ids.map(value => shortReference(value, ids))
  assert.equal(new Set(labels).size, ids.length)
  assert.ok(labels.every(label => label.includes('abcdef') && label.length < 16))
  assert.deepEqual(labels, ids.map(value => shortReference(value, [...ids].reverse())))
  assert.notEqual(shortReference(id, ['ffffffff-89ab-cdef-1234-567890abcdef']), '…abcdef')
})

test('mixed prefix, suffix and length collisions never reveal a full machine ID', () => {
  for (const ids of [[id, id.replace('567890', '567891'), 'f' + id.slice(1)], ['a'.repeat(32), 'a'.repeat(64)]]) {
    const labels = ids.map(value => shortReference(value, ids))
    assert.equal(new Set(labels).size, ids.length)
    assert.ok(labels.every(label => label.length < 16))
    assert.deepEqual(labels, ids.map(value => shortReference(value, [...ids, ...ids].reverse())))
  }
})
