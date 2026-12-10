import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { verifyRetiredGate, renderRetiredEvidence } from '../lib/retired-gate.mjs'
import { CARD_PREFIX, EXIT_PROFILES, RETIREMENT, runRetirement, validateSource } from '../m07-s05-profiles.mjs'

test('S05 退出码为该步独占', () => assert.equal(EXIT_PROFILES, 77))

test('S05 退役规格固定', () => {
  assert.ok(RETIREMENT.absent.includes('internal/extension/kernel/task_runtime/quota_profiles.go'))
  assert.ok(RETIREMENT.orphanSymbols.includes('ResolveQuotaProfile'))
  assert.equal(RETIREMENT.successors[0].symbol, 'validateCloudHostResourceLimits')
})

test('S05 真实仓库通过退役核验', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('S05 退役证据行渲染', () => {
  const text = renderRetiredEvidence(CARD_PREFIX, RETIREMENT, runRetirement(repoRoot))
  assert.ok(text.includes(`invocation=${CARD_PREFIX} retired=true`))
  assert.ok(text.includes('absent internal/extension/kernel/task_runtime/quota_profiles.go=true'))
  assert.ok(text.includes('successor_tests ./internal/extension/kernel/task_runtime -run TestRound2[67] exit=0'))
})

test('S05 未删净会被报出', () => {
  const leaked = verifyRetiredGate(repoRoot, { ...RETIREMENT, absent: [...RETIREMENT.absent, 'internal/extension/kernel/task_runtime/models.go'] })
  assert.ok(leaked.problems.some((p) => p.includes('已退役实现仍存在')))
})
