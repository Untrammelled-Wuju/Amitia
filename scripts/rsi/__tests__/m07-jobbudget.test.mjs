import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { verifyRetiredGate, renderRetiredEvidence } from '../lib/retired-gate.mjs'
import { CARD_PREFIX, EXIT_JOBBUDGET, RETIREMENT, runRetirement, validateSource } from '../m07-s11-jobbudget.mjs'

test('S11 退出码为该步独占', () => assert.equal(EXIT_JOBBUDGET, 83))

test('S11 退役规格固定', () => {
  assert.ok(RETIREMENT.absent.includes('internal/extension/kernel/task_runtime/job_budget.go'))
  assert.ok(RETIREMENT.orphanSymbols.includes('PlanJobBudget'))
  assert.equal(RETIREMENT.successors[0].symbol, 'validateCloudHostResourceLimits')
})

test('S11 真实仓库通过退役核验', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('S11 退役证据行渲染', () => {
  const text = renderRetiredEvidence(CARD_PREFIX, RETIREMENT, runRetirement(repoRoot))
  assert.ok(text.includes(`invocation=${CARD_PREFIX} retired=true`))
  assert.ok(text.includes('absent internal/extension/kernel/task_runtime/job_budget.go=true'))
})

test('S11 未删净会被报出', () => {
  const leaked = verifyRetiredGate(repoRoot, { ...RETIREMENT, absent: [...RETIREMENT.absent, 'internal/extension/kernel/task_runtime/models.go'] })
  assert.ok(leaked.problems.some((p) => p.includes('已退役实现仍存在')))
})
