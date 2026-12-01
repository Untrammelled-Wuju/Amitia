import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_CAMPAIGN_IDENTITY, SOURCE_GUARDS, renderEvidence, validateSource } from '../m14-s01-campaign-identity.mjs'

test('M14S01 退出码独占', () => assert.equal(EXIT_CAMPAIGN_IDENTITY, 158))
test('M14S01 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 11))
test('M14S01 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 7)
})
test('M14S01 渲染包含 11 行', () => {
  const text = renderEvidence({ exit: 0, passed: 11 })
  assert.ok(text.includes('rows=11 guards=7 goPassed=11'))
  assert.equal((text.match(/m14-s01 /g) ?? []).length, 11)
})
test('M14S01 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('campaign id deterministic'))
  assert.ok(EVIDENCE_ROWS[10].includes('stage binding'))
})
