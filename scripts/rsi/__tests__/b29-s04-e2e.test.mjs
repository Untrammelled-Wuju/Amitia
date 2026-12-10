import assert from 'node:assert/strict'
import { mkdtempSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  DEVICE_PROVIDER_ID,
  DOMAIN_SERVICE_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  EXPECTED_OUTPUT,
  EXPECTED_STAGES,
  IN_PROCESS_PATHS,
  SOURCE_GUARDS,
  caseRows,
  dispatchOrder,
  parseCaseRow,
  parseRows,
  probeNetworkTokens,
  runGoProbe,
  scriptNetworkTokens,
  validateSource
} from '../b29-s04-e2e.mjs'
import { cardById, renderEvidence } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B29S04 退出码等于失败面 E2E 登记值', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
})

test('B29S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(IN_PROCESS_PATHS, 2)
  assert.equal(DOMAIN_SERVICE_ID, 'tts.synthesize')
})

test('B29S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B29S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 12, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b29-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B29S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b29-s04-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('providerrouter')))
})

test('B29S04 providerrouter 两条进程内路径端到端成立', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftBehind, false)
  const cases = caseRows(probe.rows)
  const dispatch = cases.dispatch
  const replayVerified = cases['replay-verified']
  const noBuiltin = cases.nobuiltin
  const noMatch = cases.nomatch
  const replayInvoked = cases['replay-invoked']
  const replayReceipted = cases['replay-receipted']
  const rejected = cases.rejected
  assert.equal(dispatch.provider, DEVICE_PROVIDER_ID)
  assert.equal(dispatch.service, DOMAIN_SERVICE_ID)
  assert.equal(dispatch.invokerCalls, '1')
  assert.equal(dispatch.selection, '2')
  assert.equal(dispatch.rejections, '1')
  assert.ok(dispatch.rejectReason.includes('落地位'))
  assert.equal(dispatch.stages, EXPECTED_STAGES)
  assert.equal(dispatch.receipt, 'receipted')
  assert.equal(dispatch.traceValid, 'true')
  assert.equal(dispatch.outputContains, 'true')
  assert.equal(replayVerified.receipt, 'verified')
  assert.equal(replayVerified.invokerCalls, '1')
  assert.equal(replayVerified.sameOutput, 'true')
  assert.equal(noBuiltin.reason, 'no_builtin')
  assert.equal(noBuiltin.sentinel, 'true')
  assert.equal(noBuiltin.invokerCalls, '0')
  assert.equal(noBuiltin.traceService, DOMAIN_SERVICE_ID)
  assert.equal(noMatch.reason, 'no_builtin')
  assert.equal(noMatch.invokerCalls, '0')
  assert.equal(replayInvoked.reason, 'rejected')
  assert.equal(replayInvoked.invokerCalls, '0')
  assert.equal(replayReceipted.reason, 'unknown')
  assert.equal(replayReceipted.invokerCalls, '1')
  assert.equal(rejected.reason, 'rejected')
  assert.equal(rejected.invokerCalls, '0')
})

test('B29S04 派发顺序：守卫前、回执落库前、前进在后', () => {
  const order = dispatchOrder(repoRoot)
  assert.equal(order.replayBeforeInvoke, true)
  assert.equal(order.receiptBeforeInvoke, true)
  assert.equal(order.advanceAfterInvoke, true)
})

test('B29S04 用例行解析保留取尾理由字段', () => {
  const rows = parseRows('b29-s04 case=dispatch provider=a service=b rejectReason=落地位 "x" 不一致\nb29-s03 gate=placement')
  assert.equal(rows.length, 1)
  const parsed = caseRows(rows)
  assert.equal(parsed.dispatch.provider, 'a')
  assert.equal(parsed.dispatch.rejectReason, '落地位 "x" 不一致')
  assert.deepEqual(parseCaseRow('provider=a invokerCalls=1'), { provider: 'a', invokerCalls: '1' })
})

test('B29S04 探针与脚本均不含网络调用符号', () => {
  assert.deepEqual(probeNetworkTokens(), [])
  assert.deepEqual(scriptNetworkTokens(), [])
  assert.equal(EXPECTED_OUTPUT, 'audio-frame-ready')
})
