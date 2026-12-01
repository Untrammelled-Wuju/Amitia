import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_RUNTIME_HEALTH,
  SOURCE_GUARDS,
  checkerNeverClaimsUnknownHealthy,
  countHealthConclusionProducers,
  observabilityIsReadOnly,
  validateSource
} from '../t08-s01-runtime-health.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T08S01 退出码独占登记值', () => {
  assert.equal(EXIT_RUNTIME_HEALTH, 230)
  assert.equal(cardById('T08-S01').exitCode, EXIT_RUNTIME_HEALTH)
})

test('T08S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('T08S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T08S01 健康结论归属在真实仓库成立', () => {
  assert.equal(countHealthConclusionProducers(repoRoot), 1)
  assert.equal(observabilityIsReadOnly(repoRoot), true)
  assert.equal(checkerNeverClaimsUnknownHealthy(repoRoot), true)
})

test('T08S01 渲染包含全部证据行与退出码', () => {
  const card = cardById('T08-S01')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8 })
  assert.ok(text.includes('rows=10 exit=230 checks=8'))
  assert.equal((text.match(/t08-s01 /g) ?? []).length, 11)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T08S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t08s01-'))
  mkdirSync(resolve(root, 'backend/internal/runtimehost'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/runtimehost/supervisor.go'), 'package runtimehost\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('runtimehost/supervisor.go')))
})

test('T08S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w2/T08-S01.json')
  assert.ok(existsSync(path))
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 230)
  assert.equal(report.checks.length, 8)
})
