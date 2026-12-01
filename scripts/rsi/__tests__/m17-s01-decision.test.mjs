import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_DECISION,
  SOURCE_GUARDS,
  collectPassed,
  missingRows,
  renderEvidence,
  validateSource
} from '../m17-s01-decision.mjs'

test('M17S01 退出码独占', () => assert.equal(EXIT_DECISION, 193))

test('M17S01 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 9)
  assert.equal(new Set(EVIDENCE_ROWS).size, 9)
})

test('M17S01 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})

test('M17S01 渲染包含 9 行前缀', () => {
  const text = renderEvidence({ exit: 0, passed: 9 })
  assert.ok(text.includes('rows=9 guards=8 goPassed=9'))
  assert.equal((text.match(/m17-s01 /g) ?? []).length, 9)
})

test('M17S01 缺失用例可被点名', () => {
  const log = '    --- PASS: TestM17AS01Decision/rejects_missing_approval (0.00s)\n'
  assert.equal(collectPassed(log).size, 1)
  assert.equal(missingRows(log).length, 8)
  const text = renderEvidence({ exit: 1, passed: 1 }, missingRows(log))
  assert.ok(text.includes('m17-s01 rejects_missing_approval passed=true'))
  assert.ok(text.includes('m17-s01 rejects_self_approval_by_id passed=false'))
})

test('M17S01 不接受的坏日志', () => {
  assert.equal(missingRows('').length, 9)
  assert.equal(missingRows('--- PASS: TestM17AS02Observation/aggregate_p95 (0.00s)').length, 9)
})
