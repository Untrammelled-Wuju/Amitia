import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { verifyRetiredGate, renderRetiredEvidence } from '../lib/retired-gate.mjs'
import { CARD_PREFIX, EXIT_QUOTA, RETIREMENT, runRetirement, validateSource } from '../m07-s04-quota.mjs'

test('S04 退出码为该步独占', () => assert.equal(EXIT_QUOTA, 76))

test('S04 退役规格固定', () => {
  assert.ok(RETIREMENT.absent.includes('internal/extension/kernel/task_runtime/quota_schema.go'))
  assert.ok(RETIREMENT.absent.includes('internal/extension/kernel/task_runtime/quota_schema_test.go'))
  assert.ok(RETIREMENT.orphanSymbols.includes('QuotaLedger'))
  assert.equal(RETIREMENT.successors[0].symbol, 'validateCloudHostResourceLimits')
})

test('S04 真实仓库通过退役核验', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('S04 退役证据行渲染', () => {
  const evidence = runRetirement(repoRoot)
  const text = renderRetiredEvidence(CARD_PREFIX, RETIREMENT, evidence)
  assert.ok(text.includes(`invocation=${CARD_PREFIX} retired=true`))
  assert.ok(text.includes('absent internal/extension/kernel/task_runtime/quota_schema.go=true'))
  assert.ok(text.includes('successor internal/extension/kernel/task_runtime/host_resource_admission.go=present'))
  assert.ok(text.includes('successor_tests ./internal/extension/kernel/task_runtime -run TestRound2[67] exit=0'))
})

test('S04 未删净或后继缺失会被报出', () => {
  const leaked = verifyRetiredGate(repoRoot, { ...RETIREMENT, absent: [...RETIREMENT.absent, 'internal/extension/kernel/task_runtime/models.go'] })
  assert.ok(leaked.problems.some((p) => p.includes('已退役实现仍存在')))
  const missingSuccessor = verifyRetiredGate(repoRoot, { ...RETIREMENT, successors: [{ file: 'internal/extension/kernel/task_runtime/absent.go', symbol: 'X' }] })
  assert.ok(missingSuccessor.problems.some((p) => p.includes('后继锚点缺失')))
})
