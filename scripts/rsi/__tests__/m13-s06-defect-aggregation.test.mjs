import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_DEFECT_AGGREGATION, SOURCE_GUARDS, TRIGGER_GUARDS, renderEvidence, validateSource } from '../m13-s06-defect-aggregation.mjs'

test('S06 退出码独占', () => assert.equal(EXIT_DEFECT_AGGREGATION, 152))
test('S06 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 14))
test('S06 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 11)
  assert.equal(TRIGGER_GUARDS.length, 4)
})
test('S06 渲染包含 14 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 14 })
  assert.ok(text.includes('rows=14 guards=21 goPassed=14'))
  assert.equal((text.match(/m13-s06 /g) ?? []).length, 14)
})
test('S06 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('same signature single cluster'))
  assert.ok(EVIDENCE_ROWS[3].includes('noise tasks no cluster flood'))
  assert.ok(EVIDENCE_ROWS[8].includes('depth gate blocks beyond limit'))
  assert.ok(EVIDENCE_ROWS[11].includes('suppression reason deterministic'))
})
