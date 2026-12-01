import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_HOST_ISOLATION,
  SOURCE_GUARDS,
  countQuarantineJudgements,
  hasFactoryOwnerLock,
  hasStartQuarantineGate,
  validateSource
} from '../t03-s01-host-isolation.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T03S01 退出码独占登记值', () => {
  assert.equal(EXIT_HOST_ISOLATION, 220)
  assert.equal(cardById('T03-S01').exitCode, EXIT_HOST_ISOLATION)
})

test('T03S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 11)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('T03S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T03S01 隔离判定与启停门在真实仓库成立', () => {
  assert.equal(countQuarantineJudgements(repoRoot), 1)
  assert.equal(hasStartQuarantineGate(repoRoot), true)
  assert.equal(hasFactoryOwnerLock(repoRoot), true)
})

test('T03S01 渲染包含全部证据行与退出码', () => {
  const card = cardById('T03-S01')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7 })
  assert.ok(text.includes('rows=11 exit=220 checks=7'))
  assert.equal((text.match(/t03-s01 /g) ?? []).length, 12)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T03S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t03s01-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/trusted_service'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/extension/kernel/trusted_service/supervisor.go'), 'package trusted_service\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('trusted_service/supervisor.go')))
})

test('T03S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w2/T03-S01.json')
  assert.ok(existsSync(path))
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 220)
  assert.equal(report.checks.length, 7)
})
