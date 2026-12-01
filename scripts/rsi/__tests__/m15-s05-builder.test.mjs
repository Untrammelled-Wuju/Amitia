import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_BUILDER_ISOLATION,
  SOURCE_GUARDS,
  renderEvidence,
  runTests,
  validateSource
} from '../m15-s05-builder.mjs'

test('M15S05 退出码独占', () => assert.equal(EXIT_BUILDER_ISOLATION, 173))
test('M15S05 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 8))
test('M15S05 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 9)
})
test('M15S05 渲染包含 8 行且前缀正确', () => {
  const text = renderEvidence({ exit: 0, passed: 8, total: 25 })
  assert.ok(text.includes('rows=8 guards=9 goPassed=8 goTotal=25'))
  assert.equal((text.match(/m15-s05 /g) ?? []).length, 8)
})
test('M15S05 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('strategy builder deterministic'))
  assert.ok(EVIDENCE_ROWS[7].includes('artifacts isolated'))
})
test('M15S05 用例前缀可过滤', () => {
  const tests = runTests(process.cwd())
  assert.equal(tests.exit, 0)
  assert.equal(tests.passed, EVIDENCE_ROWS.length)
  assert.ok(tests.total >= tests.passed)
})
