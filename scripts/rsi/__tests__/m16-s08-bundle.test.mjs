import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { EVIDENCE_ROWS, EXIT_EVALUATOR_BUNDLE, SECONDARY_PASSED, SOURCE_GUARDS, renderEvidence, validateSource } from '../m16-s08-bundle.mjs'

test('M16S08 退出码独占', () => assert.equal(EXIT_EVALUATOR_BUNDLE, 187))
test('M16S08 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 5))
test('M16S08 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('M16S08 跨包断言固定', () => assert.equal(SECONDARY_PASSED, 5))
test('M16S08 渲染包含五行证据', () => {
  const text = renderEvidence({ primary: { exit: 0, passed: 5 }, secondary: { exit: 0, passed: 5 }, passed: 10 })
  assert.ok(text.includes('rows=5 guards=10 goPassed=10'))
  assert.ok(text.includes('-run TestM16CS08 exit=0 passed=5'))
  assert.equal((text.match(/m16-s08 /g) ?? []).length, 5)
})
test('M16S08 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('replay digest deterministic'))
  assert.ok(EVIDENCE_ROWS[2].includes('tamper'))
  assert.ok(EVIDENCE_ROWS[3].includes('prefix'))
  assert.ok(EVIDENCE_ROWS[4].includes('publish always fails'))
})
