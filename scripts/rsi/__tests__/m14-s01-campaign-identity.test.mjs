import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { verifyRetiredGate, renderRetiredEvidence } from '../lib/retired-gate.mjs'
import { CARD_PREFIX, EXIT_CAMPAIGN_IDENTITY, RETIREMENT, runRetirement, validateSource } from '../m14-s01-campaign-identity.mjs'

test('S01 退出码为该步独占', () => assert.equal(EXIT_CAMPAIGN_IDENTITY, 158))

test('S01 退役规格固定', () => {
  assert.ok(RETIREMENT.absent.includes('internal/continuity/campaign.go'))
  assert.ok(RETIREMENT.orphanSymbols.includes('CampaignIDPrefix'))
  assert.equal(RETIREMENT.successors.length, 2)
})

test('S01 真实仓库通过退役核验', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('S01 退役证据行渲染', () => {
  const text = renderRetiredEvidence(CARD_PREFIX, RETIREMENT, runRetirement(repoRoot))
  assert.ok(text.includes(`invocation=${CARD_PREFIX} retired=true`))
  assert.ok(text.includes('absent internal/continuity/campaign.go=true'))
  assert.ok(text.includes('successor internal/extension/kernel/task_runtime/experiment_step_runner.go=present'))
  assert.ok(text.includes('successor_tests ./internal/extension/kernel/task_runtime -run TestM14BS03 exit=0 passed=13'))
})

test('S01 未删净会被报出', () => {
  const leaked = verifyRetiredGate(repoRoot, { ...RETIREMENT, absent: [...RETIREMENT.absent, 'internal/extension/kernel/task_runtime/models.go'] })
  assert.ok(leaked.problems.some((p) => p.includes('已退役实现仍存在')))
})
