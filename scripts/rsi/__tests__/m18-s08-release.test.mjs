import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_RELEASE_EVIDENCE, FROZEN_STEPS, SOURCE_GUARDS, validateSource } from '../m18-s08-release.mjs'

test('M18S08 退出码独占', () => assert.equal(EXIT_RELEASE_EVIDENCE, 211))
test('M18S08 冻结步数固定', () => assert.equal(FROZEN_STEPS, 452))
test('M18S08 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 7))
test('M18S08 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 9)
})
test('M18S08 证据行覆盖拒绝路径', () => {
  assert.ok(EVIDENCE_ROWS.some((row) => row.includes('nonzero exit rejected')))
  assert.ok(EVIDENCE_ROWS.some((row) => row.includes('proven verdict refused')))
  assert.ok(EVIDENCE_ROWS.some((row) => row.includes('rsi_not_proven')))
})
