import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_PREFERENCE_GOAL, SOURCE_CHECKS, guardCount, renderEvidence, validateSource } from '../m13-s11-preference-vs-goal.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('M13-S11 退出码独占', () => assert.equal(EXIT_PREFERENCE_GOAL, 156))
test('M13-S11 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 5))
test('M13-S11 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_CHECKS.length, 2)
  assert.equal(guardCount(), 13)
})
test('M13-S11 偏好与策略分列', () => {
  const verify = SOURCE_CHECKS[0].needles
  assert.ok(verify.includes('EvolutionStrategyMemoryKey'))
  assert.ok(verify.includes('EvolutionPreferenceKey'))
  assert.ok(verify.includes('EvolutionTypeConversionBlocked'))
  assert.ok(SOURCE_CHECKS[1].needles.includes('guardMemoryEvolutionConversion'))
})
test('M13-S11 渲染包含 5 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 5 })
  assert.ok(text.includes(`rows=5 guards=${guardCount()} goPassed=5`))
  assert.equal((text.match(/m13-s11 /g) ?? []).length, 5)
})
test('M13-S11 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('strategy key derivation'))
  assert.ok(EVIDENCE_ROWS[1].includes('coexist'))
  assert.ok(EVIDENCE_ROWS[2].includes('query separates'))
  assert.ok(EVIDENCE_ROWS[4].includes('cannot be converted'))
})
