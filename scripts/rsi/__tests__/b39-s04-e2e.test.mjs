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
  SAFE_PROPERTIES,
  SAFE_VALUES,
  SOURCE_GUARDS,
  STYLE_PROBE_PATHS,
  UI_SERVICE_IDS,
  UNSAFE_PROPERTIES,
  UNSAFE_VALUES,
  caseRows,
  parseCaseFields,
  runGoProbe,
  runStylePipelineProbe,
  serviceRows,
  validateSource
} from '../b39-s04-e2e.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B39S04 退出码等于失败面 E2E 登记值且负向为 N3', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
  assert.equal(card.negative, 'N3')
})

test('B39S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 7)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(UI_SERVICE_IDS.length, 2)
  assert.equal(STYLE_PROBE_PATHS.length, 3)
})

test('B39S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B39S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 11, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b39-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B39S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b39-s04-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('router.go')))
})

test('B39S04 UI 样式服务在 ProviderRouter 返回 no_builtin', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.catalog.coreServices, '1')
  assert.equal(cases.catalog.uiServices, '0')
  assert.equal(cases.catalog.tokensFound, 'false')
  assert.equal(cases.catalog.themeFound, 'false')
  assert.equal(cases.catalog.services, CONTROL_SERVICE_ID)
  assert.equal(cases.control.provider, 'builtin.core/core/memory.search')
  assert.equal(cases.control.invokerCalls, '1')
  const byService = serviceRows(probe.rows, 'nobuiltin')
  for (const service of UI_SERVICE_IDS) {
    assert.equal(byService[service]?.reason, 'no_builtin', service)
    assert.equal(byService[service]?.sentinel, 'true', service)
    assert.equal(byService[service]?.invokerCalls, '0', service)
  }
})

test('B39S04 无插件时内建样式与内建页面仍是最终解析结果', () => {
  const pipeline = runStylePipelineProbe(repoRoot)
  const cases = caseRows(pipeline.rows)
  assert.equal(Object.keys(pipeline.empty.tokens).length, 0)
  assert.equal(Object.keys(pipeline.empty.componentVariants).length, 0)
  assert.ok(pipeline.themeWinners.every((row) => row.endsWith('=builtin.b39/theme')))
  assert.ok(pipeline.pageWinners.every((row) => row.endsWith('=builtin.b39/page')))
  assert.equal(cases['tokens-empty'].tokens, '0')
  assert.equal(cases.routes.navItems, '6')
  assert.ok(pipeline.table.routes.length > STYLE_PROBE_PATHS.length)
})

test('B39S04 样式安全判定放行安全项并拒绝危险项', () => {
  const pipeline = runStylePipelineProbe(repoRoot)
  assert.equal(pipeline.safeProperties.length, SAFE_PROPERTIES.length)
  assert.ok(pipeline.safeProperties.every((row) => row.endsWith('=true')))
  assert.equal(pipeline.unsafeProperties.length, UNSAFE_PROPERTIES.length)
  assert.ok(pipeline.unsafeProperties.every((row) => row.endsWith('=false')))
  assert.equal(pipeline.safeValues.length, SAFE_VALUES.length)
  assert.ok(pipeline.safeValues.every((row) => row.endsWith('=true')))
  assert.ok(pipeline.unsafeValues.every((row) => row.endsWith('=false')))
})

test('B39S04 行解析保留尾字段', () => {
  const fields = parseCaseFields('coreServices=1 uiServices=0 services=memory.search,memory.write')
  assert.equal(fields.coreServices, '1')
  assert.equal(fields.services, 'memory.search,memory.write')
})

test('B39S04 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B39-S04.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 243)
  assert.equal(report.coverage.noBuiltin, 2)
  assert.equal(report.coverage.emptyTokens, 0)
  assert.equal(report.coverage.builtinWinners, STYLE_PROBE_PATHS.length * 2)
})
