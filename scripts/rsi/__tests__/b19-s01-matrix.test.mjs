import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  ACQUISITION_DIR,
  ACQUISITION_MODEL_NAMES,
  ACQUISITION_TOOL_IDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  EXPECTED_SPECS,
  EXPECTED_TAGGED_FILES,
  EXPECTED_TEST_FILE_SKIPS,
  SOURCE_GUARDS,
  TEST_ONLY_SYMBOLS,
  WIRED_PRODUCTION_SYMBOLS,
  WIRING_POINTS,
  auditRouteRegistrations,
  crossCheckInventory,
  scanBuildTags,
  scanNetworkSideEffects,
  scanTestOnly,
  validateSource
} from '../b19-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B19S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
  assert.equal(card.worker, 'w3')
})

test('B19S01 锚点为目录型完整路径', () => {
  assert.deepEqual(card.anchors, ['backend/internal/extension/kernel/capability/acquisition/'])
  assert.ok(card.anchors[0].endsWith('/'))
})

test('B19S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 11)
  assert.equal(SOURCE_GUARDS.length, 10)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(WIRING_POINTS.length, 6)
  assert.equal(TEST_ONLY_SYMBOLS.length, 3)
  assert.equal(WIRED_PRODUCTION_SYMBOLS.length, 3)
  assert.deepEqual(ACQUISITION_TOOL_IDS, ['acquisition/capability/find', 'acquisition/capability/acquire'])
  assert.deepEqual(ACQUISITION_MODEL_NAMES, ['find_capability', 'acquire_capability'])
})

test('B19S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B19S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 13, status: 'PASSED' })
  assert.ok(text.includes('rows=11 exit=240'))
  assert.equal((text.match(/b19-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B19S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b19-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('acquisition/service.go')))
})

test('B19S01 入口清单非空、跳过项逐条给原因', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  assert.ok(coverage.entries > 0)
  assert.equal(coverage.unmapped, coverage.unmappedReasons.length)
  assert.ok(scan.scannedFiles.length > 0)
  assert.equal(scan.skipped.length, EXPECTED_TEST_FILE_SKIPS)
  for (const item of scan.skipped) {
    assert.ok(item.reason.length > 0)
    assert.ok(item.reason.includes('测试文件不是生产入口'))
  }
  for (const entry of scan.entries) {
    assert.ok(entry.symbol.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(entry.fallback.length > 0)
  }
})

test('B19S01 无隔离构建标签且全目录参与默认编译', () => {
  const tags = scanBuildTags(repoRoot)
  assert.equal(tags.tagged.length, EXPECTED_TAGGED_FILES)
  assert.equal(tags.total, 56)
  assert.deepEqual(tags.tags, [])
})

test('B19S01 测试独占符号确实没有生产调用方', () => {
  const rows = scanTestOnly(repoRoot, TEST_ONLY_SYMBOLS)
  assert.equal(rows.length, TEST_ONLY_SYMBOLS.length)
  for (const item of rows) {
    assert.equal(item.production, 0, `${item.symbol} 已有生产调用方，UNMAPPED 记账过期`)
    assert.ok(item.tests > 0, `${item.symbol} 连测试调用都没有`)
  }
})

test('B19S01 出网副作用在默认构建内具名登记', () => {
  const files = scanNetworkSideEffects(repoRoot)
  assert.ok(files.length > 0)
  for (const file of files) assert.ok(file.startsWith(ACQUISITION_DIR))
})

test('B19S01 路由命中全部来自路由文件而非锚点', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const audit = auditRouteRegistrations(scan)
  assert.deepEqual(audit.fromAnchors, [])
  // 窗口启发式会把路由文件中的通用方法名调用（riskLevel/Method）归入命中；卡片只要求全部来自路由文件，不要求符号白名单固定。
  assert.deepEqual(audit.symbols, ['(*PolicyEngine).riskLevel', '(*ProvisionedInstaller).Method', '(AcquisitionRequest).ConversationID'])
})

test('B19S01 路由级盘点无能力获取专属域', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.ok(result.totals.routes > 0)
  assert.ok(result.rows.some((row) => row.includes('无能力获取专属域')))
})

test('B19S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B19-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.equal(report.coverage.taggedFiles, EXPECTED_TAGGED_FILES)
  assert.equal(report.coverage.testOnlySymbols, TEST_ONLY_SYMBOLS.length)
  assert.ok(report.coverage.networkSideEffectFiles > 0)
  const reasons = report.coverage.unmappedReasons.join('\n')
  assert.ok(reasons.includes('已实现未接线'))
  assert.ok(!reasons.includes('带构建标签'))
  assert.deepEqual(
    [...new Set(report.coverage.unmappedReasons.map((reason) => reason.length > 0))],
    [true]
  )
  assert.ok(report.rows.some((row) => row.includes('接线点全部命中')))
})
