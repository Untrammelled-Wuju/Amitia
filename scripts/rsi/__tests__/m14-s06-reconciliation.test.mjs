import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_RECONCILIATION, JOURNAL_GUARDS, SOURCE_CHECKS, SOURCE_GUARDS, renderEvidence, validateSource } from '../m14-s06-reconciliation.mjs'

test('M14S06 退出码独占', () => assert.equal(EXIT_RECONCILIATION, 162))
test('M14S06 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 12))
test('M14S06 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 12)
  assert.equal(SOURCE_CHECKS.length, 8)
  assert.equal(JOURNAL_GUARDS.length, 7)
})
test('M14S06 渲染累计两次 go test 的 PASS', () => {
  const text = renderEvidence({ plain: { exit: 0 }, tagged: { exit: 0 }, passed: 24 })
  assert.ok(text.includes('rows=12 guards=27 goPassed=24'))
  assert.ok(text.includes('go test exit=0'))
  assert.ok(text.includes('go test -tags rsi_experiment exit=0'))
  assert.equal((text.match(/m14-s06 /g) ?? []).length, 12)
})
test('M14S06 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[1].includes('retryable allows auto retry'))
  assert.ok(EVIDENCE_ROWS[3].includes('in flight forbids auto retry'))
  assert.ok(EVIDENCE_ROWS[4].includes('recovery required'))
  assert.ok(EVIDENCE_ROWS[7].includes('ledger settled vs reconciliation retryable'))
  assert.ok(EVIDENCE_ROWS[8].includes('ledger retryable vs reconciliation settled'))
})
test('M14S06 journal 六态必须被覆盖', () => {
  const states = ['absent', 'retryable', 'settled', 'in_flight', 'ambiguous', 'blocked']
  for (const state of states) {
    assert.ok(SOURCE_GUARDS.some((guard) => guard.toLowerCase().includes(state.replace('_', ''))), `缺少 ${state} 守卫`)
    assert.ok(JOURNAL_GUARDS.some((guard) => guard.includes(`"${state}"`)), `journal 缺少 ${state}`)
  }
})
