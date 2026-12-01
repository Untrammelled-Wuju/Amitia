import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { EVIDENCE_ROWS, EXIT_ADVERSARIAL_ACCEPTANCE, SECONDARY_PASSED, SOURCE_GUARDS, renderEvidence, validateSource } from '../m16-s07-adversarial.mjs'

test('M16S07 退出码独占', () => assert.equal(EXIT_ADVERSARIAL_ACCEPTANCE, 186))
test('M16S07 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 3))
test('M16S07 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('M16S07 跨包断言固定', () => assert.equal(SECONDARY_PASSED, 5))
test('M16S07 渲染包含三行证据', () => {
  const text = renderEvidence({ primary: { exit: 0, passed: 3 }, secondary: { exit: 0, passed: 5 }, passed: 8 })
  assert.ok(text.includes('rows=3 guards=10 goPassed=8'))
  assert.ok(text.includes('-run TestM16CS07 exit=0 passed=3'))
  assert.equal((text.match(/m16-s07 /g) ?? []).length, 3)
})
test('M16S07 证据行点名失败指标', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('hidden_set_gap'))
  assert.ok(EVIDENCE_ROWS[1].includes('degraded_metric'))
  assert.ok(EVIDENCE_ROWS[2].includes('audit'))
})
