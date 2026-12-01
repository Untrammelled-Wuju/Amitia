import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { EVIDENCE_ROWS, EXIT_CAMPAIGN_PROTOCOL, SOURCE_GUARDS, renderEvidence, validateSource } from '../m14-s02-campaign-protocol.mjs'
import { EXIT_CAMPAIGN_CONCURRENCY } from '../m14-s07-campaign-concurrency.mjs'
import { EXIT_CAMPAIGN_WINDOW } from '../m14-s10-campaign-window.mjs'

test('M14S02 退出码独占', () => assert.equal(EXIT_CAMPAIGN_PROTOCOL, 159))
test('M14S02 三步退出码互不相同', () => {
  const codes = new Set([EXIT_CAMPAIGN_PROTOCOL, EXIT_CAMPAIGN_CONCURRENCY, EXIT_CAMPAIGN_WINDOW])
  assert.equal(codes.size, 3)
})
test('M14S02 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 12))
test('M14S02 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 16)
})
test('M14S02 渲染包含 12 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 12 })
  assert.ok(text.includes('rows=12 guards=26 goPassed=12'))
  assert.equal((text.match(/m14-s02 /g) ?? []).length, 12)
})
test('M14S02 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('fifteen run statuses'))
  assert.ok(EVIDENCE_ROWS[2].includes('plus one'))
  assert.ok(EVIDENCE_ROWS[7].includes('land unknown'))
  assert.ok(EVIDENCE_ROWS[10].includes('never rewritten'))
})
