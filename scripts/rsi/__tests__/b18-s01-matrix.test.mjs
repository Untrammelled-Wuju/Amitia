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
  EXPECTED_MCP_ROUTES,
  SOURCE_GUARDS,
  crossCheckInventory,
  crossRootCallers,
  enrichUnmappedReasons,
  sameBasenameAudit,
  validateSource
} from '../b18-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B18S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B18S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 8)
  assert.equal(SOURCE_GUARDS.length, 9)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('B18S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B18S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 9, status: 'PASSED' })
  assert.ok(text.includes('rows=8 exit=240'))
  assert.equal((text.match(/b18-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B18S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b18-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
})

test('B18S01 入口清单非空且 UNMAPPED 逐条给原因', () => {
  const inv = crossCheckInventory(repoRoot)
  assert.deepEqual(inv.problems, [])
  assert.equal(inv.ginRoutes, EXPECTED_MCP_ROUTES)
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  const reasons = enrichUnmappedReasons(repoRoot, scan, coverage)
  assert.ok(coverage.entries >= 750)
  assert.equal(reasons.length, coverage.unmapped)
  for (const reason of reasons) assert.ok(reason.length > 0)
  assert.equal(scan.skipped.filter((item) => !item.path.endsWith('_test.go')).length, 0)
})

test('B18S01 跨根装配调用与同名基名审计稳定', () => {
  assert.ok(crossRootCallers(repoRoot, 'NewCanonicalMCPCaller').some((hit) => hit.file === 'backend/cmd/server/services.go' || hit.file === 'backend/cmd/server/mcp_kernel_bridge.go'))
  const audit = sameBasenameAudit(repoRoot)
  assert.deepEqual(audit.problems, [])
  const first = scanEntries(repoRoot, card.anchors)
  const second = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(first.entries), JSON.stringify(second.entries))
})

test('B18S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B18-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
})
