import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_AUDIT_CHAIN_ATTACK,
  SOURCE_GUARDS,
  passthroughShape,
  validateSource
} from '../t02-s02-audit-chain-attack.mjs'
import { cardByExit, cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T02S02 退出码独占登记值', () => {
  assert.equal(EXIT_AUDIT_CHAIN_ATTACK, 219)
  assert.equal(cardById('T02-S02').exitCode, EXIT_AUDIT_CHAIN_ATTACK)
  assert.equal(cardByExit(EXIT_AUDIT_CHAIN_ATTACK).id, 'T02-S02')
})

test('T02S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 11)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('T02S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T02S02 原错透传与拒绝审计在源码中成立', () => {
  const shape = passthroughShape(repoRoot)
  assert.equal(shape.auditFailClosedConcat, true)
  assert.equal(shape.permissionNotWired, true)
  assert.equal(shape.permissionErrPassthrough, true)
  assert.ok(shape.auditRecordOnEveryReject >= 9)
})

test('T02S02 渲染包含全部证据行与退出码', () => {
  const card = cardById('T02-S02')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7 })
  assert.ok(text.includes('rows=11 exit=219 checks=7'))
  assert.equal((text.match(/t02-s02 /g) ?? []).length, 12)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T02S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t02s02-'))
  mkdirSync(resolve(root, 'backend/internal/securityaudit'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/securityaudit/repository.go'), 'package securityaudit\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('host_api/gateway.go')))
  assert.ok(problems.some((item) => item.includes('permission_adapter.go')))
})

test('T02S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w1/T02-S02.json')
  assert.ok(existsSync(path))
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 219)
  assert.equal(report.checks.length, 7)
})
