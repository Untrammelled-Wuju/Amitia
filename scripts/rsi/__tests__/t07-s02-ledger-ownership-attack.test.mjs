import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_LEDGER_ATTACK,
  SOURCE_GUARDS,
  TEST_FILE,
  replaySequence,
  temporaryDatabaseOnly,
  unknownBranch,
  validateSource
} from '../t07-s02-ledger-ownership-attack.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T07S02 退出码独占登记值', () => {
  assert.equal(EXIT_LEDGER_ATTACK, 229)
  assert.equal(cardById('T07-S02').exitCode, EXIT_LEDGER_ATTACK)
})

test('T07S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 11)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('T07S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T07S02 UNKNOWN 分支与重放门禁真实存在', () => {
  const unknown = unknownBranch(repoRoot)
  assert.equal(unknown.classifies, true)
  assert.equal(unknown.writesUnknown, true)
  assert.equal(unknown.returnsClassified, true)
  const replay = replaySequence(repoRoot)
  assert.equal(replay.reconcilesUnknown, true)
  assert.equal(replay.callsReconcile, true)
  assert.equal(replay.blocksReplay, true)
  assert.equal(replay.rejectsWithoutAuthority, true)
})

test('T07S02 对抗测试带 rsi_trust 标签且只用临时库', () => {
  const text = readFileSync(resolve(repoRoot, TEST_FILE), 'utf8')
  assert.ok(text.startsWith('//go:build rsi_trust'))
  const database = temporaryDatabaseOnly(repoRoot)
  assert.equal(database.temp, true)
  assert.equal(database.production, false)
})

test('T07S02 渲染包含全部证据行与退出码', () => {
  const card = cardById('T07-S02')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8 })
  assert.ok(text.includes('rows=11 exit=229 checks=8'))
  assert.equal((text.match(/t07-s02 /g) ?? []).length, 12)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T07S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t07s02-'))
  mkdirSync(resolve(root, 'backend/internal/devicemesh/executionjournal'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/devicemesh/executionjournal/ledger.go'), 'package executionjournal\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('ledger_unknown_rsi_trust_test.go')))
})

test('T07S02 已落盘报告通过 schema 校验', async () => {
  const { existsSync } = await import('node:fs')
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w4/T07-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 229)
})
