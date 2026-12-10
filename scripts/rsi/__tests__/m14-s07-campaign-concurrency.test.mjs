import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { verifyRetiredGate, renderRetiredEvidence } from '../lib/retired-gate.mjs'
import { CARD_PREFIX, EXIT_CAMPAIGN_CONCURRENCY, RETIREMENT, runRetirement, validateSource } from '../m14-s07-campaign-concurrency.mjs'

test('S07 退出码为该步独占', () => assert.equal(EXIT_CAMPAIGN_CONCURRENCY, 164))

test('S07 退役规格固定', () => {
  assert.ok(RETIREMENT.absent.includes('internal/continuity/m14_s07_concurrency_test.go'))
  assert.equal(RETIREMENT.successors[0].symbol, 'DecideStageTaskSubmission')
})

test('S07 真实仓库通过退役核验', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('S07 退役证据行渲染', () => {
  const text = renderRetiredEvidence(CARD_PREFIX, RETIREMENT, runRetirement(repoRoot))
  assert.ok(text.includes(`invocation=${CARD_PREFIX} retired=true`))
  assert.ok(text.includes('absent internal/continuity/campaign_protocol.go=true'))
  assert.ok(text.includes('successor_tests ./internal/extension/kernel/task_runtime -run TestM14C09 exit=0 passed=5'))
})

test('S07 未删净会被报出', () => {
  const leaked = verifyRetiredGate(repoRoot, { ...RETIREMENT, absent: [...RETIREMENT.absent, 'internal/extension/kernel/task_runtime/models.go'] })
  assert.ok(leaked.problems.some((p) => p.includes('已退役实现仍存在')))
})
