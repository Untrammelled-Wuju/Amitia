import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  EXPECTED_REGISTRATIONS,
  SOURCE_GUARDS,
  crossCheckInventory,
  scanDomainEntries,
  validateSource
} from '../b41-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { DART_SURFACES, clearDartTextCache, coverageOfDart, scanDartEntries } from '../lib/entry-scan-dart.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B41S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
  assert.equal(card.negative, 'N1')
})

test('B41S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_REGISTRATIONS, 107)
})

test('B41S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B41S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 11, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b41-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B41S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b41-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('ui_navigation_registry.dart')))
  assert.ok(problems.some((item) => item.includes('mobile_ui_host_command_host.dart')))
})

test('B41S01 两个锚点加路由目录解析出入口且分类完整', () => {
  const scan = scanDomainEntries(repoRoot, card)
  assert.ok(scan.coverage.entries > 0)
  assert.equal(scan.coverage.unmapped, scan.coverage.unmappedReasons.length)
  assert.equal(scan.scannedFiles.length, card.anchors.length + 1)
  const relativeScanned = scan.scannedFiles.map((file) => file.slice(repoRoot.length + 1))
  assert.deepEqual(relativeScanned, [...card.anchors, 'mobile_app/lib/core/ui_runtime/routing/builtin_route_catalog.dart'].sort())
  for (const entry of scan.entries) {
    assert.ok(entry.symbol.length > 0)
    assert.ok(DART_SURFACES.includes(entry.surface))
    assert.ok(entry.sideEffects.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(Array.isArray(entry.permissions))
    assert.ok(entry.fallback.length > 0)
    assert.ok(Array.isArray(entry.callers))
    assert.ok(!entry.file.endsWith('_test.dart'))
  }
  assert.ok(scan.coverage.unmappedReasons.every((reason) => reason.length > 0))
  assert.ok(scan.coverage.unmappedReasons.some((reason) => reason.includes('枚举声明')))
})

test('B41S01 路由注册点全部解析为绝对路径', () => {
  const scan = scanDomainEntries(repoRoot, card)
  assert.equal(scan.regCount, EXPECTED_REGISTRATIONS)
  assert.deepEqual(scan.unresolved, [])
  assert.ok(scan.entries.filter((entry) => entry.kind === 'route').every((entry) => entry.name.startsWith('/')))
})

test('B41S01 导航项全部落在注册点集合内', () => {
  const scan = scanDomainEntries(repoRoot, card)
  assert.ok(scan.navRoutes.length >= 3)
  assert.deepEqual(scan.missingNavTargets, [])
  assert.ok(scan.navRoutes.includes('/tasks'))
  assert.ok(scan.navRoutes.includes('/memory-hub'))
  assert.ok(scan.navRoutes.includes('/characters'))
})

test('B41S01 入口扫描可重复且排序稳定', () => {
  const forward = scanDomainEntries(repoRoot, card)
  const again = scanDomainEntries(repoRoot, card)
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(again.entries))
  const keys = forward.entries.map((entry) => `${entry.file}:${String(entry.line).padStart(6, '0')}:${entry.symbol}`)
  assert.deepEqual(keys, [...keys].sort())
})

test('B41S01 uiHosts flutter 给出调用数与 linked 数', () => {
  const inventory = crossCheckInventory(repoRoot)
  assert.deepEqual(inventory.problems, [])
  assert.ok(inventory.flutter.calls > 0)
  assert.ok(inventory.flutter.linked > 0)
  assert.equal(inventory.flutter.linked + inventory.flutter.prefixes + inventory.flutter.unlinked, inventory.flutter.calls)
  assert.ok(inventory.rows.some((row) => row.includes('uiHosts flutter：') && row.includes('calls=') && row.includes('linked=')))
})

test('B41S01 flutter 记账缺口必须被显式记录', () => {
  const inventory = crossCheckInventory(repoRoot)
  const flutter = inventory.flutter
  if (flutter.unlinkedPaths.length === flutter.unlinked) {
    assert.equal(inventory.notes.length, 0)
    return
  }
  assert.ok(inventory.notes.some((note) => note.includes('记账缺口') && note.includes(`unlinked=${flutter.unlinked}`)))
  assert.ok(inventory.problems.every((item) => !item.includes('unlinkedPaths 只列出')))
})

test('B41S01 uiHosts 计数不自洽必须报错', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b41-s01-inv-'))
  const source = JSON.parse(readFileSync(resolve(repoRoot, 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'), 'utf8'))
  const flutterIndex = source.uiHosts.findIndex((host) => host.host === 'flutter')
  source.uiHosts[flutterIndex] = { ...source.uiHosts[flutterIndex], linked: source.uiHosts[flutterIndex].linked + 5 }
  const dir = resolve(root, 'backend/internal/extension/kernel/plugincontract/testdata')
  mkdirSync(dir, { recursive: true })
  writeFileSync(resolve(dir, 'core-call-inventory.json'), `${JSON.stringify(source)}\n`, 'utf8')
  const inventory = crossCheckInventory(root)
  assert.ok(inventory.problems.some((item) => item.includes('不等于 calls')))
})

test('B41S01 Dart 提取器跳过 _test.dart', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b41-s01-dart-'))
  const dir = resolve(root, 'mobile_app/lib/core/ui_runtime')
  mkdirSync(dir, { recursive: true })
  mkdirSync(resolve(root, 'mobile_app/lib/app'), { recursive: true })
  writeFileSync(resolve(root, 'mobile_app/lib/app/app_routes.dart'), "abstract final class AppRoutes {\n  static const tasks = '/tasks';\n}\n", 'utf8')
  writeFileSync(resolve(dir, 'sample.dart'), 'abstract final class SampleRegistry {\n  static const items = <String>[\'a\'];\n}\n', 'utf8')
  writeFileSync(resolve(dir, 'sample_test.dart'), 'abstract final class SecretRegistry {\n  static const items = <String>[\'b\'];\n}\n', 'utf8')
  clearDartTextCache()
  const scan = scanDartEntries(root, ['mobile_app/lib/core/ui_runtime'])
  const names = scan.entries.map((entry) => entry.symbol)
  assert.ok(names.includes('SampleRegistry'))
  assert.ok(!names.includes('SecretRegistry'))
  assert.ok(scan.skipped.some((item) => item.path.endsWith('sample_test.dart') && item.reason.includes('_test.dart')))
  const coverage = coverageOfDart(scan)
  assert.equal(coverage.unmapped, coverage.unmappedReasons.length)
})

test('B41S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B41-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.equal(report.coverage.routeRegistrations, EXPECTED_REGISTRATIONS)
  assert.ok(report.coverage.flutterCalls > 0)
  assert.ok(report.coverage.flutterLinked > 0)
})
