import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_IDLE_PREEMPTION, SOURCE_CHECKS, SOURCE_GUARDS, renderEvidence, validateSource } from '../m14-s11-idle-preemption.mjs'

test('M14S11 退出码独占', () => assert.equal(EXIT_IDLE_PREEMPTION, 168))
test('M14S11 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 11))
test('M14S11 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 14)
  assert.equal(SOURCE_CHECKS.length, 9)
})
test('M14S11 渲染包含 11 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 11 })
  assert.ok(text.includes('rows=11 guards=23 goPassed=11'))
  assert.ok(text.includes('go test -tags rsi_experiment exit=0'))
  assert.equal((text.match(/m14-s11 /g) ?? []).length, 11)
})
test('M14S11 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('user active pauses running background'))
  assert.ok(EVIDENCE_ROWS[4].includes('critical pressure evicts pending background'))
  assert.ok(EVIDENCE_ROWS[5].includes('idle threshold blocks'))
  assert.ok(EVIDENCE_ROWS[7].includes('reserved slots'))
  assert.ok(EVIDENCE_ROWS[10].includes('invalid preemption input'))
})
test('M14S11 决策必须可判定且带原因码', () => {
  assert.ok(SOURCE_GUARDS.includes('IdlePreemptKeep'))
  assert.ok(SOURCE_GUARDS.includes('IdlePreemptPause'))
  assert.ok(SOURCE_GUARDS.includes('IdlePreemptEvict'))
  assert.ok(SOURCE_GUARDS.includes('IdlePreemptReasonReservedSlotOverflow'))
  assert.ok(SOURCE_CHECKS.some((check) => check.label.includes('可判定')))
})
