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
  EXPECTED_REPLAN_PAYLOAD,
  EXPECTED_STAGES,
  SOURCE_GUARDS,
  caseRows,
  dispatchOrder,
  parseRows,
  replanShape,
  runGoProbe,
  validateSource
} from '../b12-s04-e2e.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B12S04 退出码等于失败面 E2E 登记值', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
})

test('B12S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B12S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B12S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 11, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b12-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B12S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b12-s04-'))
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
})

test('B12S04 端到端：真实重规划经 ProviderRouter 执行一次', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  const provider = cases.provider
  assert.ok(provider, '必须有 provider 派发记录')
  assert.equal(provider.provider, EXPECTED_PROVIDER_ID)
  assert.equal(provider.invokerCalls, '1')
  assert.equal(provider.selection, '2')
  assert.equal(provider.rejections, '1')
  assert.equal(provider.receipt, 'receipted')
  assert.equal(provider.stages, EXPECTED_STAGES)
  assert.ok(String(provider.rejectReason).includes('落地位'))
  for (const [key, value] of Object.entries(EXPECTED_REPLAN_PAYLOAD)) assert.equal(cases.replan[key], value)
})

test('B12S04 无内置与未知回执语义不变', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.nobuiltin.reason, 'no_builtin')
  assert.equal(cases.nobuiltin.invokerCalls, '0')
  assert.equal(cases.nobuiltin.receiptWritten, 'false')
  assert.equal(cases['replay-invoked'].reason, 'rejected')
  assert.equal(cases['replay-invoked'].invokerCalls, '0')
  assert.equal(cases['replay-receipted'].reason, 'unknown')
  assert.equal(cases['replay-receipted'].invokerCalls, '1')
  assert.equal(cases['replay-verified'].receipt, 'verified')
  assert.equal(cases['replay-verified'].invokerCalls, '1')
  assert.equal(cases['replay-verified'].sameOutput, 'true')
})

test('B12S04 派发顺序与重规划形态正确', () => {
  const dispatch = dispatchOrder(repoRoot)
  assert.equal(dispatch.replayBeforeInvoke, true)
  assert.equal(dispatch.receiptBeforeInvoke, true)
  assert.equal(dispatch.advanceAfterInvoke, true)
  const shape = replanShape(repoRoot)
  assert.equal(shape.returns, 5)
  assert.equal(shape.withGoals, 4)
  assert.equal(shape.replanNeverRemovesGoals, true)
  assert.equal(shape.registryKeepsTerminal, true)
})

test('B12S04 探针输出行前缀可解析且不混入其他卡', () => {
  const sample = '=== RUN TestX\nb12-s04 case=provider provider=x\nb12-s03 gate=placement\nPASS'
  const rows = parseRows(sample)
  assert.equal(rows.length, 1)
  assert.ok(rows[0].startsWith('case=provider '))
})

test('B12S04 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w2/B12-S04.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 243)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.replanGuidedGoals, 1)
  assert.equal(report.coverage.terminalDisposition, 'terminal_ignored')
  assert.ok(report.coverage.cases >= 5)
})
