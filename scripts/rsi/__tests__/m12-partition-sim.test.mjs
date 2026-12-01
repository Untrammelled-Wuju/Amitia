import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_PARTITION_SIM, SOURCE_GUARDS, renderEvidence, validateSource } from '../m12-s07-partition-sim.mjs'

test('S07 退出码独占', () => assert.equal(EXIT_PARTITION_SIM, 141))
test('S07 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 14))
test('S07 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 6)
})
test('S07 渲染包含 14 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 14 })
  assert.ok(text.includes('rows=14 guards=9 goPassed=14'))
  assert.equal((text.match(/m12-s07 /g) ?? []).length, 14)
})
test('S07 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[1].includes('old owner'))
  assert.ok(EVIDENCE_ROWS[13].includes('error text'))
})
