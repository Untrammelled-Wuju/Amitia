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
  countInteractionDir,
  crossCheckInventory,
  replanReturnPaths,
  validateSource
} from '../b12-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B12S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B12S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 4)
})

test('B12S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B12S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 11, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b12-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B12S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b12-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('runtime_replan.go')))
})

test('B12S01 入口清单非空且每条都来自生产文件', () => {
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
    assert.ok(entry.file === 'backend/internal/interaction/runtime_replan.go' || entry.file === 'backend/internal/interaction/runtime_goal.go')
  }
})

test('B12S01 目录含大量测试文件但扫描器逐条排除', () => {
  const stats = countInteractionDir(repoRoot)
  assert.ok(stats.items >= 100)
  assert.ok(stats.tests > 0)
  const scan = scanEntries(repoRoot, card.anchors)
  assert.equal(scan.entries.filter((entry) => entry.file.endsWith('_test.go')).length, 0)
  const relative = scan.scannedFiles.map((file) => `backend/${file.slice(file.indexOf('/backend/') + 9)}`).sort()
  assert.deepEqual(relative, [...card.anchors].sort())
  assert.ok(scan.skipped.length === 0)
})

test('B12S01 重规划与目标装配入口都在清单内且无路由注册', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  assert.ok(scan.entries.some((entry) => entry.symbol === '(*RuntimePipeline).Replan'))
  assert.ok(scan.entries.some((entry) => entry.symbol === '(*RuntimePipeline).hasAchievedGoalsOnly'))
  const goalsForDecision = scan.entries.find((entry) => entry.symbol === 'goalsForDecision')
  assert.ok(goalsForDecision)
  assert.ok(goalsForDecision.callers.length >= 2)
  assert.equal(scan.entries.flatMap((entry) => entry.routeRegistrations).length, 0)
})

test('B12S01 重规划的每条非退化返回路径都携带 Goals', () => {
  const paths = replanReturnPaths(repoRoot)
  assert.equal(paths.returns, 5)
  assert.equal(paths.withGoals, 4)
  assert.equal(paths.withoutGoals, 1)
  assert.equal(paths.nilGuards, 1)
})

test('B12S01 路由级盘点交叉校验自洽且无该域', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.equal(result.found, false)
  assert.equal(result.totals.routes, result.totals.mapped + result.totals.unmapped)
  assert.ok(result.rows.some((row) => row.includes('路由级盘点无该域')))
  assert.ok(result.rows.some((row) => row.includes('仅经内部调用进入')))
})

test('B12S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w2/B12-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.equal(report.coverage.routeRegistrations, 0)
  assert.equal(report.coverage.testEntries, 0)
  assert.equal(report.coverage.replanReturnPaths, 5)
  assert.equal(report.coverage.replanReturnsWithGoals, 4)
})
