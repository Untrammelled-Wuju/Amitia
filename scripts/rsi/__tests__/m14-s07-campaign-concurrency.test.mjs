import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { EVIDENCE_ROWS, EXIT_CAMPAIGN_CONCURRENCY, SOURCE_GUARDS, TEST_PREFIX, renderEvidence, validateSource } from '../m14-s07-campaign-concurrency.mjs'

test('M14S07 退出码独占', () => assert.equal(EXIT_CAMPAIGN_CONCURRENCY, 164))
test('M14S07 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 8))
test('M14S07 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('M14S07 用例前缀统一', () => assert.equal(TEST_PREFIX, 'TestM14AS07'))
test('M14S07 渲染同时给出普通与竞态结果', () => {
  const text = renderEvidence({ exit: 0, passed: 8, raceExit: 0, racePassed: 8 })
  assert.ok(text.includes('rows=8 guards=19 goPassed=8 racePassed=8'))
  assert.ok(text.includes('race exit=0'))
  assert.equal((text.match(/m14-s07 /g) ?? []).length, 8)
})
test('M14S07 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('dispatches a stage task once'))
  assert.ok(EVIDENCE_ROWS[2].includes('continues from checkpoint'))
  assert.ok(EVIDENCE_ROWS[4].includes('stale lease write'))
  assert.ok(EVIDENCE_ROWS[5].includes('thirty two concurrent claims'))
})
