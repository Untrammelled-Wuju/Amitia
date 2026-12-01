import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  EXPECTED_NO_ADAPTER_MESSAGE,
  EXPECTED_NO_DISPATCHER_MESSAGE,
  EXPECTED_PROVIDER_ID,
  EXPECTED_SELECTED,
  EXPECTED_SERVICE_ID,
  EXPECTED_STAGES,
  SOURCE_GUARDS,
  caseRows,
  dispatchOrder,
  parseCaseRow,
  pipelineOrder,
  validateSource
} from '../b16-s04-e2e.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B16S04 退出码等于失败面 E2E 登记值', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
  assert.equal(card.worker, 'w3')
})

test('B16S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 10)
  assert.equal(ABSENT_GUARDS.length, 4)
})

test('B16S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B16S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 11, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b16-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B16S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b16-s04-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('providerrouter/receipt.go')))
})

test('B16S04 用例行解析能把带空格的拒绝文案留在 message 字段', () => {
  const row = 'case=pipeline-no-adapter status=failed code=runtime_unavailable adapterCalls=0 message=no adapter for runtime: probe-runtime'
  const parsed = caseRows([row])['pipeline-no-adapter']
  assert.equal(parsed.status, 'failed')
  assert.equal(parsed.code, 'runtime_unavailable')
  assert.equal(parsed.adapterCalls, '0')
  assert.equal(parsed.message, EXPECTED_NO_ADAPTER_MESSAGE)
})

test('B16S04 用例行解析保留其他字段', () => {
  const fields = parseCaseRow('receipt=verified invokerCalls=1 sameOutput=true')
  assert.deepEqual(fields, { receipt: 'verified', invokerCalls: '1', sameOutput: 'true' })
})

test('B16S04 派发与执行次序在源码中可判定', () => {
  const routerOrder = dispatchOrder(repoRoot)
  assert.equal(routerOrder.replayBeforeInvoke, true)
  assert.equal(routerOrder.receiptBeforeInvoke, true)
  assert.equal(routerOrder.advanceAfterInvoke, true)
  const execOrder = pipelineOrder(repoRoot)
  assert.equal(execOrder.permissionBeforeDispatch, true)
  assert.equal(execOrder.durationAfterDispatch, true)
  assert.equal(execOrder.auditAfterDispatch, true)
})

test('B16S04 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B16-S04.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 243)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.pipeline, 1)
  assert.equal(report.coverage.dispatch, 1)
  assert.equal(report.coverage.noBuiltin, 1)
  assert.equal(report.coverage.invokerCalls, 1)
  assert.equal(report.coverage.adapterCalls, 1)
  const rows = report.rows.join('\n')
  assert.ok(rows.includes(EXPECTED_SERVICE_ID))
  assert.ok(rows.includes(EXPECTED_PROVIDER_ID))
  assert.ok(rows.includes(EXPECTED_SELECTED))
  assert.ok(rows.includes(EXPECTED_STAGES))
  assert.ok(rows.includes(EXPECTED_NO_ADAPTER_MESSAGE))
  assert.ok(rows.includes(EXPECTED_NO_DISPATCHER_MESSAGE))
})
