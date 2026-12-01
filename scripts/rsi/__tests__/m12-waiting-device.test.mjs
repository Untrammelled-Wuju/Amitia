import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_WAITING_DEVICE, SOURCE_GUARDS, renderEvidence, validateSource } from '../m12-s05-waiting-device.mjs'

test('S05 退出码独占', () => assert.equal(EXIT_WAITING_DEVICE, 139))
test('S05 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 14))
test('S05 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 7)
})
test('S05 渲染包含 14 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 14 })
  assert.ok(text.includes('rows=14 guards=9 goPassed=14'))
  assert.equal((text.match(/m12-s05 /g) ?? []).length, 14)
})
test('S05 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('unauthorized'))
  assert.ok(EVIDENCE_ROWS[11].includes('after expiry'))
})
