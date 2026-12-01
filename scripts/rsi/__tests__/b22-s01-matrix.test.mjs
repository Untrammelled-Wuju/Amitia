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
  EXPECTED_DOMAIN_ROUTES,
  INVENTORY_DOMAIN,
  ROUTE_FILE,
  SOURCE_GUARDS,
  crossCheckInventory,
  hostApiSubscriptionRoutes,
  validateSource
} from '../b22-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B22S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B22S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.deepEqual(card.anchors, [
    'backend/internal/extension/kernel/event/event_dispatcher.go',
    'backend/internal/extension/kernel/event/event_subscription.go'
  ])
})

test('B22S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B22S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b22-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B22S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b22-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('event_dispatcher.go')))
})

test('B22S01 单文件锚点不产生跳过记录且入口非空', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  assert.equal(scan.scannedFiles.length, card.anchors.length)
  assert.deepEqual(scan.skipped, [])
  assert.ok(coverage.entries > 0)
  assert.equal(coverage.unmapped, coverage.unmappedReasons.length)
  for (const reason of coverage.unmappedReasons) assert.ok(reason.length > 0)
  for (const entry of scan.entries) {
    assert.ok(entry.symbol.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(entry.sideEffects.length > 0)
    assert.deepEqual(entry.routeRegistrations, [])
  }
})

test('B22S01 入口扫描可重复且排序稳定', () => {
  const forward = scanEntries(repoRoot, card.anchors)
  const reversed = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(reversed.entries))
  const key = (file, line) => `${file}:${String(line).padStart(6, '0')}`
  const keys = forward.entries.map((entry) => key(entry.file, entry.line))
  assert.deepEqual(keys, [...keys].sort())
})

test('B22S01 Host API 订阅路由在盘且不计入锚点 callers', () => {
  const result = hostApiSubscriptionRoutes(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.equal(result.found.length, 2)
  assert.deepEqual(
    result.found.map((item) => item.label).sort(),
    ['host.event.subscribe', 'host.event.unsubscribe']
  )
  for (const item of result.found) assert.ok(item.line > 0)
  const scan = scanEntries(repoRoot, card.anchors)
  const registrations = scan.entries.flatMap((entry) => entry.routeRegistrations)
  assert.deepEqual(registrations, [])
  assert.ok(existsSync(resolve(repoRoot, ROUTE_FILE)))
})

test('B22S01 路由级盘点与 extension 域对账', () => {
  const result = crossCheckInventory(repoRoot, 0)
  assert.deepEqual(result.problems, [])
  assert.equal(result.found, true)
  assert.equal(result.domains[0].domain, INVENTORY_DOMAIN)
  assert.equal(result.domains[0].routes, EXPECTED_DOMAIN_ROUTES)
  assert.ok(result.rows.some((row) => row.includes('订阅路由由 Host API 层单独注册')))
})

test('B22S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B22-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.equal(report.coverage.hostApiSubscriptionRoutes, 2)
  assert.equal(report.coverage.inventoryDomainRoutes, EXPECTED_DOMAIN_ROUTES)
})
