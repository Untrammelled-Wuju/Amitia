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
  EXPECTED_PRODUCTION_CALLERS,
  PRODUCTION_CALLER_FILE,
  SAME_NAME_WATCH,
  SOURCE_GUARDS,
  crossCheckInventory,
  domainLeakScan,
  sameNameAudit,
  validateSource
} from '../b07-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B07S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B07S01 锚点全部为完整路径且只落在 prompt 包', () => {
  assert.deepEqual(card.anchors, ['backend/internal/prompt/budget.go', 'backend/internal/prompt/builder.go'])
  for (const anchor of card.anchors) {
    assert.ok(anchor.startsWith('backend/internal/prompt/'))
    assert.ok(anchor.split('/').length > 1)
    assert.notEqual(anchor, anchor.split('/').pop())
  }
})

test('B07S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 4)
})

test('B07S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B07S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 12, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b07-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B07S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b07-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('backend/internal/prompt/budget.go')))
})

test('B07S01 同名文件歧义被逐条排除', () => {
  const audit = sameNameAudit(repoRoot)
  assert.deepEqual(audit.problems, [])
  for (const name of SAME_NAME_WATCH) {
    const matched = audit.peers[name]
    assert.ok(matched.length > 1, `${name} 应存在同名文件`)
    assert.ok(matched.includes(`backend/internal/prompt/${name}`))
    assert.ok(matched.some((file) => !file.startsWith('backend/internal/prompt/')))
  }
})

test('B07S01 入口清单非空、限定锚点且 UNMAPPED 逐条给原因', () => {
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
  const lines = scan.entries.filter((entry) => entry.file === card.anchors[0])
  assert.ok(lines.some((entry) => entry.symbol === 'ApplyBudget'))
  assert.ok(lines.some((entry) => entry.symbol === 'SortSectionsForBudget'))
})

test('B07S01 预算总入口已由 B08 接入生产且调用点唯一', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const entry = scan.entries.find((item) => item.symbol === 'ApplyBudget')
  assert.ok(entry)
  assert.equal(entry.callers.length, EXPECTED_PRODUCTION_CALLERS)
  assert.ok(entry.callers.every((caller) => caller.file === PRODUCTION_CALLER_FILE))
  assert.equal(entry.routeRegistrations.length, 0)
  assert.deepEqual(entry.permissions, [])
})

test('B07S01 入口扫描可重复且排序稳定', () => {
  const forward = scanEntries(repoRoot, card.anchors)
  const reversed = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(reversed.entries))
  const key = (file, line) => `${file}:${String(line).padStart(6, '0')}`
  const keys = forward.entries.map((entry) => key(entry.file, entry.line))
  assert.deepEqual(keys, [...keys].sort())
})

test('B07S01 契约目录无本域 provider 声明', () => {
  const leak = domainLeakScan(repoRoot)
  assert.deepEqual(leak.problems, [])
  assert.equal(leak.hits, 0)
})

test('B07S01 路由级盘点交叉校验自洽且无该域', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.equal(result.found, false)
  assert.ok(result.rows.some((row) => row.includes('路由级盘点无 prompt/budget 域')))
})

test('B07S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w2/B07-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.equal(report.coverage.entries, coverageOf(scanEntries(repoRoot, card.anchors)).entries)
})
