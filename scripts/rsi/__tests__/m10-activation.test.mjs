import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_ACTIVATION,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseActivationInventory,
  parseVitestOutput,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m10-s04-activation.mjs'

test('S04 退出码独占', () => assert.equal(EXIT_ACTIVATION, 114))
test('S04 用例数固定', () => assert.equal(EXPECTED_TESTS, 17))
test('S04 清单解析', () => {
  const source = [
    'type Code = "revision_required" | "revision_conflict" | "invalid_layout" | "apply_failed" | "verify_failed" | "restore_failed" | "nothing_to_undo";',
    'constructor(initial, hooks, historyLimit = 5) {}',
    'await this.tryRestore(previous); await this.tryRestore(previous); await this.tryRestore(previous);'
  ].join('\n')
  const tests = 'it("a", () => {}); it("b", () => {});'
  assert.deepEqual(parseActivationInventory(source, tests), {
    errorCodes: 7,
    tests: 2,
    defaultHistory: 5,
    restores: 3
  })
})
test('S04 清单缺失即报', () => {
  const inventory = { errorCodes: 7, tests: 17, defaultHistory: 5, restores: 4 }
  assert.deepEqual(validateInventory(inventory), [])
  assert.ok(validateInventory({ ...inventory, errorCodes: 6 }).some((problem) => problem.includes('errorCodes=6')))
  assert.ok(validateInventory({ ...inventory, tests: 16 }).some((problem) => problem.includes('tests=16')))
  assert.ok(validateInventory({ ...inventory, defaultHistory: 3 }).some((problem) => problem.includes('defaultHistory=3')))
  assert.ok(validateInventory({ ...inventory, restores: 1 }).some((problem) => problem.includes('restores=1')))
})
test('S04 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('S04 vitest 输出解析', () => {
  assert.deepEqual(parseVitestOutput('Tests  17 passed (17)'), { passed: 17, total: 17, failed: 0 })
  assert.deepEqual(parseVitestOutput('Tests  3 failed | 14 passed (17)'), { passed: 14, failed: 3, total: 17 })
  assert.equal(parseVitestOutput('no tests').failed, 1)
})
test('S04 渲染包含隔离与 15 行', () => {
  const text = renderEvidence(
    { vitest: { passed: 17, failed: 0, total: 17 }, typecheckExit: 0 },
    { errorCodes: 7, defaultHistory: 5, restores: 4 }
  )
  assert.ok(text.includes('isolation: error_codes=7 history_limit=5 restore_sites=4'))
  assert.ok(text.includes('guards=25'))
  assert.ok(text.includes('vitest passed=17 failed=0 total=17'))
  assert.equal((text.match(/m10-s04 /g) ?? []).length, 15)
})
test('S04 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 15)
  assert.ok(EVIDENCE_ROWS[0].includes('revision=3'))
  assert.ok(EVIDENCE_ROWS[14].includes('one winner'))
})
test('S04 空源码不产生假清单', () => {
  assert.deepEqual(parseActivationInventory('', ''), { errorCodes: 0, tests: 0, defaultHistory: 0, restores: 0 })
})
test('S04 错误码去重计数', () => {
  assert.equal(parseActivationInventory('"apply_failed" "apply_failed" "verify_failed"', '').errorCodes, 2)
})
test('S04 历史默认值只认构造参数', () => {
  assert.equal(parseActivationInventory('constructor(initial, hooks, historyLimit = 5)', '').defaultHistory, 5)
  assert.equal(parseActivationInventory('this.historyLimit = 3', '').defaultHistory, 0)
})
test('S04 恢复点阈值', () => {
  assert.ok(validateInventory({ errorCodes: 7, tests: 17, defaultHistory: 5, restores: 2 }).some((problem) => problem.includes('restores=2')))
})
test('S04 渲染失败仍输出证据', () => {
  const text = renderEvidence({ vitest: { passed: 14, failed: 3, total: 17 }, typecheckExit: 1 }, { errorCodes: 7, defaultHistory: 5, restores: 4 })
  assert.ok(text.includes('vitest passed=14 failed=3 total=17'))
  assert.ok(text.includes('typecheck exit=1'))
})
test('S04 空清单被拦下', () => {
  assert.equal(validateInventory(parseActivationInventory('', '')).length, 4)
})
