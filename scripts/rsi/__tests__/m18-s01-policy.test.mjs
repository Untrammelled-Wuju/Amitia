import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_META_POLICY,
  FORBIDDEN_FIELD_NAMES,
  SOURCE_GUARDS,
  STEP_TOKEN,
  countStepPassed,
  renderEvidence,
  validateSource
} from '../m18-s01-policy.mjs'

test('M18S01 退出码独占', () => assert.equal(EXIT_META_POLICY, 204))
test('M18S01 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 5))
test('M18S01 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(FORBIDDEN_FIELD_NAMES.length, 6)
})
test('M18S01 渲染包含 5 行', () => {
  const text = renderEvidence({ exit: 0, passed: 5, total: 14 })
  assert.ok(text.includes('rows=5 guards=6 goPassed=5 goTotal=14'))
  assert.equal((text.match(/m18-s01 /g) ?? []).length, 5)
})
test('M18S01 步骤计数隔离', () => {
  assert.equal(STEP_TOKEN, 'TestM18AS01')
  const log = [
    '--- PASS: TestM18AS01ForbiddenFieldsFixed (0.00s)',
    '--- PASS: TestM18AS02TraceDigestDeterministic (0.00s)',
    '--- PASS: TestM18AS03ConfigDefaults (0.00s)'
  ].join('\n')
  assert.equal(countStepPassed(log, STEP_TOKEN), 1)
})
