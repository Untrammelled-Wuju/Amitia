import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_DEVICE_DISPATCH, SOURCE_GUARDS, renderEvidence, validateSource } from '../m12-s03-device-dispatch.mjs'

test('S03 退出码独占', () => assert.equal(EXIT_DEVICE_DISPATCH, 137))
test('S03 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 14))
test('S03 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S03 渲染包含 14 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 14 })
  assert.ok(text.includes('rows=14 guards=11 goPassed=14'))
  assert.ok(text.includes('go test exit=0'))
  assert.equal((text.match(/m12-s03 /g) ?? []).length, 14)
})
test('S03 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('valid candidate'))
  assert.ok(EVIDENCE_ROWS[13].includes('all denied'))
})
