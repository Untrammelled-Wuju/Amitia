import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_META_TRACE,
  SOURCE_GUARDS,
  STEP_TOKEN,
  countStepPassed,
  renderEvidence,
  validateSource
} from '../m18-s02-trace.mjs'

test('M18S02 退出码独占', () => assert.equal(EXIT_META_TRACE, 205))
test('M18S02 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 4))
test('M18S02 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('M18S02 渲染包含 4 行', () => {
  const text = renderEvidence({ exit: 0, passed: 4, total: 14 })
  assert.ok(text.includes('rows=4 guards=8 goPassed=4 goTotal=14'))
  assert.equal((text.match(/m18-s02 /g) ?? []).length, 4)
})
test('M18S02 步骤计数隔离', () => {
  assert.equal(STEP_TOKEN, 'TestM18AS02')
  const log = [
    '--- PASS: TestM18AS01ForbiddenFieldsFixed (0.00s)',
    '--- PASS: TestM18AS02ReplayKeepsFailures (0.00s)',
    '--- PASS: TestM18AS02ReplayBudgetAndEarlyStop (0.00s)',
    '--- PASS: TestM18AS03ConfigDefaults (0.00s)'
  ].join('\n')
  assert.equal(countStepPassed(log, STEP_TOKEN), 2)
})
