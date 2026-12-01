import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_OBSERVATION,
  SOURCE_GUARDS,
  collectPassed,
  missingRows,
  renderEvidence,
  validateSource
} from '../m17-s02-observation.mjs'

test('M17S02 退出码独占', () => assert.equal(EXIT_OBSERVATION, 194))

test('M17S02 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 12)
  assert.equal(new Set(EVIDENCE_ROWS).size, 12)
})

test('M17S02 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})

test('M17S02 渲染包含 12 行前缀', () => {
  const text = renderEvidence({ exit: 0, passed: 12 })
  assert.ok(text.includes('rows=12 guards=10 goPassed=12'))
  assert.equal((text.match(/m17-s02 /g) ?? []).length, 12)
})

test('M17S02 缺失用例可被点名', () => {
  const log = [
    '    --- PASS: TestM17AS02Observation/aggregate_p95 (0.00s)',
    '    --- PASS: TestM17AS02Observation/gate_p95_regression (0.00s)'
  ].join('\n')
  assert.equal(collectPassed(log).size, 2)
  assert.deepEqual(missingRows(log).includes('shadow_only_returns_champion'), true)
  assert.equal(missingRows(log).length, 10)
})

test('M17S02 不接受空日志', () => assert.equal(missingRows('').length, 12))
