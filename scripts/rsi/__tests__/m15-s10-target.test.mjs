import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_TARGET_WHITELIST,
  SOURCE_GUARDS,
  renderEvidence,
  runTests,
  validateSource
} from '../m15-s10-target.mjs'

test('M15S10 退出码独占', () => assert.equal(EXIT_TARGET_WHITELIST, 178))
test('M15S10 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 8))
test('M15S10 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 7)
})
test('M15S10 渲染包含 8 行且前缀正确', () => {
  const text = renderEvidence({ exit: 0, passed: 8, total: 25 })
  assert.ok(text.includes('rows=8 guards=7 goPassed=8 goTotal=25'))
  assert.equal((text.match(/m15-s10 /g) ?? []).length, 8)
})
test('M15S10 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('strategy target accepted'))
  assert.ok(EVIDENCE_ROWS[7].includes('rejects invalid input'))
})
test('M15S10 用例前缀可过滤', () => {
  const tests = runTests(process.cwd())
  assert.equal(tests.exit, 0)
  assert.equal(tests.passed, EVIDENCE_ROWS.length)
  assert.ok(tests.total >= tests.passed)
})
