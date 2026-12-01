import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_BUDGET_PAUSE, FOREGROUND_GUARDS, BUDGET_GUARDS, renderEvidence, validateSource } from '../m14-s05-budget-pause.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('S05 退出码独占', () => assert.equal(EXIT_BUDGET_PAUSE, 163))
test('S05 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 9))
test('S05 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(BUDGET_GUARDS.length, 12)
  assert.equal(FOREGROUND_GUARDS.length, 6)
})
test('S05 渲染累计两包 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 9, runtimePassed: 3, chatPassed: 6 })
  assert.ok(text.includes('rows=9 guards=24 goPassed=9 runtimePassed=3 chatPassed=6'))
  assert.equal((text.match(/m14-s05 /g) ?? []).length, 9)
})
test('S05 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('user foreground yields'))
  assert.ok(EVIDENCE_ROWS[3].includes('tool budget'))
  assert.ok(EVIDENCE_ROWS[5].includes('abandon deadline'))
  assert.ok(EVIDENCE_ROWS[6].includes('non budget error'))
  assert.ok(EVIDENCE_ROWS[8].includes('wrapped budget error'))
})
