import assert from 'node:assert/strict'
import { mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  ADAPTER_FILES,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  GENERIC_ENTRY_NAMES,
  INVENTORY_DOMAINS,
  REQUIRED_ENDPOINTS,
  REQUIRED_SYMBOLS,
  SOURCE_GUARDS,
  countGinRoutes,
  crossCheckInventory,
  externalEndpoints,
  routeNoise,
  scanDomainContract,
  scanNetworkPosture,
  scriptNetworkTokens,
  scriptSpawnTokens,
  validateSource
} from '../b31-s01-matrix.mjs'
import { cardById, renderEvidence } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B31S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B31S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 10)
  assert.equal(ABSENT_GUARDS.length, 6)
  assert.equal(REQUIRED_SYMBOLS.length, 49)
  assert.equal(INVENTORY_DOMAINS.length, 2)
  assert.equal(ADAPTER_FILES.length, 4)
})

test('B31S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B31S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 12, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b31-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B31S01 守卫对缺失目录锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b31-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('service.go')))
})

test('B31S01 目录型锚点入口清单非空且 skipped 逐条给原因', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  assert.ok(coverage.entries > 0)
  assert.equal(coverage.unmapped, coverage.unmappedReasons.length)
  for (const reason of coverage.unmappedReasons) assert.ok(reason.length > 0)
  assert.ok(scan.scannedFiles.length >= 2)
  assert.ok(scan.skipped.length > 0)
  for (const item of scan.skipped) assert.ok(item.reason.length > 0)
  const symbols = new Set(scan.entries.map((entry) => entry.symbol))
  for (const symbol of REQUIRED_SYMBOLS) assert.ok(symbols.has(symbol), `缺少关键符号 ${symbol}`)
  for (const entry of scan.entries) {
    assert.ok(['method', 'function', 'type'].includes(entry.kind))
    assert.ok(entry.sideEffects.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(Array.isArray(entry.permissions))
  }
})

test('B31S01 测试文件不进入入口清单', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  for (const file of scan.scannedFiles) assert.ok(!file.endsWith('_test.go'))
  for (const entry of scan.entries) assert.ok(!entry.file.endsWith('_test.go'))
  for (const item of scan.skipped) assert.ok(item.reason.includes('测试文件不是生产入口'))
})

test('B31S01 路由命中噪声只来自通用名', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const noise = routeNoise(scan)
  assert.ok(noise.length > 0)
  for (const item of noise) assert.equal(item.generic, true, `${item.symbol} 不是通用名却命中了 Host API 路由`)
  assert.ok(GENERIC_ENTRY_NAMES.includes('Query'))
})

test('B31S01 入口扫描可重复且排序稳定', () => {
  const forward = scanEntries(repoRoot, card.anchors)
  const reversed = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(reversed.entries))
  const keys = forward.entries.map((entry) => `${entry.file}:${String(entry.line).padStart(6, '0')}`)
  assert.deepEqual(keys, [...keys].sort())
})

test('B31S01 路由级盘点 imagegen 8 与邻域 imageintelligence 2 逐条对齐', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.equal(result.checked.length, 2)
  assert.equal(result.checked[0].domain, 'imagegen')
  assert.equal(result.checked[0].inventoryRoutes, 8)
  assert.equal(result.checked[0].ginRoutes, 8)
  assert.equal(result.checked[0].anchored, true)
  assert.equal(result.checked[1].domain, 'imageintelligence')
  assert.equal(result.checked[1].inventoryRoutes, 2)
  assert.equal(result.checked[1].ginRoutes, 2)
  assert.equal(result.checked[1].anchored, false)
  assert.equal(result.totals.routes, result.totals.mapped + result.totals.unmapped)
  assert.ok(result.rows.some((row) => row.includes('邻域')))
})

test('B31S01 gin 路由计数忽略注释行', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b31-s01-gin-'))
  writeFileSync(resolve(root, 'router.go'), '// g.GET("/x", h)\n\tg.GET("/a", h)\n\tg.POST("/b", h)\n', 'utf8')
  assert.equal(countGinRoutes(root, 'router.go').count, 2)
  assert.equal(countGinRoutes(root, 'missing.go').exists, false)
})

test('B31S01 抽象层零 HTTP 客户端、拨号方限定四个适配器', () => {
  const posture = scanNetworkPosture(repoRoot)
  assert.deepEqual(posture.dirty, [])
  assert.deepEqual(posture.missing, [])
  assert.equal(posture.adapters.length, ADAPTER_FILES.length)
})

test('B31S01 外部云端点只作为字面常量登记', () => {
  const endpoints = externalEndpoints(repoRoot)
  for (const endpoint of REQUIRED_ENDPOINTS) assert.ok(endpoints.includes(endpoint), `缺少端点 ${endpoint}`)
  assert.ok(endpoints.length >= REQUIRED_ENDPOINTS.length)
})

test('B31S01 契约目录无 image 域 spec 痕迹', () => {
  const contract = scanDomainContract(repoRoot)
  assert.deepEqual(contract.hits, [])
  assert.ok(contract.files.length > 0)
})

test('B31S01 脚本自身不含网络调用与子进程符号', () => {
  assert.deepEqual(scriptNetworkTokens(), [])
  assert.deepEqual(scriptSpawnTokens(), [])
})
