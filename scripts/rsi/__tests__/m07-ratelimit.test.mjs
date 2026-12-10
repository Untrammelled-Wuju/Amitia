import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { verifyRetiredGate, renderRetiredEvidence } from '../lib/retired-gate.mjs'
import { CARD_PREFIX, EXIT_RATELIMIT, RETIREMENT, runRetirement, validateSource } from '../m07-s14-ratelimit.mjs'

test('S14 退出码为该步独占', () => assert.equal(EXIT_RATELIMIT, 86))

test('S14 退役规格固定', () => {
  assert.ok(RETIREMENT.absent.includes('internal/extension/kernel/task_runtime/event_rate_limit.go'))
  assert.ok(RETIREMENT.orphanSymbols.includes('EventLimiter'))
  assert.equal(RETIREMENT.successors[0].symbol, 'type RateLimiter')
})

test('S14 真实仓库通过退役核验', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('S14 退役证据行渲染', () => {
  const text = renderRetiredEvidence(CARD_PREFIX, RETIREMENT, runRetirement(repoRoot))
  assert.ok(text.includes(`invocation=${CARD_PREFIX} retired=true`))
  assert.ok(text.includes('absent internal/extension/kernel/task_runtime/event_rate_limit.go=true'))
  assert.ok(text.includes('successor internal/extension/kernel/execution/rate_limit.go=present'))
})

test('S14 残留生产引用会被报出', () => {
  const leaked = verifyRetiredGate(repoRoot, { ...RETIREMENT, absent: [...RETIREMENT.absent, 'internal/extension/kernel/task_runtime/models.go'] })
  assert.ok(leaked.problems.some((p) => p.includes('已退役实现仍存在')))
})
