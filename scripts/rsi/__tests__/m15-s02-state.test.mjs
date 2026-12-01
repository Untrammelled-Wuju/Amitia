import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { EVIDENCE_ROWS, EXIT_EVOLUTION_STATE, RUN_PATTERN, SOURCE_GUARDS, TEST_PREFIX, renderEvidence, validateSource } from '../m15-s02-state.mjs'

test('M15S02 退出码独占', () => assert.equal(EXIT_EVOLUTION_STATE, 170))
test('M15S02 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 10))
test('M15S02 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 11)
})
test('M15S02 用例前缀统一', () => {
  assert.equal(TEST_PREFIX, 'TestM15AS02')
  assert.ok(RUN_PATTERN.startsWith('TestM15A'))
})
test('M15S02 渲染包含十行证据', () => {
  const text = renderEvidence({ exit: 0, passed: 10 })
  assert.ok(text.includes('rows=10 guards=11 goPassed=10'))
  assert.equal((text.match(/m15-s02 /g) ?? []).length, 10)
})
test('M15S02 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('eight state transition table'))
  assert.ok(EVIDENCE_ROWS[6].includes('thirty two concurrent cas'))
  assert.ok(EVIDENCE_ROWS[9].includes('snapshot deterministic'))
})
