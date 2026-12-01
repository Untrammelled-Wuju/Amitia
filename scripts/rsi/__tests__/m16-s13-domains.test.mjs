import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { EVIDENCE_ROWS, EXIT_DOMAIN_EVALUATION, SECONDARY_PASSED, SOURCE_GUARDS, renderEvidence, validateSource } from '../m16-s13-domains.mjs'

test('M16S13 退出码独占', () => assert.equal(EXIT_DOMAIN_EVALUATION, 192))
test('M16S13 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 3))
test('M16S13 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 9)
})
test('M16S13 跨包断言固定', () => assert.equal(SECONDARY_PASSED, 5))
test('M16S13 渲染包含三行证据', () => {
  const text = renderEvidence({ primary: { exit: 0, passed: 3 }, secondary: { exit: 0, passed: 5 }, passed: 8 })
  assert.ok(text.includes('rows=3 guards=9 goPassed=8'))
  assert.ok(text.includes('-run TestM16CS13 exit=0 passed=3'))
  assert.equal((text.match(/m16-s13 /g) ?? []).length, 3)
})
test('M16S13 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('duplicate and unknown domain kind'))
  assert.ok(EVIDENCE_ROWS[1].includes('structurally consistent'))
  assert.ok(EVIDENCE_ROWS[2].includes('aggregate report'))
})
