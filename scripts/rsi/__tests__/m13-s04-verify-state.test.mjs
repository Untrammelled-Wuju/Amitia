import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_VERIFY_STATE, SOURCE_CHECKS, guardCount, renderEvidence, validateSource } from '../m13-s04-verify-state.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('M13-S04 退出码独占', () => assert.equal(EXIT_VERIFY_STATE, 153))
test('M13-S04 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 8))
test('M13-S04 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_CHECKS.length, 2)
  assert.equal(guardCount(), 23)
})
test('M13-S04 六态齐全', () => {
  const needles = SOURCE_CHECKS[0].needles
  for (const state of ['Unverified', 'Verified', 'UserCorrected', 'Disputed', 'Invalidated', 'Expired']) {
    assert.ok(needles.includes(`MemoryVerify${state}`), `缺少状态 ${state}`)
  }
  assert.ok(needles.includes('memoryVerifyTransitions'))
  assert.ok(needles.includes('memoryVerifyExpiry'))
})
test('M13-S04 渲染包含 8 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 8 })
  assert.ok(text.includes(`rows=8 guards=${guardCount()} goPassed=8`))
  assert.equal((text.match(/m13-s04 /g) ?? []).length, 8)
})
test('M13-S04 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[1].includes('illegal transition rejected'))
  assert.ok(EVIDENCE_ROWS[2].includes('counter evidence'))
  assert.ok(EVIDENCE_ROWS[3].includes('graph contradicts'))
  assert.ok(EVIDENCE_ROWS[4].includes('expired'))
})
