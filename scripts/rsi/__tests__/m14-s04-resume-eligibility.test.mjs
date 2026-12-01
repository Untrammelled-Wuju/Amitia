import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_RESUME_ELIGIBILITY, SOURCE_GUARDS, renderEvidence, validateSource } from '../m14-s04-resume-eligibility.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('S04 退出码独占', () => assert.equal(EXIT_RESUME_ELIGIBILITY, 161))
test('S04 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 11))
test('S04 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 15)
})
test('S04 渲染包含 11 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 11 })
  assert.ok(text.includes('rows=11 guards=22 goPassed=11'))
  assert.equal((text.match(/m14-s04 /g) ?? []).length, 11)
})
test('S04 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('lease held by other'))
  assert.ok(EVIDENCE_ROWS[1].includes('lease expired'))
  assert.ok(EVIDENCE_ROWS[2].includes('deadline passed'))
  assert.ok(EVIDENCE_ROWS[6].includes('pending checkpoint'))
  assert.ok(EVIDENCE_ROWS[10].includes('reject never allows resume'))
})
