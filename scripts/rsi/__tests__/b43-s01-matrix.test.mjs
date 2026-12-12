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
  EXPECTED_REGISTRATIONS,
  SOURCE_GUARDS,
  crossCheckInventory,
  scanDomainEntries,
  validateSource
} from '../b43-s01-matrix.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { DART_SURFACES } from '../lib/entry-scan-dart.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B43S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
  assert.equal(card.negative, 'N1')
})

test('B43S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 8)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_REGISTRATIONS, 107)
})

test('B43S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B43S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=8 exit=240'))
  assert.equal((text.match(/b43-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B43S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b43-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('provider_tab_host.dart')))
})

test('B43S01 两个锚点加路由目录解析出完整入口与 107 条路由', () => {
  const scan = scanDomainEntries(repoRoot, card)
  assert.ok(scan.coverage.entries > 0)
  assert.equal(scan.scannedFiles.length, 3)
  assert.equal(scan.regCount, EXPECTED_REGISTRATIONS)
  assert.deepEqual(scan.unresolved, [])
  for (const entry of scan.entries) {
    assert.ok(DART_SURFACES.includes(entry.surface))
    assert.ok(entry.stateOwner.includes('@'))
  }
})

test('B43S01 包含 ProviderTabHost 与 RouteSurfaceProviderHost 核心符号', () => {
  const scan = scanDomainEntries(repoRoot, card)
  const symbols = new Set(scan.entries.map((e) => e.symbol))
  assert.ok(symbols.has('ProviderTabHost'))
  assert.ok(symbols.has('RouteSurfaceProviderHost'))
  assert.ok(symbols.has('capabilityForBuiltinRoute'))
})

test('B43S01 调用清单交叉核对通过且保持双端分离', () => {
  const counts = crossCheckInventory(repoRoot)
  assert.deepEqual(counts.problems, [])
  assert.ok(counts.flutter.calls > 0)
  assert.ok(counts.web.calls > 0)
})

test('B43S01 入口扫描两次输出完全确定', () => {
  const first = scanDomainEntries(repoRoot, card)
  const second = scanDomainEntries(repoRoot, card)
  assert.equal(JSON.stringify(first.entries), JSON.stringify(second.entries))
})

test('B43S01 已落盘报告通过 schema 校验', () => {
  const reportFile = artifactPath(repoRoot, card)
  if (!existsSync(reportFile)) return
  const report = JSON.parse(readFileSync(reportFile, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
})
