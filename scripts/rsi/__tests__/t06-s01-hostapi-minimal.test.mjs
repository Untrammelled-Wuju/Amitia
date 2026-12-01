import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_HOSTAPI_MINIMAL,
  EXPECTED_EMPTY_MAPPINGS,
  SOURCE_GUARDS,
  callOrder,
  mappingAudit,
  validateSource
} from '../t06-s01-hostapi-minimal.mjs'
import { cardByExit, cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T06S01 退出码独占登记值', () => {
  assert.equal(EXIT_HOSTAPI_MINIMAL, 226)
  assert.equal(cardById('T06-S01').exitCode, EXIT_HOSTAPI_MINIMAL)
  assert.equal(cardByExit(EXIT_HOSTAPI_MINIMAL).id, 'T06-S01')
})

test('T06S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('T06S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T06S01 已注册方法必然有权限映射', () => {
  const audit = mappingAudit(repoRoot)
  assert.equal(audit.registered, 95)
  assert.deepEqual(audit.missing, [])
  assert.deepEqual(audit.empty, [...EXPECTED_EMPTY_MAPPINGS].sort())
  assert.equal(audit.mappingOnly.length, 14)
})

test('T06S01 Call 校验次序为白名单→审计→权限→Scope→执行→审计', () => {
  const order = callOrder(repoRoot)
  assert.ok(order.whitelist >= 0)
  assert.ok(order.whitelist < order.auditStart)
  assert.ok(order.auditStart < order.permission)
  assert.ok(order.permission < order.scope)
  assert.ok(order.scope < order.handler)
  assert.ok(order.handler < order.auditEnd)
})

test('T06S01 渲染包含全部证据行与退出码', () => {
  const card = cardById('T06-S01')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8 })
  assert.ok(text.includes('rows=10 exit=226 checks=8'))
  assert.equal((text.match(/t06-s01 /g) ?? []).length, 11)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T06S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t06s01-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/host_api'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/extension/kernel/host_api/capability_matrix.go'), 'package host_api\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('permission_mapping.go')))
  assert.ok(problems.some((item) => item.includes('capability_matrix.go')))
})

test('T06S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w1/T06-S01.json')
  assert.ok(existsSync(path))
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 226)
  assert.equal(report.cannotTakeOver.includes('AllRegisteredMethods'), true)
})
