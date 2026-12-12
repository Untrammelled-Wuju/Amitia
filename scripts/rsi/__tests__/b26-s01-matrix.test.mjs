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
  EXPECTED_DOMAINS,
  INVENTORY_FILE,
  NETWORK_TOKENS,
  SOURCE_GUARDS,
  crossCheckInventory,
  selfSourceProblems,
  validateSource
} from '../b26-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B26S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B26S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 10)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.deepEqual(EXPECTED_DOMAINS, { channel: 5, delivery: 1 })
  assert.equal(NETWORK_TOKENS.length, 4)
})

test('B26S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B26S01 本卡脚本源码不含任何网络调用符号', () => {
  assert.deepEqual(selfSourceProblems(), [])
  const text = readFileSync(resolve(repoRoot, 'scripts/rsi/b26-s01-matrix.mjs'), 'utf8')
  for (const token of NETWORK_TOKENS) assert.equal(text.includes(token), false)
})

test('B26S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b26-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B26S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b26-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('http_provider.go')))
  assert.ok(problems.some((item) => item.includes('worker.go')))
})

test('B26S01 目录型锚点递归取 Go 文件且跳过测试', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  assert.deepEqual(card.anchors, ['backend/internal/channel/', 'backend/internal/delivery/'])
  assert.equal(scan.scannedFiles.length, 17)
  for (const file of scan.scannedFiles) {
    assert.ok(file.endsWith('.go'))
    assert.ok(!file.endsWith('_test.go'))
  }
  assert.equal(scan.skipped.length, 9)
  for (const item of scan.skipped) {
    assert.ok(item.path.endsWith('_test.go'))
    assert.ok(item.reason.includes('测试文件不是生产入口'))
  }
})

test('B26S01 入口清单非空且 UNMAPPED 逐条给原因', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  assert.equal(coverage.entries, 217)
  assert.equal(coverage.unmapped, 73)
  assert.equal(coverage.unmapped, coverage.unmappedReasons.length)
  for (const reason of coverage.unmappedReasons) assert.ok(reason.length > 0)
  for (const entry of scan.entries) {
    assert.ok(entry.symbol.length > 0)
    assert.ok(['method', 'function', 'type'].includes(entry.kind))
    assert.ok(entry.sideEffects.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(Array.isArray(entry.permissions))
    assert.ok(Array.isArray(entry.routeRegistrations))
  }
})

test('B26S01 入口扫描可重复且排序稳定', () => {
  const forward = scanEntries(repoRoot, card.anchors)
  const reversed = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(reversed.entries))
  const key = (file, line) => `${file}:${String(line).padStart(6, '0')}`
  const keys = forward.entries.map((entry) => key(entry.file, entry.line))
  assert.deepEqual(keys, [...keys].sort())
})

test('B26S01 路由级盘点与 channel/delivery 两域逐条对账', () => {
  const result = crossCheckInventory(repoRoot, 3)
  assert.deepEqual(result.problems, [])
  assert.equal(result.found, true)
  assert.equal(result.domains.length, 2)
  assert.deepEqual(
    result.domains.map((domain) => [domain.domain, domain.routes, domain.unmapped]),
    [
      ['channel', 5, 0],
      ['delivery', 1, 0]
    ]
  )
  assert.ok(result.rows.some((row) => row.includes('对账')))
  const overflow = crossCheckInventory(repoRoot, 7)
  assert.ok(overflow.problems.some((item) => item.includes('超过')))
})

test('B26S01 盘点缺失时对账必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b26-s01-inv-'))
  const result = crossCheckInventory(root, 0)
  assert.ok(result.problems.some((item) => item.includes(`路由级盘点缺失：${INVENTORY_FILE}`)))
  assert.equal(result.found, false)
})

test('B26S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B26-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.entries, 217)
  assert.equal(report.coverage.unmapped, 73)
  assert.equal(report.coverage.inventoryDomainRoutes, 6)
  assert.equal(report.coverage.networkRequests, 0)
})
