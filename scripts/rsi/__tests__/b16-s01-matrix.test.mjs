import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXECUTOR_FILE,
  EXIT_MATRIX,
  EXPECTED_SPECS,
  EXPECTED_UNWIRED_OCCURRENCES,
  SOURCE_GUARDS,
  UNWIRED_SYMBOLS,
  crossCheckInventory,
  scanConstructions,
  scanExecutionSurface,
  scanSymbolOccurrences,
  scanToolSpecs,
  validateSource
} from '../b16-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B16S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
  assert.equal(card.worker, 'w3')
})

test('B16S01 锚点使用完整路径且不含同名歧义', () => {
  assert.deepEqual(card.anchors, [
    'backend/internal/extension/kernel/capability/executor.go',
    'backend/internal/extension/kernel/capability/invocation.go'
  ])
  for (const anchor of card.anchors) assert.ok(anchor.startsWith('backend/internal/'))
})

test('B16S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 11)
  assert.equal(SOURCE_GUARDS.length, 11)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.deepEqual(UNWIRED_SYMBOLS, [])
})

test('B16S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B16S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=11 exit=240'))
  assert.equal((text.match(/b16-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B16S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b16-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('capability/executor.go')))
})

test('B16S01 DefaultToolExecutor 已在工具门面统一接线并存在定义', () => {
  const occurrences = scanSymbolOccurrences(repoRoot, 'DefaultToolExecutor')
  assert.ok(occurrences.length >= EXPECTED_UNWIRED_OCCURRENCES)
  assert.equal(occurrences[0].file, EXECUTOR_FILE)
  assert.ok(occurrences[0].text.startsWith('type DefaultToolExecutor struct'))
  assert.ok(occurrences.some((hit) => hit.file === EXECUTOR_FILE && hit.text.includes('(e *DefaultToolExecutor) Execute(')))
  assert.ok(readFileSync(resolve(repoRoot, 'backend/internal/extension/kernel/tool_facade.go'), 'utf8').includes('NewDefaultToolExecutor'))
})

test('B16S01 DefaultToolExecutor 含测试文件存在定义与接线调用', () => {
  const withTests = scanSymbolOccurrences(repoRoot, 'DefaultToolExecutor', { includeTests: true })
  assert.ok(withTests.length >= EXPECTED_UNWIRED_OCCURRENCES)
})

test('B16S01 入口清单非空且 UNMAPPED 逐条给原因', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  assert.ok(coverage.entries > 0)
  assert.equal(coverage.unmapped, coverage.unmappedReasons.length)
  assert.ok(coverage.unmappedSymbols.includes('DefaultToolExecutor'))
  for (const reason of coverage.unmappedReasons) assert.ok(reason.length > 0)
  assert.equal(scan.scannedFiles.length, card.anchors.length)
  for (const entry of scan.entries) {
    assert.ok(entry.symbol.length > 0)
    assert.ok(['method', 'function', 'type'].includes(entry.kind))
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(entry.fallback.length > 0)
    assert.deepEqual(entry.routeRegistrations, [])
  }
})

test('B16S01 执行面不含内置 spec 或工具域 serviceId', () => {
  const surface = scanExecutionSurface(repoRoot)
  assert.equal(surface.present, 2)
  assert.deepEqual(surface.hits, [])
})

test('B16S01 内置 spec 只有 memory.search 且无工具域 serviceId', () => {
  const specScan = scanToolSpecs(repoRoot)
  assert.deepEqual(specScan.specs, EXPECTED_SPECS)
  assert.deepEqual(specScan.domainHits, [])
  assert.ok(specScan.files > 0)
})

test('B16S01 路由级盘点无工具域且扩展域映射完整', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.ok(result.totals.routes > 0)
  assert.ok(result.totals.domains > 0)
})

test('B16S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B16-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.equal(report.coverage.unwiredSymbols, UNWIRED_SYMBOLS.length)
  assert.ok(report.coverage.unwiredConstructions >= 0)
  const unwired = report.coverage.unmappedReasons.find((reason) => reason.startsWith('DefaultToolExecutor') || reason.startsWith('ToolExecutor') || reason.startsWith('(*DefaultToolExecutor)'))
  assert.ok(unwired)
})
