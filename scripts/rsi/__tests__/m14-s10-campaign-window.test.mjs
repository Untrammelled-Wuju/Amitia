import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { EVIDENCE_ROWS, EXIT_CAMPAIGN_WINDOW, SOURCE_GUARDS, renderEvidence, validateSource } from '../m14-s10-campaign-window.mjs'

test('M14S10 退出码独占', () => assert.equal(EXIT_CAMPAIGN_WINDOW, 167))
test('M14S10 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 8))
test('M14S10 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('M14S10 渲染包含 8 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 8 })
  assert.ok(text.includes('rows=8 guards=20 goPassed=8'))
  assert.equal((text.match(/m14-s10 /g) ?? []).length, 8)
})
test('M14S10 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('before inside after'))
  assert.ok(EVIDENCE_ROWS[1].includes('boundary'))
  assert.ok(EVIDENCE_ROWS[2].includes('no execution intent'))
  assert.ok(EVIDENCE_ROWS[6].includes('while stage paused'))
})
