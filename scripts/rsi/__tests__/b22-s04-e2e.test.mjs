import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  EXPECTED_DEADLETTER_STAGES,
  EXPECTED_NO_BUILTIN,
  EXPECTED_RETRY_STAGES,
  EXPECTED_SUCCEEDED_STAGES,
  SOURCE_GUARDS,
  caseRows,
  parseFlatRow,
  parseRows,
  runEventProbe,
  runRouterProbe,
  validateSource
} from '../b22-s04-e2e.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B22S04 退出码等于失败面 E2E 登记值', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
})

test('B22S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 7)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_SUCCEEDED_STAGES, 'pending>succeeded')
  assert.equal(EXPECTED_RETRY_STAGES, 'pending>retry_wait')
  assert.equal(EXPECTED_DEADLETTER_STAGES, 'pending>dead_letter')
})

test('B22S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B22S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b22-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B22S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b22-s04-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('event_dispatcher.go')))
})

test('B22S04 投递计划：活跃订阅 1 条、无订阅与未授权 0 条', () => {
  const probe = runEventProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftover, false)
  const cases = caseRows(probe.rows)
  assert.equal(cases['plan-active'].deliveries, '1')
  assert.equal(cases['plan-active'].status, 'pending')
  assert.equal(cases['plan-active'].projected, 'true')
  assert.equal(cases['plan-active'].dispatched, 'dispatched')
  assert.equal(cases['plan-none'].deliveries, '0')
  assert.equal(cases['plan-none'].dispatched, 'dispatched')
  assert.equal(cases['plan-denied'].deliveries, '0')
  assert.equal(cases['plan-denied'].denyReason, 'permission_denied')
})

test('B22S04 投递执行：成功/重试/死信三条链路状态正确', () => {
  const probe = runEventProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases['deliver-succeeded'].stages, EXPECTED_SUCCEEDED_STAGES)
  assert.equal(cases['deliver-succeeded'].handlerCalls, '1')
  assert.equal(cases['deliver-retry'].stages, EXPECTED_RETRY_STAGES)
  assert.equal(cases['deliver-retry'].code, 'timeout')
  assert.equal(cases['deliver-retry'].handlerCalls, '1')
  assert.equal(cases['deliver-retry'].deadLetters, '0')
  assert.equal(cases['deliver-deadletter'].stages, EXPECTED_DEADLETTER_STAGES)
  assert.equal(cases['deliver-deadletter'].code, 'permission_denied')
  assert.equal(cases['deliver-deadletter'].deadLetters, '1')
})

test('B22S04 关闭态与未知订阅不得调用处理器', () => {
  const probe = runEventProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases['deliver-inactive'].status, 'skipped')
  assert.equal(cases['deliver-inactive'].code, 'subscription_inactive')
  assert.ok(String(cases['deliver-inactive'].reason).startsWith('permission_denied'))
  assert.equal(cases['deliver-inactive'].handlerCalls, '0')
  assert.equal(cases['deliver-missing'].status, 'skipped')
  assert.equal(cases['deliver-missing'].code, 'handler_not_found')
  assert.equal(cases['deliver-missing'].handlerCalls, '0')
  assert.equal(cases.resolve.matched, '1')
  assert.equal(cases.resolve.versionMismatch, '0')
})

test('B22S04 无内置 provider：no_builtin 且 invoker 零调用', () => {
  const probe = runRouterProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftover, false)
  const cases = caseRows(probe.rows)
  assert.equal(cases.router.reason, EXPECTED_NO_BUILTIN)
  assert.equal(cases.router.sentinel, 'true')
  assert.equal(cases.router.invokerCalls, '0')
  assert.equal(cases.router.service, 'extension.event.subscription')
})

test('B22S04 探针输出行前缀可解析且不混入其他卡', () => {
  const sample = '=== RUN TestX\nb22-s04 plan-active deliveries=1 status=pending\nb22-s03 registry accepted=1\nPASS'
  const rows = parseRows(sample)
  assert.equal(rows.length, 1)
  const cases = caseRows(rows)
  assert.equal(cases['plan-active'].deliveries, '1')
  const flat = parseFlatRow('stages=pending>succeeded handlerCalls=1')
  assert.equal(flat.stages, 'pending>succeeded')
  assert.equal(flat.handlerCalls, '1')
})

test('B22S04 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B22-S04.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 243)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.deadLetters, 1)
  assert.equal(report.coverage.noBuiltinProbes, 1)
})
