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
  SAME_NAME_TRAPS,
  SOURCE_GUARDS,
  UNIQUE_NAME_WATCH,
  crossCheckInventory,
  domainLeakScan,
  sameNameAudit,
  validateSource
} from '../b08-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B08S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B08S01 锚点全部为完整路径且只落在 prompt 包', () => {
  assert.deepEqual(card.anchors, ['backend/internal/prompt/builder_context.go', 'backend/internal/prompt/memory_inject.go'])
  for (const anchor of card.anchors) assert.ok(anchor.startsWith('backend/internal/prompt/'))
})

test('B08S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 4)
})

test('B08S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B08S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 12, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b08-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B08S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b08-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('backend/internal/prompt/memory_inject.go')))
})

test('B08S01 锚点文件名唯一且同名家族逐条登记', () => {
  const audit = sameNameAudit(repoRoot)
  assert.deepEqual(audit.problems, [])
  for (const name of UNIQUE_NAME_WATCH) {
    assert.deepEqual(audit.peers[name], [`backend/internal/prompt/${name}`])
  }
  for (const name of SAME_NAME_TRAPS) {
    const matched = audit.peers[name]
    assert.equal(matched, undefined)
  }
  assert.ok(audit.rows.some((row) => row.includes('builder.go 同名 3 处')))
})

test('B08S01 入口清单非空、限定锚点且 UNMAPPED 逐条给原因', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  assert.ok(coverage.entries > 0)
  assert.equal(coverage.unmapped, coverage.unmappedReasons.length)
  for (const reason of coverage.unmappedReasons) assert.ok(reason.length > 0)
  assert.equal(scan.scannedFiles.length, card.anchors.length)
  const allowed = new Set(card.anchors)
  for (const entry of scan.entries) assert.ok(allowed.has(entry.file))
  for (const entry of scan.entries) {
    assert.ok(entry.symbol.length > 0)
    assert.ok(['method', 'function', 'type'].includes(entry.kind))
    assert.ok(entry.sideEffects.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(Array.isArray(entry.permissions))
    assert.ok(Array.isArray(entry.routeRegistrations))
  }
})

test('B08S01 上下文注入与记忆注入入口都有生产调用方', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const context = scan.entries.find((entry) => entry.symbol === 'appendContextSections')
  const inject = scan.entries.find((entry) => entry.symbol === 'BuildMemoryInjectRawSection')
  assert.ok(context)
  assert.ok(inject)
  assert.ok(context.callers.some((caller) => caller.file === 'backend/internal/prompt/builder.go'))
  assert.ok(inject.callers.some((caller) => caller.file === 'backend/internal/chat/memory_integration.go'))
  assert.equal(context.routeRegistrations.length, 0)
  assert.equal(inject.routeRegistrations.length, 0)
})

test('B08S01 入口扫描可重复且排序稳定', () => {
  const forward = scanEntries(repoRoot, card.anchors)
  const reversed = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(reversed.entries))
  const key = (file, line) => `${file}:${String(line).padStart(6, '0')}`
  const keys = forward.entries.map((entry) => key(entry.file, entry.line))
  assert.deepEqual(keys, [...keys].sort())
})

test('B08S01 契约目录无本域 provider 声明', () => {
  const leak = domainLeakScan(repoRoot)
  assert.deepEqual(leak.problems, [])
  assert.equal(leak.hits, 0)
})

test('B08S01 路由级盘点交叉校验自洽且无该域', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.equal(result.found, false)
  assert.ok(result.rows.some((row) => row.includes('路由级盘点无 prompt/context 域')))
})

test('B08S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w2/B08-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.equal(report.coverage.entries, coverageOf(scanEntries(repoRoot, card.anchors)).entries)
})
