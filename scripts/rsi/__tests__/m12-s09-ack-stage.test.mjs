import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_ACK_STAGE, SOURCE_GUARDS, renderEvidence, validateSource } from '../m12-s09-ack-stage.mjs'

test('S09 退出码独占', () => assert.equal(EXIT_ACK_STAGE, 143))
test('S09 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 16))
test('S09 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('S09 渲染包含 16 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 16 })
  assert.ok(text.includes('rows=16 guards=14 goPassed=16'))
  assert.equal((text.match(/m12-s09 /g) ?? []).length, 16)
})
test('S09 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('accepted is idempotent'))
  assert.ok(EVIDENCE_ROWS[2].includes('transport ack is not execution'))
  assert.ok(EVIDENCE_ROWS[7].includes('executed is not visible'))
  assert.ok(EVIDENCE_ROWS[15].includes('survives restart'))
})
