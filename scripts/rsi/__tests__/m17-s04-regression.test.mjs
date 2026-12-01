import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_PROMOTION_REGRESSION, SOURCE_GUARDS, renderEvidence, validateSource } from '../m17-s04-regression.mjs'

test('M17S04 退出码独占', () => assert.equal(EXIT_PROMOTION_REGRESSION, 196))
test('M17S04 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 11))
test('M17S04 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 6)
})
test('M17S04 渲染包含 11 行', () => {
  const text = renderEvidence({ exit: 0, passed: 11 })
  assert.ok(text.includes('rows=11 guards=6 goPassed=11'))
  assert.equal((text.match(/m17-s04 /g) ?? []).length, 11)
})
