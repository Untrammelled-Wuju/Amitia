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
  PERSONALITY_COMPILER_FILE,
  RETIRED_PSYCHE_ROOT_FILES,
  SOURCE_GUARDS,
  crossCheckInventory,
  enrichUnmappedReasons,
  retiredPsycheRootProblems,
  sameBasenameAudit,
  validateSource
} from '../b11-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B11S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B11S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 8)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('B11S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B11S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=8 exit=240'))
  assert.equal((text.match(/b11-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B11S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b11-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
})

test('B11S01 空目录审计与入口扫描非空且 UNMAPPED 逐条给原因', () => {
  const inv = crossCheckInventory(repoRoot)
  assert.deepEqual(inv.problems, [])
  assert.equal(inv.emptyCount, 0)
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  const reasons = enrichUnmappedReasons(repoRoot, scan, coverage)
  // R11-15 删除 internal/psyche 顶层根包后，本锚点扫描的入口数由 ~183 降至 133（能力迁至 plugins-code/psyche）；
  // 阈值按迁移后真实供给重锚，新增关系/评估入口须显式复核。
  assert.ok(coverage.entries >= 130)
  assert.ok(scan.scannedFiles.includes(resolve(repoRoot, 'backend/internal/interaction/runtime_appraisal.go')))
  assert.equal(reasons.length, coverage.unmapped)
  for (const reason of reasons) assert.ok(reason.length > 0)
  assert.equal(scan.skipped.filter((item) => !item.path.endsWith('_test.go')).length, 0)
})

test('B11S01 同名基名审计与重复扫描稳定', () => {
  const audit = sameBasenameAudit(repoRoot)
  assert.deepEqual(audit.problems, [])
  assert.ok(audit.compilerCount >= 1)
  assert.ok(audit.rows[0].includes(PERSONALITY_COMPILER_FILE))
  assert.deepEqual(retiredPsycheRootProblems(repoRoot), [])
  for (const file of RETIRED_PSYCHE_ROOT_FILES) assert.equal(existsSync(resolve(repoRoot, file)), false)
  const first = scanEntries(repoRoot, card.anchors)
  const second = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(first.entries), JSON.stringify(second.entries))
})

test('B11S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w2/B11-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
})
