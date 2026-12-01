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
  EXPECTED_INVENTORY_ROUTES,
  EXTRA_CALLER_ROOTS,
  SOURCE_GUARDS,
  crossCheckInventory,
  crossRootCallers,
  enrichUnmappedReasons,
  sameBasenameAudit,
  validateSource
} from '../b06-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B06S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B06S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 12)
  assert.equal(ABSENT_GUARDS.length, 4)
})

test('B06S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B06S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 9, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b06-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B06S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b06-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('worldbook.go')))
})

test('B06S01 入口清单非空且 UNMAPPED 逐条给原因', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  const reasons = enrichUnmappedReasons(repoRoot, scan, coverage)
  assert.ok(coverage.entries > 100)
  assert.equal(reasons.length, coverage.unmapped)
  for (const reason of reasons) assert.ok(reason.length > 0)
  assert.ok(scan.scannedFiles.length >= 35)
  assert.equal(scan.skipped.filter((item) => !item.path.endsWith('_test.go')).length, 0)
})

test('B06S01 世界书与知识路由跨根调用链齐全', () => {
  assert.ok(crossRootCallers(repoRoot, 'ManageWorldbook').some((hit) => hit.file === 'backend/cmd/server/mesh_worldbook_router.go'))
  assert.ok(crossRootCallers(repoRoot, 'ImportWorldbook').some((hit) => hit.file === 'backend/cmd/server/mesh_worldbook_router.go'))
  assert.ok(crossRootCallers(repoRoot, 'MatchWorldbook').some((hit) => hit.file === 'backend/cmd/server/mesh_worldbook_router.go'))
  assert.ok(crossRootCallers(repoRoot, 'RegisterKnowledgeRouter').some((hit) => hit.file === 'backend/cmd/server/router.go'))
  assert.equal(EXTRA_CALLER_ROOTS[0], 'backend/cmd')
})

test('B06S01 路由级盘点与 knowledge/router.go 36 条路由精确对账', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.equal(result.found, true)
  assert.equal(result.routes, EXPECTED_INVENTORY_ROUTES)
  assert.equal(result.ginRoutes, EXPECTED_INVENTORY_ROUTES)
})

test('B06S01 同名基名审计与重复扫描稳定性', () => {
  const audit = sameBasenameAudit(repoRoot)
  assert.deepEqual(audit.problems, [])
  assert.equal(audit.worldbookCount, 1)
  const first = scanEntries(repoRoot, card.anchors)
  const second = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(first.entries), JSON.stringify(second.entries))
})

test('B06S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w1/B06-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.ginRoutes, EXPECTED_INVENTORY_ROUTES)
})
