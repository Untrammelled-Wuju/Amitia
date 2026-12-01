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
  INTERACTION_DIR,
  SOURCE_GUARDS,
  countInteractionDir,
  crossCheckInventory,
  validateSource
} from '../b09-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B09S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B09S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 4)
})

test('B09S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B09S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b09-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B09S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b09-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('reflection.go')))
})

test('B09S01 入口清单非空且每条都来自生产文件', () => {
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
    assert.ok(!entry.file.endsWith('_test.go'))
  }
})

test('B09S01 目录含大量测试文件但扫描器逐条排除', () => {
  const stats = countInteractionDir(repoRoot)
  assert.ok(stats.items >= 100)
  assert.ok(stats.tests > 0)
  const scan = scanEntries(repoRoot, card.anchors)
  assert.equal(scan.entries.filter((entry) => entry.file.endsWith('_test.go')).length, 0)
  assert.equal(scan.scannedFiles.length, card.anchors.length)
  const relative = scan.scannedFiles.map((file) => `backend/${file.slice(file.indexOf('/backend/') + 9)}`).sort()
  assert.deepEqual(relative, [...card.anchors].sort())
  assert.ok(scan.skipped.length === 0)
})

test('B09S01 反思入口与候选生成入口都在清单内且无路由注册', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const process = scan.entries.find((entry) => entry.symbol === '(*ReflectionService).ProcessReflection')
  assert.ok(process, '锚点必须扫描出 ProcessReflection')
  assert.ok(process.callers.length >= 1)
  assert.ok(scan.entries.some((entry) => entry.symbol === 'RunReflection'))
  const registrations = scan.entries.flatMap((entry) => entry.routeRegistrations)
  assert.equal(registrations.length, 0)
  assert.ok(scan.entries.every((entry) => entry.file === 'backend/internal/interaction/reflection.go' || entry.file === 'backend/internal/mindruntime/reflection_run.go'))
})

test('B09S01 入口扫描可重复且排序稳定', () => {
  const forward = scanEntries(repoRoot, card.anchors)
  const reversed = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(reversed.entries))
  const key = (file, line) => `${file}:${String(line).padStart(6, '0')}`
  const keys = forward.entries.map((entry) => key(entry.file, entry.line))
  assert.deepEqual(keys, [...keys].sort())
})

test('B09S01 路由级盘点交叉校验自洽且无该域', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.equal(result.found, false)
  assert.equal(result.totals.routes, result.totals.mapped + result.totals.unmapped)
  assert.ok(result.rows.some((row) => row.includes('路由级盘点无该域')))
  assert.ok(result.rows.some((row) => row.includes('仅经内部调用进入')))
})

test('B09S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w2/B09-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.equal(report.coverage.routeRegistrations, 0)
  assert.equal(report.coverage.testEntries, 0)
  assert.ok(report.coverage.interactionTests > 0)
  assert.ok(SOURCE_GUARDS.some((guard) => guard.file === INTERACTION_DIR || guard.file.includes('interaction/')))
})
