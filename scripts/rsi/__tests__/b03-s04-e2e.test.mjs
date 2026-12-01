import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  DOMAIN_SERVICE_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  EXPECTED_PROVIDER_ID,
  EXPECTED_REJECTED_PROVIDER_ID,
  EXPECTED_REJECT_REASON,
  EXPECTED_STAGES,
  SOURCE_GUARDS,
  caseRows,
  dispatchOrder,
  parseCaseRow,
  runGoProbe,
  validateSource
} from '../b03-s04-e2e.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

let cachedProbe = null

function probe() {
  if (!cachedProbe) cachedProbe = runGoProbe(repoRoot)
  return cachedProbe
}

test('B03S04 退出码等于失败面 E2E 登记值', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
})

test('B03S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B03S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B03S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b03-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B03S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b03-s04-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('router.go')))
})

test('B03S04 端到端派发带 Trace 与三段回执', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const cases = caseRows(result.rows)
  assert.equal(cases.routed.provider, EXPECTED_PROVIDER_ID)
  assert.equal(cases.routed.service, DOMAIN_SERVICE_ID)
  assert.equal(cases.routed.stages, EXPECTED_STAGES)
  assert.equal(cases.routed.invokerCalls, '1')
  assert.equal(cases.routed.selection, '2')
  assert.equal(cases.routed.rejections, '1')
  assert.equal(cases.routed.receipt, 'receipted')
  assert.equal(cases.routed.traceId, 'trace-b03')
  assert.ok(cases.routed.selected.includes('@priority=10@trust=user_trusted'))
})

test('B03S04 拒绝理由原样保留且指向 cloud replica', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const cases = caseRows(result.rows)
  assert.equal(cases.routed.rejectedBy, EXPECTED_REJECTED_PROVIDER_ID)
  assert.equal(cases.routed.rejectReason, EXPECTED_REJECT_REASON)
})

test('B03S04 无该域 provider 时 invoker 零调用', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const cases = caseRows(result.rows)
  assert.equal(cases.nobuiltin.reason, 'no_builtin')
  assert.equal(cases.nobuiltin.sentinel, 'true')
  assert.equal(cases.nobuiltin.invokerCalls, '0')
  assert.equal(cases['replay-verified'].receipt, 'verified')
  assert.equal(cases['replay-verified'].invokerCalls, '1')
  assert.equal(cases['replay-verified'].sameOutput, 'true')
})

test('B03S04 派发顺序保证回执先于调用', () => {
  const order = dispatchOrder(repoRoot)
  assert.equal(order.replayBeforeInvoke, true)
  assert.equal(order.receiptBeforeInvoke, true)
  assert.equal(order.advanceAfterInvoke, true)
})

test('B03S04 拒绝理由解析保留空格与引号', () => {
  const fields = parseCaseRow('provider=com.example.dsh/candidate/memory.consolidation.provider invokerCalls=1 receipt=receipted rejectReason=落地位 "cloud" 与请求要求的 "device" 不一致')
  assert.equal(fields.invokerCalls, '1')
  assert.equal(fields.receipt, 'receipted')
  assert.equal(fields.rejectReason, EXPECTED_REJECT_REASON)
})

test('B03S04 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w1/B03-S04.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 243)
  assert.equal(report.coverage.noBuiltin, 1)
  assert.equal(report.coverage.invokerCalls, 1)
})
