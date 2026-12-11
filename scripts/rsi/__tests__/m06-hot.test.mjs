import assert from 'node:assert/strict'
import { test } from 'node:test'
import { verifyRetiredGate, renderRetiredEvidence } from '../lib/retired-gate.mjs'
import { CARD_PREFIX, EXIT_HOT, RETIREMENT, runRetirement, validateSource } from '../m06-s05-hot.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('S05 退出码与退役范围固定', () => {
  assert.equal(EXIT_HOT, 69)
  assert.equal(RETIREMENT.absent.length, 2)
  assert.ok(RETIREMENT.reason.includes('HotResidency'))
})

test('S05 HotResidency 退役核验通过', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  const evidence = runRetirement(repoRoot)
  const text = renderRetiredEvidence(CARD_PREFIX, RETIREMENT, evidence)
  assert.ok(text.includes(`invocation=${CARD_PREFIX} retired=true`))
  assert.ok(text.includes('absent internal/extension/kernel/enablement/hot.go=true'))
})

test('S05 未删净会被报出', () => {
  const leaked = verifyRetiredGate(repoRoot, { ...RETIREMENT, absent: [...RETIREMENT.absent, 'internal/extension/kernel/enablement/install.go'] })
  assert.ok(leaked.problems.some((p) => p.includes('已退役实现仍存在')))
})
