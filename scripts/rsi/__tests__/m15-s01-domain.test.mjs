import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_EVOLUTION_DOMAIN, SOURCE_GUARDS, renderEvidence, validateSource } from '../m15-s01-domain.mjs'

test('M15S01 退出码独占', () => assert.equal(EXIT_EVOLUTION_DOMAIN, 169))
test('M15S01 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 9))
test('M15S01 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 9)
})
test('M15S01 渲染包含 9 行', () => {
  const text = renderEvidence({ exit: 0, passed: 9 })
  assert.ok(text.includes('rows=9 guards=9 goPassed=9'))
  assert.equal((text.match(/m15-s01 /g) ?? []).length, 9)
})
