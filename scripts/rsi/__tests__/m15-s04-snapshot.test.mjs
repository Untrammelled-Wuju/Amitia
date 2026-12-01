import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_SNAPSHOT_CONTRACT,
  SOURCE_GUARDS,
  renderEvidence,
  runTests,
  validateSource
} from '../m15-s04-snapshot.mjs'

test('M15S04 退出码独占', () => assert.equal(EXIT_SNAPSHOT_CONTRACT, 172))
test('M15S04 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 9))
test('M15S04 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('M15S04 渲染包含 9 行且前缀正确', () => {
  const text = renderEvidence({ exit: 0, passed: 9, total: 25 })
  assert.ok(text.includes('rows=9 guards=8 goPassed=9 goTotal=25'))
  assert.equal((text.match(/m15-s04 /g) ?? []).length, 9)
})
test('M15S04 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('field order'))
  assert.ok(EVIDENCE_ROWS[8].includes('duplicate key'))
})
test('M15S04 用例前缀可过滤', () => {
  const tests = runTests(process.cwd())
  assert.equal(tests.exit, 0)
  assert.equal(tests.passed, EVIDENCE_ROWS.length)
  assert.ok(tests.total >= tests.passed)
})
