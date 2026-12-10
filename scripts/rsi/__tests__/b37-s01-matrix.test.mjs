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
  SOURCE_GUARDS,
  crossCheckInventory,
  enrichUnmappedReasons,
  sameBasenameAudit,
  validateSource
} from '../b37-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B37S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B37S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 7)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('B37S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B37S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7, status: 'PASSED' })
  assert.ok(text.includes('rows=7 exit=240'))
  assert.equal((text.match(/b37-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B37S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b37-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
})

test('B37S01 入口清单非空且 UNMAPPED 逐条给原因', () => {
  const inv = crossCheckInventory(repoRoot)
  assert.deepEqual(inv.problems, [])
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  const reasons = enrichUnmappedReasons(repoRoot, scan, coverage)
  assert.equal(coverage.entries, 33)
  assert.equal(reasons.length, coverage.unmapped)
  for (const reason of reasons) assert.ok(reason.length > 0)
  assert.equal(scan.skipped.length, 0)
})

test('B37S01 同名基名审计与重复扫描稳定', () => {
  const audit = sameBasenameAudit(repoRoot)
  assert.deepEqual(audit.problems, [])
  // intent.go 同名样本在重构后收敛为 1（internal/uiagent/intent.go），executor.go 仍多目录同名，按目录收敛能力由后者继续守护。
  assert.ok(audit.orchCount >= 1)
  assert.ok(audit.execCount >= 5)
  const first = scanEntries(repoRoot, card.anchors)
  const second = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(first.entries), JSON.stringify(second.entries))
})

test('B37S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B37-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
})
