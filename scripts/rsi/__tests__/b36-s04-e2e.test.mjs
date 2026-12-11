import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  EXPECTED_PROVIDER_ID,
  EXPECTED_REJECTED_PROVIDER_ID,
  EXPECTED_REJECT_REASON,
  EXPECTED_STAGES,
  EXPECTED_CASE_COUNT,
  EXPECTED_OFFLINE_EXEC_STATUS,
  EXPECTED_OFFLINE_EXEC_CODE,
  EXPECTED_WAITING_STATE,
  EXPECTED_WAITING_REASON,
  EXPECTED_DENIED_STATE,
  EXPECTED_DENIED_REASON,
  EXPECTED_EXPIRED_STATE,
  EXPECTED_SIMULATION_CODE,
  EXPECTED_SIMULATION_REASON,
  SOURCE_GUARDS,
  caseRows,
  dispatchOrder,
  parseCaseRow,
  runGoProbe,
  validateSource
} from '../b36-s04-e2e.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B36S04 退出码等于失败面 E2E 登记值', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
})

test('B36S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 11)
  assert.equal(SOURCE_GUARDS.length, 12)
  assert.equal(ABSENT_GUARDS.length, 4)
})

test('B36S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B36S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=11 exit=243'))
  assert.equal((text.match(/b36-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B36S04 只有四条进程内路径且派发命中候选 provider', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(Object.keys(cases).length, EXPECTED_CASE_COUNT)
  assert.equal(cases.routed.provider, EXPECTED_PROVIDER_ID)
  assert.equal(cases.routed.stages, EXPECTED_STAGES)
  assert.equal(cases.routed.observedAtInvoke, 'invoked')
  assert.equal(cases.routed.invokerCalls, '1')
})

test('B36S04 device-offline 定向：远程执行收口且等待队列离线决策原文保留', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const offline = caseRows(probe.rows).offline
  assert.equal(offline.execStatus, EXPECTED_OFFLINE_EXEC_STATUS)
  assert.equal(offline.execCode, EXPECTED_OFFLINE_EXEC_CODE)
  assert.equal(offline.execMessageHas, 'true')
  assert.equal(offline.pending, 'false')
  assert.equal(offline.lookups, '1')
  assert.equal(offline.waitState, EXPECTED_WAITING_STATE)
  assert.equal(offline.waitReason, EXPECTED_WAITING_REASON)
  assert.equal(offline.deniedState, EXPECTED_DENIED_STATE)
  assert.equal(offline.deniedReason, EXPECTED_DENIED_REASON)
  assert.equal(offline.resumeOfflineState, EXPECTED_WAITING_STATE)
  assert.equal(offline.pendingForDevice, '1')
  assert.equal(offline.expiredCount, '1')
  assert.equal(offline.expiredState, EXPECTED_EXPIRED_STATE)
  assert.equal(offline.enqueueOk, 'true')
  assert.equal(offline.resumeOk, 'true')
  assert.equal(offline.simCode, EXPECTED_SIMULATION_CODE)
  assert.equal(offline.simReason, EXPECTED_SIMULATION_REASON)
  assert.equal(offline.simSentinel, 'true')
})

test('B36S04 Trace 保留候选与逐字拒绝理由', () => {
  const probe = runGoProbe(repoRoot)
  const routed = caseRows(probe.rows).routed
  assert.equal(routed.selection, '2')
  assert.equal(routed.rejections, '1')
  assert.equal(routed.rejectedBy, EXPECTED_REJECTED_PROVIDER_ID)
  assert.equal(routed.rejectReason, EXPECTED_REJECT_REASON)
})

test('B36S04 verified 复用不重复调用 invoker 且 unknown 禁止重放', () => {
  const probe = runGoProbe(repoRoot)
  const cases = caseRows(probe.rows)
  assert.equal(cases.routed.replayReceipt, 'verified')
  assert.equal(cases.routed.replayInvokerCalls, '1')
  assert.equal(cases.routed.sameOutput, 'true')
  assert.equal(cases.unknown.reason, 'unknown')
  assert.equal(cases.unknown.sentinel, 'true')
  assert.equal(cases.unknown.invokerCallsBefore, '1')
  assert.equal(cases.unknown.invokerCallsAfter, '1')
})

test('B36S04 无远程执行 provider 时零调用 invoker', () => {
  const probe = runGoProbe(repoRoot)
  const noBuiltin = caseRows(probe.rows).nobuiltin
  assert.equal(noBuiltin.reason, 'no_builtin')
  assert.equal(noBuiltin.sentinel, 'true')
  assert.equal(noBuiltin.invokerCalls, '0')
})

test('B36S04 派发顺序：守卫在调用前、invoked 回执在调用前、receipted 在返回后', () => {
  const order = dispatchOrder(repoRoot)
  assert.equal(order.replayBeforeInvoke, true)
  assert.equal(order.receiptBeforeInvoke, true)
  assert.equal(order.advanceAfterInvoke, true)
})

test('B36S04 探针输出行解析不混入其他卡', () => {
  const row = parseCaseRow('case=routed|provider=a|traceId=trace-b36')
  assert.equal(row.case, 'routed')
  assert.equal(row.provider, 'a')
  assert.equal(row.traceId, 'trace-b36')
})

test('B36S04 已落盘报告通过 schema 校验', () => {
  const reportPath = artifactPath(repoRoot, card)
  if (!existsSync(reportPath)) return
  const report = JSON.parse(readFileSync(reportPath, 'utf8'))
  assert.equal(report.cardId, CARD_ID)
  assert.equal(report.status, 'PASSED')
  assert.deepEqual(verifyReport(report), [])
})
