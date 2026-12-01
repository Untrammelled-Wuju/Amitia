import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_BUDGET_LEDGER,
  FORBIDDEN_SOURCE,
  ROUND_COST_FIELDS,
  SOURCE_GUARDS,
  renderEvidence,
  structBody,
  validateSource
} from '../m18-s09-budget.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('M18S09 退出码独占', () => assert.equal(EXIT_BUDGET_LEDGER, 212))
test('M18S09 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 8))
test('M18S09 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.ok(SOURCE_GUARDS.length >= 12)
  assert.equal(new Set(SOURCE_GUARDS).size, SOURCE_GUARDS.length)
})
test('M18S09 逐轮成本字段固定', () => {
  assert.deepEqual(ROUND_COST_FIELDS, ['TokensIn', 'TokensOut', 'WallTimeMs', 'Trials', 'TargetTokens'])
})
test('M18S09 结构体切片工具可用', () => {
  const body = 'type RoundCost struct {\n\tTokensIn int\n}\n\ntype Other struct {\n\tB string\n}\n'
  assert.equal(structBody(body, 'RoundCost'), 'type RoundCost struct {\n\tTokensIn int')
  assert.equal(structBody(body, 'Missing'), '')
})
test('M18S09 反向守卫覆盖持久化与并发', () => {
  for (const forbidden of ['AutoMigrate', 'database/sql', 'net/http', 'go func(', 'time.After']) {
    assert.ok(FORBIDDEN_SOURCE.includes(forbidden))
  }
})
test('M18S09 渲染包含 8 行证据', () => {
  const text = renderEvidence({ exit: 0, passed: 8 })
  assert.ok(text.startsWith('invocation=meta-budget-ledger'))
  assert.ok(text.includes(`rows=8 guards=${SOURCE_GUARDS.length} goPassed=8`))
  assert.equal((text.match(/m18-s09 /g) ?? []).length, 8)
})
test('M18S09 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('overrun'))
  assert.ok(EVIDENCE_ROWS[3].includes('tokens'))
  assert.ok(EVIDENCE_ROWS[7].includes('digest'))
})
