import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  EXPECTED_PROVIDER_ID,
  EXPECTED_REJECT_GATE,
  EXPECTED_REJECT_REASON,
  EXPECTED_SELECTED,
  EXPECTED_SERVICE_ID,
  EXPECTED_STAGES,
  SOURCE_GUARDS,
  caseRows,
  dispatchOrder,
  parseCaseRow,
  runGoProbe,
  validateSource
} from '../b14-s04-e2e.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B14S04 退出码等于失败面 E2E 登记值', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
})

test('B14S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 7)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B14S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B14S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 9, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b14-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B14S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b14-s04-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('providerrouter/router.go')))
})

test('B14S04 端到端派发与无内置路径满足证据要求', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.dispatch.provider, EXPECTED_PROVIDER_ID)
  assert.equal(cases.dispatch.service, EXPECTED_SERVICE_ID)
  assert.equal(cases.dispatch.selected, EXPECTED_SELECTED)
  assert.equal(cases.dispatch.selection, '2')
  assert.equal(cases.dispatch.rejections, '1')
  assert.equal(cases.dispatch.rejectGate, EXPECTED_REJECT_GATE)
  assert.equal(cases.dispatch.rejectReason, EXPECTED_REJECT_REASON)
  assert.equal(cases.dispatch.receipt, 'receipted')
  assert.equal(cases.dispatch.stages, EXPECTED_STAGES)
  assert.equal(cases.dispatch.invokerCalls, '1')
  assert.equal(cases['replay-verified'].receipt, 'verified')
  assert.equal(cases['replay-verified'].invokerCalls, '1')
  assert.equal(cases['replay-verified'].sameOutput, 'true')
  assert.equal(cases.nobuiltin.reason, 'no_builtin')
  assert.equal(cases.nobuiltin.sentinel, 'true')
  assert.equal(cases.nobuiltin.invokerCalls, '0')
  assert.equal(cases.nobuiltin.hasTrace, 'true')
  assert.equal(cases.unavailable.reason, 'unavailable')
  assert.equal(cases.unavailable.invokerCalls, '0')
  assert.equal(cases.unavailable.rejectGate, EXPECTED_REJECT_GATE)
})

test('B14S04 派发顺序保证回执先于调用', () => {
  const order = dispatchOrder(repoRoot)
  assert.equal(order.replayBeforeInvoke, true)
  assert.equal(order.receiptBeforeInvoke, true)
  assert.equal(order.advanceAfterInvoke, true)
})

test('B14S04 解析保留含空格的拒绝理由', () => {
  const parsed = parseCaseRow('provider=com.example.dsh/primary/agent.route rejections=1 rejectReason=落地位 "cloud" 与请求要求的 "device" 不一致')
  assert.equal(parsed.provider, 'com.example.dsh/primary/agent.route')
  assert.equal(parsed.rejections, '1')
  assert.equal(parsed.rejectReason, EXPECTED_REJECT_REASON)
})

test('B14S04 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B14-S04.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 243)
  assert.equal(report.coverage.noBuiltin, 1)
})
