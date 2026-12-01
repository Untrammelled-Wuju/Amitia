import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { EVIDENCE_ROWS, EXIT_KNOWLEDGE_ADAPTER, SECONDARY_PASSED, SOURCE_GUARDS, renderEvidence, validateSource } from '../m16-s02-knowledge.mjs'

test('M16S02 退出码独占', () => assert.equal(EXIT_KNOWLEDGE_ADAPTER, 181))
test('M16S02 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 5))
test('M16S02 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 6)
})
test('M16S02 跨包断言固定', () => assert.equal(SECONDARY_PASSED, 11))
test('M16S02 渲染包含五行证据', () => {
  const text = renderEvidence({ primary: { exit: 0, passed: 5 }, secondary: { exit: 0, passed: 11 }, passed: 16 })
  assert.ok(text.includes('rows=5 guards=6 goPassed=16'))
  assert.ok(text.includes('-run TestM16CS02 exit=0 passed=5'))
  assert.ok(text.includes('-run TestM16C exit=0 passed=11'))
  assert.equal((text.match(/m16-s02 /g) ?? []).length, 5)
})
test('M16S02 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('without persistence'))
  assert.ok(EVIDENCE_ROWS[1].includes('skip trace'))
  assert.ok(EVIDENCE_ROWS[4].includes('rejects invalid input'))
})
