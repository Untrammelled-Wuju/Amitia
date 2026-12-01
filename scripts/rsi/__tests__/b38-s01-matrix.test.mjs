import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  B38_DOMAIN_ROUTES,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  SOURCE_GUARDS,
  compareRouteParsers,
  crossCheckInventory,
  validateSource
} from '../b38-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { UI_SURFACES, clearUITextCache, coverageOfUI, scanUIEntries } from '../lib/entry-scan-ui.mjs'
import {
  clearSourceCache,
  parseBuiltinRouteTable,
  parseCoreRoutePaths,
  parseNavigationRegistry,
  shadowsProtectedRoute
} from '../lib/ui-gate-model.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B38S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
  assert.equal(card.negative, 'N1_B38')
})

test('B38S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B38S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B38S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 11, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b38-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B38S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b38-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('builtinRoutes.ts')))
})

test('B38S01 入口清单非空且每条入口分类完整', () => {
  clearUITextCache()
  clearSourceCache()
  const scan = scanUIEntries(repoRoot, card.anchors)
  const coverage = coverageOfUI(scan)
  assert.ok(coverage.entries > 0)
  assert.equal(coverage.unmapped, coverage.unmappedReasons.length)
  assert.equal(scan.scannedFiles.length, card.anchors.length)
  for (const entry of scan.entries) {
    assert.ok(entry.symbol.length > 0)
    assert.ok(UI_SURFACES.includes(entry.surface))
    assert.ok(entry.sideEffects.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(Array.isArray(entry.permissions))
    assert.ok(entry.fallback.length > 0)
    assert.ok(Array.isArray(entry.callers))
  }
  assert.ok(coverage.unmappedReasons.every((reason) => reason.length > 0))
  assert.ok(coverage.unmappedReasons.some((reason) => reason.includes('是类型/接口声明')))
})

test('B38S01 入口扫描可重复且排序稳定', () => {
  clearUITextCache()
  const forward = scanUIEntries(repoRoot, card.anchors)
  const reversed = scanUIEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(reversed.entries))
  const keys = forward.entries.map((entry) => `${entry.file}:${String(entry.line).padStart(6, '0')}:${entry.symbol}`)
  assert.deepEqual(keys, [...keys].sort())
  for (const entry of forward.entries) {
    const callerKeys = entry.callers.map((caller) => `${caller.file}:${String(caller.line).padStart(6, '0')}`)
    assert.deepEqual(callerKeys, [...callerKeys].sort())
  }
})

test('B38S01 路由入口与独立解析器逐字一致', () => {
  clearUITextCache()
  clearSourceCache()
  const scan = scanUIEntries(repoRoot, card.anchors)
  const table = parseBuiltinRouteTable(repoRoot)
  const compared = compareRouteParsers(scan, table)
  assert.deepEqual(compared.problems, [])
  assert.ok(compared.routeEntries > 0)
  assert.deepEqual(compared.scanPaths, compared.tablePaths)
  assert.ok(table.openRoots.has('/extensions'))
})

test('B38S01 域路由受保护且开放命名空间放行', () => {
  clearSourceCache()
  const table = parseBuiltinRouteTable(repoRoot)
  const coreRoutes = parseCoreRoutePaths(repoRoot)
  for (const route of B38_DOMAIN_ROUTES) {
    assert.equal(shadowsProtectedRoute(table, coreRoutes, route), true, route)
  }
  assert.equal(shadowsProtectedRoute(table, coreRoutes, '/extensions/plugin-page'), false)
  assert.equal(shadowsProtectedRoute(table, coreRoutes, '/web-access'), true)
  assert.equal(shadowsProtectedRoute(table, coreRoutes, '/plugin-standalone'), false)
})

test('B38S01 导航注册表解析出内建导航项且全部指向已登记路由', () => {
  clearSourceCache()
  const table = parseBuiltinRouteTable(repoRoot)
  const nav = parseNavigationRegistry(repoRoot)
  assert.ok(nav.items.length >= 6)
  for (const item of nav.items) assert.ok(table.paths.has(item.route), `${item.id}->${item.route}`)
  assert.equal(nav.pageTitles['/onboarding'], '引导')
})

test('B38S01 uiHosts 交叉校验给出 web 侧调用数与 linked 数', () => {
  const inventory = crossCheckInventory(repoRoot)
  assert.deepEqual(inventory.problems, [])
  assert.ok(inventory.web.calls > 0)
  assert.ok(inventory.web.linked > 0)
  assert.equal(inventory.web.linked + inventory.web.prefixes + inventory.web.unlinked, inventory.web.calls)
  assert.ok(inventory.flutter)
  assert.ok(inventory.rows.some((row) => row.includes('uiHosts web：') && row.includes('calls=') && row.includes('linked=')))
})

test('B38S01 uiHosts 计数不自洽必须报错', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b38-s01-inv-'))
  const source = JSON.parse(readFileSync(resolve(repoRoot, 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'), 'utf8'))
  source.uiHosts[0] = { ...source.uiHosts[0], calls: source.uiHosts[0].calls + 7 }
  const dir = resolve(root, 'backend/internal/extension/kernel/plugincontract/testdata')
  mkdirSync(dir, { recursive: true })
  writeFileSync(resolve(dir, 'core-call-inventory.json'), `${JSON.stringify(source)}\n`, 'utf8')
  const inventory = crossCheckInventory(root)
  assert.ok(inventory.problems.some((item) => item.includes('不等于 calls')))
})

test('B38S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B38-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.ok(report.coverage.webCalls > 0)
  assert.ok(report.coverage.webLinked > 0)
})
