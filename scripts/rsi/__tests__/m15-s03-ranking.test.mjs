import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { EVIDENCE_ROWS, EXIT_EVOLUTION_RANKING, RUN_PATTERN, SOURCE_GUARDS, TEST_PREFIX, renderEvidence, validateSource } from '../m15-s03-ranking.mjs'

test('M15S03 退出码独占', () => assert.equal(EXIT_EVOLUTION_RANKING, 171))
test('M15S03 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 7))
test('M15S03 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 12)
})
test('M15S03 用例前缀统一', () => {
  assert.equal(TEST_PREFIX, 'TestM15AS03')
  assert.equal(RUN_PATTERN, 'TestM15A')
})
test('M15S03 渲染包含七行证据', () => {
  const text = renderEvidence({ exit: 0, passed: 7 })
  assert.ok(text.includes('rows=7 guards=12 goPassed=7'))
  assert.equal((text.match(/m15-s03 /g) ?? []).length, 7)
})
test('M15S03 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('deterministic across two runs'))
  assert.ok(EVIDENCE_ROWS[2].includes('id ascending'))
  assert.ok(EVIDENCE_ROWS[5].includes('smallest id'))
})
