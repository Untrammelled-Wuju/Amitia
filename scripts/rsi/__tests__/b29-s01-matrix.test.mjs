import assert from 'node:assert/strict'
import { mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  ENDPOINT_FILES,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  INVENTORY_DOMAINS,
  REQUIRED_ENDPOINTS,
  REQUIRED_SYMBOLS,
  SOURCE_GUARDS,
  countGinRoutes,
  crossCheckInventory,
  externalEndpoints,
  scanDomainContract,
  scriptNetworkTokens,
  scriptSpawnTokens,
  validateSource
} from '../b29-s01-matrix.mjs'
import { cardById, renderEvidence } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B29S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B29S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 4)
  assert.equal(REQUIRED_SYMBOLS.length, 28)
  assert.equal(INVENTORY_DOMAINS.length, 1)
})

test('B29S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B29S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b29-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B29S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b29-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('service.go')))
})

test('B29S01 入口清单非空、关键符号齐全且 UNMAPPED 逐条给原因', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  assert.ok(coverage.entries > 0)
  assert.equal(coverage.unmapped, coverage.unmappedReasons.length)
  for (const reason of coverage.unmappedReasons) assert.ok(reason.length > 0)
  assert.equal(scan.scannedFiles.length, card.anchors.length)
  const symbols = new Set(scan.entries.map((entry) => entry.symbol))
  for (const symbol of REQUIRED_SYMBOLS) assert.ok(symbols.has(symbol), `缺少关键符号 ${symbol}`)
  for (const entry of scan.entries) {
    assert.ok(entry.symbol.length > 0)
    assert.ok(['method', 'function', 'type'].includes(entry.kind))
    assert.ok(entry.sideEffects.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(Array.isArray(entry.permissions))
    assert.ok(Array.isArray(entry.routeRegistrations))
  }
})

test('B29S01 入口不出现 Host API 路由注册', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const registrations = scan.entries.flatMap((entry) => entry.routeRegistrations)
  assert.equal(registrations.length, 0)
})

test('B29S01 测试文件不进入入口清单', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  for (const file of scan.scannedFiles) assert.ok(!file.endsWith('_test.go'))
  for (const entry of scan.entries) assert.ok(!entry.file.endsWith('_test.go'))
})

test('B29S01 入口扫描可重复且排序稳定', () => {
  const forward = scanEntries(repoRoot, card.anchors)
  const reversed = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(reversed.entries))
  const keys = forward.entries.map((entry) => `${entry.file}:${String(entry.line).padStart(6, '0')}`)
  assert.deepEqual(keys, [...keys].sort())
})

test('B29S01 路由级盘点 tts 域 19 条与 gin 注册逐条对齐', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.equal(result.checked.length, 1)
  assert.equal(result.checked[0].domain, 'tts')
  assert.equal(result.checked[0].inventoryRoutes, 19)
  assert.equal(result.checked[0].ginRoutes, 19)
  assert.equal(result.totals.routes, result.totals.mapped + result.totals.unmapped)
  assert.ok(result.rows.some((row) => row.includes('routes=19')))
})

test('B29S01 gin 路由计数忽略注释行', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b29-s01-gin-'))
  writeFileSync(resolve(root, 'router.go'), '// g.GET("/x", h)\n\tg.GET("/a", h)\n\tg.POST("/b", h)\n', 'utf8')
  assert.equal(countGinRoutes(root, 'router.go').count, 2)
  assert.equal(countGinRoutes(root, 'missing.go').exists, false)
})

test('B29S01 外部语音端点只作为字面常量登记', () => {
  const endpoints = externalEndpoints(repoRoot)
  for (const endpoint of REQUIRED_ENDPOINTS) assert.ok(endpoints.includes(endpoint), `缺少端点 ${endpoint}`)
  assert.ok(endpoints.length >= REQUIRED_ENDPOINTS.length)
  assert.equal(ENDPOINT_FILES.length >= 5, true)
})

test('B29S01 契约目录无 tts 域 spec 痕迹', () => {
  const contract = scanDomainContract(repoRoot)
  assert.deepEqual(contract.hits, [])
  assert.ok(contract.files.length > 0)
})

test('B29S01 脚本自身不含网络调用与子进程符号', () => {
  assert.deepEqual(scriptNetworkTokens(), [])
  assert.deepEqual(scriptSpawnTokens(), [])
})
