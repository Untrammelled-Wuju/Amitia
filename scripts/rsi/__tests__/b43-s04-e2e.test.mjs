import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  CONTROL_SERVICE_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  SOURCE_GUARDS,
  UI_SERVICE_IDS,
  caseRows,
  runFallbackChainProbe,
  runGoProbe,
  serviceRows,
  validateSource
} from '../b43-s04-e2e.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B43S04 退出码等于失败面 E2E 登记值且负向为 N3', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
  assert.equal(card.negative, 'N3')
})

test('B43S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 5)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(UI_SERVICE_IDS.length, 2)
})

test('B43S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B43S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 5, status: 'PASSED' })
  assert.ok(text.includes('rows=5 exit=243'))
  assert.equal((text.match(/b43-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B43S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b43-s04-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('router.go')))
})

test('B43S04 Go 探针返回 no_builtin 且 invokerCalls 零增量', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.catalog.extPageFound, 'false')
  assert.equal(cases.catalog.pageProvFound, 'false')
  assert.equal(cases.control.provider, `builtin.core/core/${CONTROL_SERVICE_ID}`)
  assert.equal(cases.control.invokerCalls, '1')
  const bySvc = serviceRows(probe.rows, 'nobuiltin')
  for (const svc of UI_SERVICE_IDS) {
    assert.equal(bySvc[svc]?.reason, 'no_builtin')
    assert.equal(bySvc[svc]?.sentinel, 'true')
    assert.equal(bySvc[svc]?.invokerCalls, '0')
    assert.equal(bySvc[svc]?.controlInvokerCalls, '1')
  }
})

test('B43S04 无插件或运行异常时 fallbackChain 确定推进并回退内建页面', () => {
  const fallback = runFallbackChainProbe(repoRoot)
  assert.equal(fallback.chainSafe, true)
  assert.equal(fallback.advanceMonotonic, true)
  assert.equal(fallback.tabFallbackSafe, true)
})

test('B43S04 内建扩展中心路由始终注册可用', () => {
  const fallback = runFallbackChainProbe(repoRoot)
  assert.equal(fallback.hasExtensionsRoute, true)
})

test('B43S04 默认构建不含探针残余文件', () => {
  assert.equal(existsSync(resolve(repoRoot, 'backend/internal/extension/kernel/providerrouter/zz_rsi_b43_router_probe_test.go')), false)
})

test('B43S04 已落盘报告通过 schema 校验', () => {
  const reportFile = artifactPath(repoRoot, card)
  if (!existsSync(reportFile)) return
  const report = JSON.parse(readFileSync(reportFile, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
})
