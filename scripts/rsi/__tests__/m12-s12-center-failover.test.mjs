import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_CENTER_FAILOVER, SOURCE_GUARDS, renderEvidence, validateSource } from '../m12-s12-center-failover.mjs'

test('S12 退出码独占', () => assert.equal(EXIT_CENTER_FAILOVER, 146))
test('S12 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 21))
test('S12 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('S12 渲染包含 21 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 21 })
  assert.ok(text.includes('rows=21 guards=15 goPassed=21'))
  assert.equal((text.match(/m12-s12 /g) ?? []).length, 21)
})
test('S12 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[8].includes('stale epoch'))
  assert.ok(EVIDENCE_ROWS[11].includes('rejoin demotes local'))
  assert.ok(EVIDENCE_ROWS[14].includes('reconcile fences local write'))
  assert.ok(EVIDENCE_ROWS[19].includes('single authority only'))
  assert.ok(EVIDENCE_ROWS[20].includes('rejoin idempotent'))
})
