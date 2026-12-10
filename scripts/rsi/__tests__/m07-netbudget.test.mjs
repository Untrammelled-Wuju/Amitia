import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { verifyRetiredGate, renderRetiredEvidence } from '../lib/retired-gate.mjs'
import { CARD_PREFIX, EXIT_NETBUDGET, RETIREMENT, runRetirement, validateSource } from '../m07-s13-netbudget.mjs'

test('S13 退出码为该步独占', () => assert.equal(EXIT_NETBUDGET, 85))

test('S13 退役规格固定', () => {
  assert.ok(RETIREMENT.absent.includes('internal/extension/kernel/task_runtime/network_budget.go'))
  assert.ok(RETIREMENT.orphanSymbols.includes('NetworkBucket'))
  assert.equal(RETIREMENT.successors.length, 0)
})

test('S13 真实仓库通过退役核验', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('S13 退役证据行渲染', () => {
  const text = renderRetiredEvidence(CARD_PREFIX, RETIREMENT, runRetirement(repoRoot))
  assert.ok(text.includes(`invocation=${CARD_PREFIX} retired=true`))
  assert.ok(text.includes('absent internal/extension/kernel/task_runtime/network_budget.go=true'))
  assert.ok(text.includes('orphan NetworkBucket=none'))
})

test('S13 残留生产引用会被报出', () => {
  const leaked = verifyRetiredGate(repoRoot, { ...RETIREMENT, absent: [...RETIREMENT.absent, 'internal/extension/kernel/task_runtime/models.go'] })
  assert.ok(leaked.problems.some((p) => p.includes('已退役实现仍存在')))
})
