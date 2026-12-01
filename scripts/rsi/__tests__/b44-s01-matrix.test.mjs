import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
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
} from '../b44-s01-matrix.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B44S01 退出码与失败面一致', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
  assert.equal(card.negative, 'N1')
})

test('B44S01 守卫与证据数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 6)
  assert.ok(SOURCE_GUARDS.length >= 4)
  assert.ok(ABSENT_GUARDS.length >= 3)
})

test('B44S01 源码守卫全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B44S01 缺失锚点必须失败', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b44-s01-'))
  assert.ok(validateSource(root).some((item) => item.includes('缺少锚点文件')))
})

test('B44S01 桌面入口分类完整', () => {
  const scan = scanDomainEntries(repoRoot, card)
  assert.ok(scan.coverage.entries > 0)
  assert.equal(scan.coverage.unmapped, scan.coverage.unmappedReasons.length)
  assert.ok(scan.ipc.hostChannels.length > 0)
  assert.ok(scan.ipc.sharedChannels.length > 0)
  assert.ok(scan.types.desktopTypes.length > 0)
  for (const entry of scan.entries) {
    assert.ok(entry.symbol.length > 0)
    assert.ok(entry.sideEffects.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(entry.fallback.length > 0)
  }
})

test('B44S01 入口扫描确定且排序稳定', () => {
  const first = scanDomainEntries(repoRoot, card)
  const second = scanDomainEntries(repoRoot, card)
  assert.equal(JSON.stringify(first.entries), JSON.stringify(second.entries))
  const keys = first.entries.map((entry) => `${entry.file}:${String(entry.line).padStart(6, '0')}:${entry.symbol}`)
  assert.deepEqual(keys, [...keys].sort())
})

test('B44S01 UI 调用清单计数一致', () => {
  const inventory = crossCheckInventory(repoRoot)
  assert.deepEqual(inventory.problems, [])
  assert.ok(inventory.hosts >= 2)
})

test('B44S01 渲染包含全部证据行', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=6 exit=240'))
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B44S01 报告通过 schema 校验', () => {
  const path = artifactPath(repoRoot, card)
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
})
