import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { verifyRetiredGate, renderRetiredEvidence } from '../lib/retired-gate.mjs'
import { CARD_PREFIX, EXIT_PLATFORMQUOTA, RETIREMENT, runRetirement, validateSource } from '../m07-s12-platformquota.mjs'

test('S12 退出码为该步独占', () => assert.equal(EXIT_PLATFORMQUOTA, 84))

test('S12 退役规格固定', () => {
  assert.ok(RETIREMENT.absent.includes('internal/extension/kernel/task_runtime/platform_quota.go'))
  assert.ok(RETIREMENT.orphanSymbols.includes('NegotiatePlatformQuota'))
  assert.equal(RETIREMENT.successors.length, 2)
})

test('S12 真实仓库通过退役核验', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('S12 退役证据行渲染', () => {
  const text = renderRetiredEvidence(CARD_PREFIX, RETIREMENT, runRetirement(repoRoot))
  assert.ok(text.includes(`invocation=${CARD_PREFIX} retired=true`))
  assert.ok(text.includes('absent internal/extension/kernel/task_runtime/platform_quota.go=true'))
  assert.ok(text.includes('successor internal/platform/process/process_start_linux.go=present'))
})

test('S12 未删净会被报出', () => {
  const leaked = verifyRetiredGate(repoRoot, { ...RETIREMENT, absent: [...RETIREMENT.absent, 'internal/extension/kernel/task_runtime/models.go'] })
  assert.ok(leaked.problems.some((p) => p.includes('已退役实现仍存在')))
})
