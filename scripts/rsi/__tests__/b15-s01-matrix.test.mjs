import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  EXPECTED_SPECS,
  SOURCE_GUARDS,
  UNWIRED_SYMBOLS,
  crossCheckInventory,
  routeDependencyScan,
  scanReferences,
  scanToolSpecs,
  validateSource
} from '../b15-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B15S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
  assert.equal(card.worker, 'w3')
})

test('B15S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 4)
})

test('B15S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B15S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b15-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B15S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b15-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('capability/registry.go')))
})

test('B15S01 入口清单非空且 UNMAPPED 逐条给原因', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  assert.ok(coverage.entries > 0)
  assert.equal(coverage.unmapped, coverage.unmappedReasons.length)
  assert.ok(coverage.unmappedSymbols.includes('(*ToolExposureManager).SelectForTask'))
  for (const reason of coverage.unmappedReasons) assert.ok(reason.length > 0)
  assert.equal(scan.scannedFiles.length, card.anchors.length)
  for (const entry of scan.entries) {
    assert.ok(entry.symbol.length > 0)
    assert.ok(['method', 'function', 'type'].includes(entry.kind))
    assert.ok(entry.stateOwner.includes('@'))
    assert.deepEqual(entry.routeRegistrations, [])
  }
})

test('B15S01 未接线符号确实没有生产构造调用点', () => {
  for (const symbol of UNWIRED_SYMBOLS) {
    const hits = scanReferences(repoRoot, new RegExp(`(?<![A-Za-z0-9_])${symbol}\\s*\\(`), [
      'backend/internal/extension/kernel/capability/exposure.go',
      'backend/internal/extension/kernel/agentcontext/builder.go'
    ])
    assert.deepEqual(hits, [], `${symbol} 已出现生产装配点，UNMAPPED 记账过期`)
  }
})

test('B15S01 路由级盘点无工具域且扩展域映射完整', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.deepEqual(result.forbidden, [])
  assert.ok(result.totals.routes > 0)
  assert.ok(result.rows.some((row) => row.includes('无 tool/capability 专属域')))
})

test('B15S01 Host API 路由只声明注册表依赖而未使用', () => {
  const routeDeps = routeDependencyScan(repoRoot)
  assert.equal(routeDeps.declared, true)
  assert.equal(routeDeps.uses, 0)
})

test('B15S01 内置 spec 只有 memory.search 且无 tool 域 serviceId', () => {
  const specScan = scanToolSpecs(repoRoot)
  assert.deepEqual(specScan.specs, EXPECTED_SPECS)
  assert.deepEqual(specScan.domainHits, [])
  assert.ok(specScan.files > 0)
})

test('B15S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B15-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.equal(report.coverage.unwiredSymbols, UNWIRED_SYMBOLS.length)
})
