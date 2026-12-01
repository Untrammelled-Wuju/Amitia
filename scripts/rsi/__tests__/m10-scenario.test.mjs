import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_SCENARIO,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseScenarioInventory,
  parseVitestOutput,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m10-s08-scenario.mjs'

test('S08 退出码独占', () => assert.equal(EXIT_SCENARIO, 118))
test('S08 用例数固定', () => assert.equal(EXPECTED_TESTS, 14))
test('S08 清单解析', () => {
  const source = 'class UiAckLedger {} replayAllowed: false browserAck: "blocked" rollback cannot hide'
  const tests = 'it("a", () => {}); it("b", () => {});'
  assert.deepEqual(parseScenarioInventory(source, tests), {
    tests: 2,
    steps: 0,
    ledger: true,
    replayBlocked: true,
    browserBlocked: true,
    rollbackHonest: true
  })
})
test('S08 清单缺失即报', () => {
  const inventory = { tests: 14, steps: 5, ledger: true, replayBlocked: true, browserBlocked: true, rollbackHonest: true }
  assert.deepEqual(validateInventory(inventory), [])
  assert.ok(validateInventory({ ...inventory, tests: 13 }).some((problem) => problem.includes('tests=13')))
  assert.ok(validateInventory({ ...inventory, ledger: false }).some((problem) => problem.includes('ledger=false')))
  assert.ok(validateInventory({ ...inventory, replayBlocked: false }).some((problem) => problem.includes('replayBlocked=false')))
})
test('S08 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('S08 渲染包含隔离与 15 行', () => {
  const text = renderEvidence(
    { vitest: { passed: 14, failed: 0, total: 14 }, typecheckExit: 0 },
    { steps: 5, ledger: true }
  )
  assert.ok(text.includes('isolation: steps=5 ledger=true browser_ack=blocked'))
  assert.ok(text.includes('guards=25'))
  assert.ok(text.includes('vitest passed=14 failed=0 total=14'))
  assert.equal((text.match(/m10-s08 /g) ?? []).length, 15)
})
test('S08 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 15)
  assert.ok(EVIDENCE_ROWS[0].includes('five steps'))
  assert.ok(EVIDENCE_ROWS[14].includes('component E2E'))
})
test('S08 空清单被拦下', () => {
  assert.equal(validateInventory(parseScenarioInventory('', '')).length, 5)
})
test('S08 vitest 输出解析', () => {
  assert.deepEqual(parseVitestOutput('Tests  14 passed (14)'), { passed: 14, total: 14, failed: 0 })
  assert.deepEqual(parseVitestOutput('Tests  2 failed | 12 passed (14)'), { passed: 12, failed: 2, total: 14 })
  assert.equal(parseVitestOutput('no tests').failed, 1)
})
test('S08 渲染失败仍输出证据', () => {
  const text = renderEvidence({ vitest: { passed: 12, failed: 2, total: 14 }, typecheckExit: 1 }, { steps: 5, ledger: true })
  assert.ok(text.includes('vitest passed=12 failed=2 total=14'))
  assert.ok(text.includes('typecheck exit=1'))
})
