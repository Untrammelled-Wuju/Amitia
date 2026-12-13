import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  evaluate,
  validateSource
} from '../b45-s01-matrix.mjs'
import {
  RETIRED_PATHS,
  retirementInventory
} from '../lib/chat-import-retirement.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B45S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B45S01 证据行固定且明确本卡为退役负向验收', () => {
  assert.equal(EVIDENCE_ROWS.length, 5)
  assert.ok(EVIDENCE_ROWS.some((row) => row.includes('全链路退役')))
})

test('B45S01 真实仓库负向清单为空', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B45S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 4, status: 'PASSED' })
  assert.ok(text.includes('rows=5 exit=240'))
  assert.equal((text.match(/b45-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B45S01 缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b45-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= 3)
  assert.ok(problems.every((item) => item.includes('仍存在') || item.includes('缺失') || item.includes('仍含')))
})

test('B45S01 退役路径清单非空且逐条缺席', () => {
  assert.ok(RETIRED_PATHS.length >= 10)
  const inventory = retirementInventory(repoRoot)
  assert.equal(inventory.retiredPaths.present.length, 0)
  assert.equal(inventory.forbidden.hits, 0)
  assert.ok(inventory.entries > 0)
})

test('B45S01 evaluate 结果无问题且覆盖非零', () => {
  const result = evaluate({ root: repoRoot })
  assert.deepEqual(result.problems, [])
  assert.ok(result.coverage.entries > 0)
  assert.equal(result.coverage.unmapped, 0)
  assert.equal(result.coverage.routeRegistrations, 0)
  assert.equal(result.coverage.builtinDeclaration, 'Retired')
})

test('B45S01 已落盘报告通过 schema 校验', () => {
  const reportPath = artifactPath(repoRoot, card)
  if (!existsSync(reportPath)) return
  const report = JSON.parse(readFileSync(reportPath, 'utf8'))
  assert.equal(report.cardId, CARD_ID)
  assert.equal(report.status, 'PASSED')
  assert.deepEqual(verifyReport(report), [])
})
