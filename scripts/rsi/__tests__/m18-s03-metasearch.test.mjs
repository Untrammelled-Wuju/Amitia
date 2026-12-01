import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_META_SEARCH,
  SOURCE_GUARDS,
  STEP_TOKEN,
  countStepPassed,
  renderEvidence,
  validateSource
} from '../m18-s03-metasearch.mjs'

test('M18S03 退出码独占', () => assert.equal(EXIT_META_SEARCH, 206))
test('M18S03 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 5))
test('M18S03 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 7)
})
test('M18S03 渲染包含 5 行', () => {
  const text = renderEvidence({ exit: 0, passed: 5, total: 14 })
  assert.ok(text.includes('rows=5 guards=7 goPassed=5 goTotal=14'))
  assert.equal((text.match(/m18-s03 /g) ?? []).length, 5)
})
test('M18S03 步骤计数隔离', () => {
  assert.equal(STEP_TOKEN, 'TestM18AS03')
  const log = [
    '--- PASS: TestM18AS01ForbiddenFieldsFixed (0.00s)',
    '--- PASS: TestM18AS02ReplayKeepsFailures (0.00s)',
    '--- PASS: TestM18AS03ConfigDefaults (0.00s)'
  ].join('\n')
  assert.equal(countStepPassed(log, STEP_TOKEN), 1)
})
