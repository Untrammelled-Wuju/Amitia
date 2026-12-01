import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_AUDIT_CHAIN,
  SOURCE_GUARDS,
  auditCoverage,
  validateSource
} from '../t02-s01-audit-chain.mjs'
import { cardByExit, cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T02S01 退出码独占登记值', () => {
  assert.equal(EXIT_AUDIT_CHAIN, 218)
  assert.equal(cardById('T02-S01').exitCode, EXIT_AUDIT_CHAIN)
  assert.equal(cardByExit(EXIT_AUDIT_CHAIN).id, 'T02-S01')
})

test('T02S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 11)
  assert.equal(SOURCE_GUARDS.length, 4)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('T02S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T02S01 Call 内返回路径与审计写入一一对应', () => {
  const coverage = auditCoverage(repoRoot)
  assert.equal(coverage.auditCalls, 10)
  assert.equal(coverage.returns, 10)
  assert.equal(coverage.recordCallSites, 1)
  assert.equal(coverage.recordStartSites, 1)
  assert.equal(coverage.failClosedBranch, true)
  assert.ok(coverage.rejectedBranches >= 5)
})

test('T02S01 渲染包含全部证据行与退出码', () => {
  const card = cardById('T02-S01')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8 })
  assert.ok(text.includes('rows=11 exit=218 checks=8'))
  assert.equal((text.match(/t02-s01 /g) ?? []).length, 12)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T02S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t02s01-'))
  mkdirSync(resolve(root, 'backend/internal/securityaudit'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/securityaudit/repository.go'), 'package securityaudit\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('host_api/gateway.go')))
  assert.ok(problems.some((item) => item.includes('repository.go')))
})

test('T02S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w1/T02-S01.json')
  assert.ok(existsSync(path))
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 218)
  assert.equal(report.cannotTakeOver.includes('AuditRepository.Insert'), true)
})
