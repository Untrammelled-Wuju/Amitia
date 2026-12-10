import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { verifyRetiredGate, renderRetiredEvidence } from '../lib/retired-gate.mjs'
import { CARD_PREFIX, EXIT_CPUQUOTA, RETIREMENT, runRetirement, validateSource } from '../m07-s09-cpuquota.mjs'

test('S09 退出码为该步独占', () => assert.equal(EXIT_CPUQUOTA, 81))

test('S09 退役规格固定', () => {
  assert.ok(RETIREMENT.absent.includes('internal/extension/kernel/task_runtime/cpu_quota.go'))
  assert.ok(RETIREMENT.orphanSymbols.includes('ApplyCPUQuota'))
  assert.equal(RETIREMENT.successors[0].symbol, 'startProcessTreeWithLimits')
})

test('S09 真实仓库通过退役核验', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('S09 退役证据行渲染', () => {
  const text = renderRetiredEvidence(CARD_PREFIX, RETIREMENT, runRetirement(repoRoot))
  assert.ok(text.includes(`invocation=${CARD_PREFIX} retired=true`))
  assert.ok(text.includes('absent internal/extension/kernel/task_runtime/cpu_quota.go=true'))
  assert.ok(text.includes('successor internal/platform/process/process_start_linux.go=present'))
})

test('S09 未删净会被报出', () => {
  const leaked = verifyRetiredGate(repoRoot, { ...RETIREMENT, absent: [...RETIREMENT.absent, 'internal/platform/process/process_linux.go'] })
  assert.ok(leaked.problems.some((p) => p.includes('已退役实现仍存在')))
})
