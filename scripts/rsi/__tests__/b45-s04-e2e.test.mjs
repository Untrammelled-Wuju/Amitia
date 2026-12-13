import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  TRACE_GROUPS,
  evaluate,
  validateSource
} from '../b45-s04-e2e.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B45S04 退出码等于失败面 E2E 登记值', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
})

test('B45S04 追踪分组覆盖 Web、移动端、服务端与数据层', () => {
  assert.deepEqual(TRACE_GROUPS.map((group) => group.id), ['web-entry', 'mobile-entry', 'http-and-host', 'cross-device-and-data'])
  const files = TRACE_GROUPS.flatMap((group) => Object.keys(group.files))
  assert.ok(files.includes('front/src/router/builtinRoutes.ts'))
  assert.ok(files.includes('mobile_app/lib/app/app_routes.dart'))
  assert.ok(files.includes('backend/internal/system/router.go'))
  assert.ok(files.includes('backend/internal/migration/baseline.sql'))
})

test('B45S04 真实仓库端到端负向链路为空', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B45S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 5, status: 'PASSED' })
  assert.ok(text.includes('rows=4 exit=243'))
  assert.equal((text.match(/b45-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B45S04 任一链路残留都必须使负向验收失败', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b45-s04-'))
  mkdirSync(resolve(root, 'backend/internal/system'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/system/router.go'), 'package system\n// registerChatImportRoutes\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('registerChatImportRoutes')))
})

test('B45S04 evaluate 结果无问题且检查全绿', () => {
  const result = evaluate({ root: repoRoot })
  assert.deepEqual(result.problems, [])
  assert.ok(result.checks.every((item) => item.ok === true))
  assert.ok(result.coverage.entries > 0)
})

test('B45S04 已落盘报告通过 schema 校验', () => {
  const reportPath = artifactPath(repoRoot, card)
  if (!existsSync(reportPath)) return
  const report = JSON.parse(readFileSync(reportPath, 'utf8'))
  assert.equal(report.cardId, CARD_ID)
  assert.equal(report.status, 'PASSED')
  assert.deepEqual(verifyReport(report), [])
})
