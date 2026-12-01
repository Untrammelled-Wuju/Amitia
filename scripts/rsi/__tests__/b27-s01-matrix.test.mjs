import assert from 'node:assert/strict'
import { mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  INVENTORY_DOMAIN,
  REQUIRED_SYMBOLS,
  SOURCE_GUARDS,
  countGinRoutes,
  crossCheckInventory,
  scriptNetworkTokens,
  validateSource
} from '../b27-s01-matrix.mjs'
import { cardById, renderEvidence } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B27S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B27S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 4)
})

test('B27S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B27S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 9, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b27-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B27S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b27-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('model_gateway.go')))
})

test('B27S01 入口清单非空、关键符号齐全且 UNMAPPED 逐条给原因', () => {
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

test('B27S01 测试文件不进入入口清单', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  for (const file of scan.scannedFiles) assert.ok(!file.endsWith('_test.go'))
  for (const entry of scan.entries) assert.ok(!entry.file.endsWith('_test.go'))
})

test('B27S01 入口扫描可重复且排序稳定', () => {
  const forward = scanEntries(repoRoot, card.anchors)
  const reversed = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(reversed.entries))
  const key = (file, line) => `${file}:${String(line).padStart(6, '0')}`
  const keys = forward.entries.map((entry) => key(entry.file, entry.line))
  assert.deepEqual(keys, [...keys].sort())
})

test('B27S01 路由级盘点与 gin 注册逐条对齐', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.equal(result.matched.domain, INVENTORY_DOMAIN)
  assert.equal(result.matched.routes, 18)
  assert.equal(result.gin.count, 18)
  assert.equal(result.totals.routes, result.totals.mapped + result.totals.unmapped)
  assert.ok(result.rows.some((row) => row.includes('routes=18')))
})

test('B27S01 gin 路由计数忽略注释行', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b27-s01-gin-'))
  writeFileSync(resolve(root, 'router.go'), '// g.GET("/x", h)\n\tg.GET("/a", h)\n\tg.POST("/b", h)\n', 'utf8')
  assert.equal(countGinRoutes(root, 'router.go').count, 2)
  assert.equal(countGinRoutes(root, 'missing.go').exists, false)
})

test('B27S01 脚本自身不含网络调用符号', () => {
  assert.deepEqual(scriptNetworkTokens(), [])
})
