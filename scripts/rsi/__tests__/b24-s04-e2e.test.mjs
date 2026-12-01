import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  DOMAIN_SERVICE_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  EXPECTED_CASE_COUNT,
  EXPECTED_PROVIDER_ID,
  EXPECTED_REJECTED_PROVIDER_ID,
  EXPECTED_REJECT_REASON,
  EXPECTED_STAGES,
  EXPECTED_TRACE_ID,
  SOURCE_GUARDS,
  caseRows,
  dispatchOrder,
  parseCaseRow,
  parseRows,
  runGoProbe,
  validateSource
} from '../b24-s04-e2e.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

let cachedProbe = null

function probe() {
  if (!cachedProbe) cachedProbe = runGoProbe(repoRoot)
  return cachedProbe
}

test('B24S04 退出码等于失败面 E2E 登记值', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
  assert.equal(card.negative, 'N3')
})

test('B24S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 4)
  assert.equal(EXPECTED_CASE_COUNT, 3)
})

test('B24S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B24S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b24-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B24S04 只有三条进程内路径且派发命中候选 provider', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const cases = caseRows(result.rows)
  assert.deepEqual(Object.keys(cases).sort(), ['nobuiltin', 'routed', 'unknown'])
  const routed = cases.routed
  assert.equal(routed.provider, EXPECTED_PROVIDER_ID)
  assert.equal(routed.service, DOMAIN_SERVICE_ID)
  assert.equal(routed.receipt, 'receipted')
  assert.equal(routed.traceId, EXPECTED_TRACE_ID)
  assert.equal(routed.stages, EXPECTED_STAGES)
})

test('B24S04 Trace 保留候选与逐字拒绝理由', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const routed = caseRows(result.rows).routed
  assert.equal(routed.selection, '2')
  assert.equal(routed.rejections, '1')
  assert.equal(routed.rejectedBy, EXPECTED_REJECTED_PROVIDER_ID)
  assert.equal(routed.rejectReason, EXPECTED_REJECT_REASON)
  assert.ok(routed.selected.includes('@priority=10@trust=user_trusted'))
})

test('B24S04 verified 复用不重复调用 invoker 且 unknown 禁止重放', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const cases = caseRows(result.rows)
  assert.equal(cases.routed.invokerCalls, '1')
  assert.equal(cases.routed.replayInvokerCalls, '1')
  assert.equal(cases.routed.replayReceipt, 'verified')
  assert.equal(cases.routed.sameOutput, 'true')
  assert.equal(cases.unknown.reason, 'unknown')
  assert.equal(cases.unknown.sentinel, 'true')
  assert.equal(cases.unknown.invokerCallsBefore, '1')
  assert.equal(cases.unknown.invokerCallsAfter, '1')
})

test('B24S04 无持续事项域 provider 时零调用 invoker', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const noBuiltin = caseRows(result.rows).nobuiltin
  assert.equal(noBuiltin.reason, 'no_builtin')
  assert.equal(noBuiltin.sentinel, 'true')
  assert.equal(noBuiltin.invokerCalls, '0')
})

test('B24S04 派发顺序：守卫在调用前、invoked 回执在调用前、receipted 在返回后', () => {
  const order = dispatchOrder(repoRoot)
  assert.equal(order.replayBeforeInvoke, true)
  assert.equal(order.receiptBeforeInvoke, true)
  assert.equal(order.advanceAfterInvoke, true)
})

test('B24S04 行解析器按尾字段保留含空格的中文拒绝理由', () => {
  const fields = parseCaseRow('provider=p receipt=receipted rejectReason=落地位 "cloud" 与请求要求的 "device" 不一致')
  assert.equal(fields.provider, 'p')
  assert.equal(fields.receipt, 'receipted')
  assert.equal(fields.rejectReason, '落地位 "cloud" 与请求要求的 "device" 不一致')
  const rows = parseRows('=== RUN T\nb24-s04 case=nobuiltin reason=no_builtin\nb24-s04 case=routed provider=p\nb06-s04 case=routed provider=q\nPASS')
  assert.equal(rows.length, 2)
})

test('B24S04 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w1/B24-S04.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 243)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
})
