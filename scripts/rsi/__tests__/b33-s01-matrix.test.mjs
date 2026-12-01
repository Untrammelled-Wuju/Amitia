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
  evaluate,
  sameBasenameAudit,
  validateSource
} from '../b33-s01-matrix.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B33S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B33S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 7)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B33S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B33S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=7 exit=240'))
  assert.equal((text.match(/b33-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B33S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b33-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
})

test('B33S01 同名基名与路由级盘点自洽', () => {
  const inv = crossCheckInventory(repoRoot)
  assert.equal(inv.found, true)
  assert.deepEqual(inv.problems, [])
  const base = sameBasenameAudit(repoRoot)
  assert.deepEqual(base.problems, [])
  assert.ok(base.handlerCount >= 1)
  assert.ok(base.providerCount >= 1)
})

test('B33S01 实扫目录入口覆盖且仅命中已知启发式路由碰撞', () => {
  const result = evaluate({ root: repoRoot })
  assert.deepEqual(result.problems, [])
  assert.ok(result.coverage.entries > 0)
  assert.equal(result.coverage.heuristicRouteCollisions, 45)
  assert.equal(result.coverage.builtinDeclaration, 'NoBuiltin')
})

test('B33S01 已落盘报告通过 schema 校验', () => {
  const reportPath = artifactPath(repoRoot, card)
  if (!existsSync(reportPath)) return
  const report = JSON.parse(readFileSync(reportPath, 'utf8'))
  assert.equal(report.cardId, CARD_ID)
  assert.equal(report.status, 'PASSED')
  assert.deepEqual(verifyReport(report), [])
})
