import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  EXPECTED_APPROVAL_STEPS,
  EXPECTED_AUTO_STEPS,
  EXPECTED_DENY_WARNING,
  EXPECTED_NO_CANDIDATE_CODE,
  EXPECTED_NO_COMPATIBLE_CODE,
  EXPECTED_TOOL_IDS,
  SOURCE_GUARDS,
  caseRows,
  parseCaseFields,
  planOrder,
  validateSource
} from '../b19-s04-e2e.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B19S04 退出码等于失败面 E2E 登记值', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
  assert.equal(card.worker, 'w3')
})

test('B19S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 12)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_APPROVAL_STEPS, 'await_approval>install>enable>reconcile')
  assert.equal(EXPECTED_AUTO_STEPS, 'install>reconcile')
  assert.deepEqual(EXPECTED_TOOL_IDS, ['acquisition/capability/find', 'acquisition/capability/acquire'])
})

test('B19S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B19S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b19-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B19S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b19-s04-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('acquisition/planner.go')))
})

test('B19S04 大小写字段带空格的警告被完整保留', () => {
  const fields = parseCaseFields('action=deny steps=0 denied=true warnings=all candidates denied by policy')
  assert.equal(fields.action, 'deny')
  assert.equal(fields.denied, 'true')
  assert.equal(fields.warnings, EXPECTED_DENY_WARNING)
  const cases = caseRows(['case=plan-deny action=deny steps=0 denied=true warnings=all candidates denied by policy'])
  assert.equal(cases['plan-deny'].warnings, EXPECTED_DENY_WARNING)
})

test('B19S04 计划链次序在源码中可判定', () => {
  const order = planOrder(repoRoot)
  assert.equal(order.dedupeBeforeCapability, true)
  assert.equal(order.capabilityBeforeRank, true)
  assert.equal(order.rankBeforePlan, true)
})

test('B19S04 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B19-S04.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 243)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.plans, 5)
  assert.equal(report.coverage.errorCases, 2)
  assert.equal(report.coverage.tools, 2)
  assert.equal(report.coverage.installed, 0)
  const rows = report.rows.join('\n')
  assert.ok(rows.includes(EXPECTED_APPROVAL_STEPS))
  assert.ok(rows.includes(EXPECTED_AUTO_STEPS))
  assert.ok(rows.includes(EXPECTED_DENY_WARNING))
  assert.ok(rows.includes(EXPECTED_NO_CANDIDATE_CODE))
  assert.ok(rows.includes(EXPECTED_NO_COMPATIBLE_CODE))
  assert.ok(rows.includes(EXPECTED_TOOL_IDS[0]))
})
