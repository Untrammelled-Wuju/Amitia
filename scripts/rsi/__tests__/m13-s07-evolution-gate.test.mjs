import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_EVOLUTION_GATE, SOURCE_CHECKS, guardCount, renderEvidence, validateSource } from '../m13-s07-evolution-gate.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('M13-S07 退出码独占', () => assert.equal(EXIT_EVOLUTION_GATE, 154))
test('M13-S07 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 7))
test('M13-S07 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_CHECKS.length, 2)
  assert.equal(guardCount(), 16)
})
test('M13-S07 只放行已验证策略', () => {
  const gate = SOURCE_CHECKS[0].needles
  assert.ok(gate.includes('EvolutionGate'))
  assert.ok(gate.includes('未经确认'))
  assert.ok(!gate.includes('user_corrected'))
  assert.ok(SOURCE_CHECKS[1].needles.includes('EvolutionGate(m, time.Now()).Blocked'))
})
test('M13-S07 渲染包含 7 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 7 })
  assert.ok(text.includes(`rows=7 guards=${guardCount()} goPassed=7`))
  assert.equal((text.match(/m13-s07 /g) ?? []).length, 7)
})
test('M13-S07 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('preference is not an evolution target'))
  assert.ok(EVIDENCE_ROWS[1].includes('unverified strategy blocked'))
  assert.ok(EVIDENCE_ROWS[2].includes('verified strategy allowed'))
  assert.ok(EVIDENCE_ROWS[5].includes('inject section'))
})
