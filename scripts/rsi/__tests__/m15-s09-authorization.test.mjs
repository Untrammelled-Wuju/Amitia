import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { EVIDENCE_ROWS, EXIT_EVOLUTION_AUTHORIZATION, RUN_PATTERN, SOURCE_GUARDS, TEST_PREFIX, renderEvidence, validateSource } from '../m15-s09-authorization.mjs'

test('M15S09 退出码独占', () => assert.equal(EXIT_EVOLUTION_AUTHORIZATION, 177))
test('M15S09 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 6))
test('M15S09 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('M15S09 用例前缀统一', () => {
  assert.equal(TEST_PREFIX, 'TestM15AS09')
  assert.equal(RUN_PATTERN, 'TestM15A')
})
test('M15S09 渲染包含六行证据', () => {
  const text = renderEvidence({ exit: 0, passed: 6 })
  assert.ok(text.includes('rows=6 guards=8 goPassed=6'))
  assert.equal((text.match(/m15-s09 /g) ?? []).length, 6)
})
test('M15S09 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('non empty source revision'))
  assert.ok(EVIDENCE_ROWS[2].includes('old to new'))
  assert.ok(EVIDENCE_ROWS[5].includes('no persistence'))
})
