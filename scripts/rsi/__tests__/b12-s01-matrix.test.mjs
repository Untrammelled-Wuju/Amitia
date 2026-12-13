import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  REPLAN_FILE,
  validateSource
} from '../b12-s01-matrix.mjs'
import {
  FORBIDDEN_TOKEN_GROUPS,
  REQUIRED_TOKEN_GROUPS,
  RETIRED_PATHS,
  replanRetirementInventory
} from '../lib/replan-retirement.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B12S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B12S01 证据行数量固定且保留历史说明', () => {
  assert.equal(EVIDENCE_ROWS.length, 6)
  assert.ok(EVIDENCE_ROWS.some((row) => row.includes('R11-15')))
  assert.equal(RETIRED_PATHS.length, 2)
  assert.ok(RETIRED_PATHS.includes(REPLAN_FILE))
})

test('B12S01 源码守卫在真实仓库全部命中（负向退役验收）', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B12S01 退役实现缺席且无孤儿生产引用', () => {
  const inventory = replanRetirementInventory(repoRoot)
  assert.deepEqual(inventory.retiredPaths.present, [])
  for (const file of RETIRED_PATHS) assert.equal(existsSync(resolve(repoRoot, file)), false)
  assert.equal(inventory.orphans.hits, 0)
  assert.ok(inventory.forbidden.groups.length >= FORBIDDEN_TOKEN_GROUPS.length)
  assert.ok(inventory.required.groups.length === REQUIRED_TOKEN_GROUPS.length)
  assert.ok(inventory.entries > 0)
})

test('B12S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 4, status: 'PASSED' })
  assert.ok(text.includes('rows=6 exit=240'))
  assert.equal((text.match(/b12-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B12S01 缺锚点夹具必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b12-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= 3)
  assert.ok(problems.some((item) => item.includes('锚点缺失')))
})

test('B12S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w2/B12-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'Retired')
  assert.ok(report.coverage.entries > 0)
})
