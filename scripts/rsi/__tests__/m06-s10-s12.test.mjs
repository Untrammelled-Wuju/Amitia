import assert from 'node:assert/strict'
import { test } from 'node:test'
import { CONFIG as S10 } from '../m06-s10-activation-merge.mjs'
import { CONFIG as S11 } from '../m06-s11-uninstall-cleanup.mjs'
import { parseCounts, parseRows, runGate, validateEvidence } from '../lib/m06-completion-gate.mjs'
import { verifyRetiredGate, renderRetiredEvidence } from '../lib/retired-gate.mjs'
import { CARD_PREFIX as S12_PREFIX, EXIT_HOT_GRANT, RETIREMENT as S12, runRetirement as runS12, validateSource as validateS12 } from '../m06-s12-hot-grant.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('M06 S10-S12 退出码、模式与证据数量固定', () => {
  assert.equal(S10.exitCode, 74)
  assert.equal(S11.exitCode, 75)
  assert.equal(EXIT_HOT_GRANT, 76)
  assert.equal(S10.rows.length, 1)
  assert.equal(S11.rows.length, 2)
  assert.equal(S12.absent.length, 2)
})

test('M06 行解析与测试计数稳定', () => {
  const log = [
    '--- PASS: A',
    '    test.go:1: m06-s10 concurrent workers=20 spawn_calls=1 invokes=20',
    '    test.go:2: m06-s10-detail ignored',
    '--- PASS: B'
  ].join('\n')
  assert.deepEqual(parseRows(log, 's10'), ['concurrent workers=20 spawn_calls=1 invokes=20'])
  assert.deepEqual(parseCounts(log), { passed: 2, failed: 0 })
})

test('M06 S10 并发激活门禁运行通过', () => {
  const evidence = runGate(S10, repoRoot)
  assert.deepEqual(validateEvidence(S10, evidence), [])
})

test('M06 S11 卸载清理门禁运行通过', () => {
  const evidence = runGate(S11, repoRoot)
  assert.deepEqual(validateEvidence(S11, evidence), [])
})

test('M06 S12 Hot 授权退役核验通过', () => {
  assert.deepEqual(validateS12(repoRoot), [])
  const evidence = runS12(repoRoot)
  const text = renderRetiredEvidence(S12_PREFIX, S12, evidence)
  assert.ok(text.includes(`invocation=${S12_PREFIX} retired=true`))
  assert.ok(text.includes('absent internal/extension/kernel/enablement/hot.go=true'))
})

test('M06 S12 未删净会被报出', () => {
  const leaked = verifyRetiredGate(repoRoot, { ...S12, absent: [...S12.absent, 'internal/extension/kernel/enablement/install.go'] })
  assert.ok(leaked.problems.some((p) => p.includes('已退役实现仍存在')))
})

test('M06 门禁能拒绝缺行、失败数量与源码守卫漂移', () => {
  const evidence = runGate(S10, repoRoot)
  assert.ok(validateEvidence(S10, { ...evidence, rows: [] }).some((item) => item.includes('missing evidence row')))
  assert.ok(validateEvidence(S10, { ...evidence, counts: { passed: 0, failed: 1 } }).some((item) => item.includes('failed=')))
  const guards = evidence.guards.map((guard, index) => index === 0 ? { ...guard, text: '' } : guard)
  assert.ok(validateEvidence(S10, { ...evidence, guards }).some((item) => item.includes('missing type activationFlight struct')))
})
