import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_REDELIVERY, SOURCE_GATES, SOURCE_GUARDS, renderEvidence, validateSource } from '../m12-s10-redelivery.mjs'

test('S10 退出码独占', () => assert.equal(EXIT_REDELIVERY, 144))
test('S10 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 16))
test('S10 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
  assert.equal(SOURCE_GATES.length, 6)
})
test('S10 渲染包含 16 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 16 })
  assert.ok(text.includes('rows=16 guards=16 goPassed=16'))
  assert.equal((text.match(/m12-s10 /g) ?? []).length, 16)
  assert.equal(text.split('\n').filter(Boolean).length, 18)
})
test('S10 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('register is idempotent'))
  assert.ok(EVIDENCE_ROWS[5].includes('expired entry never dispatches'))
  assert.ok(EVIDENCE_ROWS[6].includes('no calls for expired or reconcile'))
  assert.ok(EVIDENCE_ROWS[15].includes('owner isolation'))
})
test('S10 守卫覆盖过期与未知副作用闸门', () => {
  const tokens = SOURCE_GATES.map((gate) => gate.token)
  assert.ok(tokens.includes('case !entry.ExpiresAt.After(now):'))
  assert.ok(tokens.includes('entry.Kind == RedeliveryUnknownSideEffect'))
})
