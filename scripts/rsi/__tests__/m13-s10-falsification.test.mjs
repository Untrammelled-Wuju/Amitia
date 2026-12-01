import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_FALSIFICATION, SOURCE_CHECKS, guardCount, renderEvidence, validateSource } from '../m13-s10-falsification.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('M13-S10 退出码独占', () => assert.equal(EXIT_FALSIFICATION, 155))
test('M13-S10 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 6))
test('M13-S10 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_CHECKS.length, 4)
  assert.equal(guardCount(), 23)
})
test('M13-S10 枚举与前端文案同步', () => {
  assert.ok(SOURCE_CHECKS[0].needles.includes('invalidated'))
  assert.ok(SOURCE_CHECKS[0].needles.includes('expired'))
  const front = SOURCE_CHECKS[3].needles
  assert.ok(front.includes('已失效'))
  assert.ok(front.includes('已过期'))
  assert.ok(SOURCE_CHECKS[2].needles.includes('invalidated'))
})
test('M13-S10 渲染包含 6 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 6 })
  assert.ok(text.includes(`rows=6 guards=${guardCount()} goPassed=6`))
  assert.equal((text.match(/m13-s10 /g) ?? []).length, 6)
})
test('M13-S10 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('enum accepts invalidated'))
  assert.ok(EVIDENCE_ROWS[1].includes('enum accepts expired'))
  assert.ok(EVIDENCE_ROWS[3].includes('not scored usable'))
  assert.ok(EVIDENCE_ROWS[4].includes('rollback'))
})
