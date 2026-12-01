import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  CLEANUP_CHAIN_MARKERS,
  DUPLICATE_BASENAME_FILE,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  EXTRA_CALLER_ROOTS,
  SOFT_DELETE_MARKERS,
  SOURCE_GUARDS,
  crossCheckInventory,
  crossRootCallers,
  enrichUnmappedReasons,
  physicalDeleteAudit,
  sameBasenameAudit,
  validateSource
} from '../b04-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B04S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B04S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 12)
  assert.equal(SOURCE_GUARDS.length, 12)
  assert.equal(ABSENT_GUARDS.length, 4)
})

test('B04S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B04S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 11, status: 'PASSED' })
  assert.ok(text.includes('rows=12 exit=240'))
  assert.equal((text.match(/b04-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B04S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b04-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('memory_deletion.go')))
})

test('B04S01 入口清单非空且 UNMAPPED 逐条给原因', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  const reasons = enrichUnmappedReasons(repoRoot, scan, coverage)
  assert.ok(coverage.entries > 0)
  assert.equal(reasons.length, coverage.unmapped)
  for (const reason of reasons) assert.ok(reason.length > 0)
  assert.equal(scan.scannedFiles.length, card.anchors.length)
  for (const entry of scan.entries) {
    assert.ok(entry.file.startsWith('backend/internal/devicemesh/business/memory_'))
    assert.ok(['method', 'function', 'type'].includes(entry.kind))
    assert.ok(entry.sideEffects.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(Array.isArray(entry.permissions))
    assert.ok(Array.isArray(entry.routeRegistrations))
  }
})

test('B04S01 删除入口的调用方在装配层而扫描根内无调用，原因必须写清跨根结论', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  const reasons = enrichUnmappedReasons(repoRoot, scan, coverage)
  const unbound = ['(*Engine).CheckMemoryDeletion', '(*Engine).MemoryDeletionStatistics', '(*Engine).MemoryDeletionState']
  for (const symbol of unbound) {
    const entry = scan.entries.find((item) => item.symbol === symbol)
    assert.ok(entry, `锚点必须扫描出 ${symbol}`)
    assert.equal(entry.callers.length, 0)
    const reason = reasons.find((item) => item.startsWith(symbol))
    assert.ok(reason.includes(EXTRA_CALLER_ROOTS[0]))
    assert.ok(reason.includes('backend/cmd/server/canonical_chat_memory.go'))
  }
  const external = crossRootCallers(repoRoot, 'DeleteOwnedMemory')
  assert.ok(external.some((hit) => hit.file === 'backend/cmd/server/canonical_chat_memory.go'))
})

test('B04S01 同名基名审计必须点名 coordination 下的同名文件', () => {
  const audit = sameBasenameAudit(repoRoot, card.anchors)
  assert.deepEqual(audit.problems, [])
  assert.equal(audit.groups.length, 2)
  assert.equal(audit.duplicatePresent, true)
  const deletionGroup = audit.groups.find((group) => group.basename === 'memory_deletion.go')
  assert.deepEqual(deletionGroup.files, [DUPLICATE_BASENAME_FILE.replace('coordination/', 'business/'), DUPLICATE_BASENAME_FILE].sort())
  assert.ok(audit.rows.some((row) => row.includes(DUPLICATE_BASENAME_FILE) && row.includes('不是 B04 锚点')))
  const privacyGroup = audit.groups.find((group) => group.basename === 'memory_privacy.go')
  assert.equal(privacyGroup.files.length, 1)
})

test('B04S01 物理删除审计：锚点无硬删除、软删除兜底齐全、清理链路可达', () => {
  const audit = physicalDeleteAudit(repoRoot)
  assert.deepEqual(audit.problems, [])
  assert.deepEqual(audit.anchorHardDeletes, [])
  assert.equal(audit.tombstoneOnlyInAnchors, true)
  assert.equal(audit.softMarkers.length, SOFT_DELETE_MARKERS.length)
  assert.equal(audit.reachable, true)
  assert.equal(audit.chain.length, CLEANUP_CHAIN_MARKERS.length)
  assert.ok(audit.rows.some((row) => row.includes('物理删除可达性')))
  assert.ok(audit.rows.some((row) => row.includes('软删除兜底')))
})

test('B04S01 入口扫描可重复且排序稳定', () => {
  const forward = scanEntries(repoRoot, card.anchors)
  const reversed = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(reversed.entries))
  const key = (file, line) => `${file}:${String(line).padStart(6, '0')}`
  const keys = forward.entries.map((entry) => key(entry.file, entry.line))
  assert.deepEqual(keys, [...keys].sort())
})

test('B04S01 路由级盘点交叉校验自洽且无独立 memory 域', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.equal(result.found, false)
  assert.ok(result.rows.some((row) => row.includes('路由级盘点无该域')))
  assert.ok(result.rows.some((row) => row.includes('聚合口径为 URL 前缀')))
})

test('B04S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w1/B04-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.equal(report.coverage.routeRegistrations, 0)
  assert.equal(report.coverage.anchorHardDeletes, 0)
  assert.equal(report.coverage.cleanupChainReachable, CLEANUP_CHAIN_MARKERS.length)
})
