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
  SOURCE_GUARDS,
  crossCheckInventory,
  validateSource
} from '../b03-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B03S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B03S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B03S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B03S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b03-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B03S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b03-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('memory_consolidation.go')))
})

test('B03S01 入口清单非空且 UNMAPPED 逐条给原因', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  assert.ok(coverage.entries > 0)
  assert.equal(coverage.unmapped, coverage.unmappedReasons.length)
  for (const reason of coverage.unmappedReasons) assert.ok(reason.length > 0)
  assert.equal(scan.scannedFiles.length, card.anchors.length)
  for (const entry of scan.entries) {
    assert.ok(entry.symbol.length > 0)
    assert.ok(['method', 'function', 'type'].includes(entry.kind))
    assert.ok(entry.sideEffects.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(Array.isArray(entry.permissions))
    assert.ok(Array.isArray(entry.routeRegistrations))
  }
})

test('B03S01 落库入口有生产调用方，只读报告入口记 UNMAPPED', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  const worker = scan.entries.find((entry) => entry.symbol === '(*Engine).ConsolidateOwnedMemories')
  const report = scan.entries.find((entry) => entry.symbol === '(*Engine).OwnedMemoryConsolidation')
  assert.ok(worker, '锚点必须扫描出 ConsolidateOwnedMemories')
  assert.ok(report, '锚点必须扫描出 OwnedMemoryConsolidation')
  assert.ok(worker.callers.length > 0)
  assert.ok(!coverage.unmappedSymbols.includes('(*Engine).ConsolidateOwnedMemories'))
  assert.equal(report.callers.length, 0)
  assert.ok(coverage.unmappedSymbols.includes('(*Engine).OwnedMemoryConsolidation'))
})

test('B03S01 入口扫描可重复且排序稳定', () => {
  const forward = scanEntries(repoRoot, card.anchors)
  const reversed = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(reversed.entries))
  const key = (file, line) => `${file}:${String(line).padStart(6, '0')}`
  const keys = forward.entries.map((entry) => key(entry.file, entry.line))
  assert.deepEqual(keys, [...keys].sort())
  for (const entry of forward.entries) {
    const callerKeys = entry.callers.map((caller) => key(caller.file, caller.line))
    assert.deepEqual(callerKeys, [...callerKeys].sort())
  }
})

test('B03S01 路由级盘点交叉校验自洽', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.equal(result.found, false)
  assert.ok(result.rows.some((row) => row.includes('路由级盘点无该域')))
})

test('B03S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w1/B03-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.equal(report.coverage.routeRegistrations, 0)
  assert.ok(report.coverage.workerCallers > 0)
  assert.equal(report.coverage.reportCallers, 0)
})
