import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  DECISION_NOTE,
  DECISION_REQUIRED,
  EVIDENCE_ROWS,
  EXIT_SERVICE_GRAPH_ATTACK,
  SOURCE_GUARDS,
  guardTagIsolated,
  productionPriorityUntouched,
  validateSource
} from '../t04-s02-service-graph-attack.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T04S02 退出码独占登记值', () => {
  assert.equal(EXIT_SERVICE_GRAPH_ATTACK, 223)
  assert.equal(cardById('T04-S02').exitCode, EXIT_SERVICE_GRAPH_ATTACK)
})

test('T04S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 9)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('T04S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T04S02 守卫已合入默认编译', () => {
  assert.ok(!String(guardTagIsolated(repoRoot) ?? '').startsWith('//go:build rsi_'))
  const production = productionPriorityUntouched(repoRoot)
  assert.equal(production.keepsPrioritySort, true)
  assert.equal(production.wiresGuard, false)
})

test('T04S02 决策标记必须为真且带说明', () => {
  assert.equal(DECISION_REQUIRED, true)
  assert.ok(DECISION_NOTE.includes('默认关闭'))
  assert.ok(DECISION_NOTE.includes('产品决策'))
})

test('T04S02 渲染包含全部证据行与退出码', () => {
  const card = cardById('T04-S02')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7 })
  assert.ok(text.includes('rows=9 exit=223 checks=7'))
  assert.equal((text.match(/t04-s02 /g) ?? []).length, 10)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T04S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t04s02-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/authority'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/extension/kernel/authority/trusted_root.go'), 'package authority\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('trust_order_guard.go')))
  assert.ok(problems.some((item) => item.includes('CannotTakeOver')))
})

test('T04S02 已落盘报告通过 schema 校验且带决策字段', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w3/T04-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 223)
  assert.equal(report.decisionRequired, true)
  assert.equal(report.decisionNote, DECISION_NOTE)
})
