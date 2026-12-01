import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  SOURCE_GUARDS,
  crossCheckInventory,
  scanDomainEntries,
  validateSource
} from '../b49-s01-matrix.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)
const scan = scanDomainEntries(repoRoot, card)

test('B49S01 退出码与失败面一致', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
  assert.equal(card.negative, 'N1')
})

test('B49S01 守卫与证据数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 8)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B49S01 源码守卫全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B49S01 缺失锚点必须失败', () => {
  const root = mkdtempSync(tmpdir())
  assert.ok(validateSource(root).some((item) => item.includes('缺少锚点文件')))
})

test('B49S01 设置入口扫描非空且分类完整', () => {
  assert.ok(scan.coverage.entries > 0)
  assert.equal(scan.coverage.unmapped, scan.coverage.unmappedReasons.length)
  assert.ok(scan.settingsRegCount > 0)
  assert.deepEqual(scan.unresolved, [])
  assert.ok(scan.entries.every((entry) => entry.sideEffects.length > 0))
  assert.ok(scan.entries.every((entry) => entry.stateOwner.includes('@')))
  assert.ok(scan.entries.every((entry) => entry.fallback.length > 0))
})

test('B49S01 设置路由全部解析为绝对路径', () => {
  assert.ok(scan.settingsRoutes.every((entry) => String(entry.name).startsWith('/settings')))
  assert.ok(scan.settingsRoutes.some((entry) => entry.name === '/settings'))
  assert.ok(scan.settingsRoutes.some((entry) => entry.name === '/settings/ui-providers'))
  assert.ok(scan.settingsRoutes.some((entry) => entry.name === '/settings/models/:modelType'))
})

test('B49S01 Flutter 导航设置目标全部有注册点', () => {
  const routes = new Set(scan.settingsRoutes.map((entry) => entry.name))
  const targets = scan.navigation.items.map((item) => item.route).filter((route) => route?.startsWith('/settings'))
  assert.ok(targets.every((route) => routes.has(route)))
})

test('B49S01 调用清单支持 Flutter 结论', () => {
  const inventory = crossCheckInventory(repoRoot)
  assert.deepEqual(inventory.problems, [])
  assert.ok(inventory.flutter.calls > 0)
  assert.ok(inventory.flutter.linked > 0)
  assert.equal(inventory.flutter.linked + inventory.flutter.prefixes + inventory.flutter.unlinked, inventory.flutter.calls)
})

test('B49S01 渲染包含全部证据行', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 9, status: 'PASSED' })
  assert.ok(text.includes('rows=8 exit=240'))
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B49S01 报告通过 schema 校验', () => {
  const path = artifactPath(repoRoot, card)
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.settingsRouteRegistrations > 0)
})
