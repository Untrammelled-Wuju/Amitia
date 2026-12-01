import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  DUPLICATE_SCHEDULED_FILE,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  EXPECTED_INVENTORY_ROUTES,
  SOURCE_GUARDS,
  crossCheckInventory,
  crossRootCallers,
  enrichUnmappedReasons,
  sameBasenameAudit,
  validateSource
} from '../b25-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B25S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B25S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 8)
  assert.equal(SOURCE_GUARDS.length, 9)
  assert.equal(ABSENT_GUARDS.length, 4)
})

test('B25S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B25S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 9, status: 'PASSED' })
  assert.ok(text.includes('rows=8 exit=240'))
  assert.equal((text.match(/b25-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B25S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b25-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('scheduled.go')))
})

test('B25S01 入口清单非空且 UNMAPPED 逐条给原因', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  const reasons = enrichUnmappedReasons(repoRoot, scan, coverage)
  assert.ok(coverage.entries > 60)
  assert.equal(reasons.length, coverage.unmapped)
  for (const reason of reasons) assert.ok(reason.length > 0)
  assert.equal(scan.skipped.filter((item) => !item.path.endsWith('_test.go')).length, 0)
})

test('B25S01 提醒与主动消息跨根调用链齐全', () => {
  assert.ok(crossRootCallers(repoRoot, 'AuthorizeScheduledMessage').some((hit) => hit.file === 'backend/cmd/server/reminder_runtime.go'))
  assert.ok(crossRootCallers(repoRoot, 'SendScheduledMessage').some((hit) => hit.file === 'backend/cmd/server/reminder_runtime.go'))
  assert.ok(crossRootCallers(repoRoot, 'RegisterRouter').some((hit) => hit.file === 'backend/cmd/server/router.go'))
})

test('B25S01 路由盘点 17 条对账且区分 notificationruntime/scheduled.go', () => {
  const inv = crossCheckInventory(repoRoot)
  assert.deepEqual(inv.problems, [])
  assert.equal(inv.found, true)
  assert.equal(inv.routes, EXPECTED_INVENTORY_ROUTES)
  assert.equal(inv.ginRoutes, EXPECTED_INVENTORY_ROUTES)
  const audit = sameBasenameAudit(repoRoot)
  assert.deepEqual(audit.problems, [])
  assert.ok(audit.scheduledFiles.includes(DUPLICATE_SCHEDULED_FILE))
  const first = scanEntries(repoRoot, card.anchors)
  const second = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(first.entries), JSON.stringify(second.entries))
})

test('B25S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w1/B25-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.ginRoutes, EXPECTED_INVENTORY_ROUTES)
})
