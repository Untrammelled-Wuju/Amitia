import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_LIST_WINDOW,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseVitestOutput,
  parseWindowInventory,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m10-s06-list-window.mjs'

test('S06 退出码独占', () => assert.equal(EXIT_LIST_WINDOW, 116))
test('S06 用例数固定', () => assert.equal(EXPECTED_TESTS, 19))
test('S06 清单解析', () => {
  const source = 'class PluginListWindow {} class PluginListChannel {} class PluginPageBinding {} full: false disposeAll'
  const tests = 'it("a", () => {}); it("b", () => {});'
  assert.deepEqual(parseWindowInventory(source, tests), {
    tests: 2,
    windowClass: true,
    channelClass: true,
    bindingClass: true,
    incremental: true,
    dispose: true
  })
})
test('S06 清单缺失即报', () => {
  const inventory = { tests: 19, windowClass: true, channelClass: true, bindingClass: true, incremental: true, dispose: true }
  assert.deepEqual(validateInventory(inventory), [])
  assert.ok(validateInventory({ ...inventory, tests: 18 }).some((problem) => problem.includes('tests=18')))
  assert.ok(validateInventory({ ...inventory, channelClass: false }).some((problem) => problem.includes('channelClass=false')))
  assert.ok(validateInventory({ ...inventory, incremental: false }).some((problem) => problem.includes('incremental=false')))
})
test('S06 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('S06 vitest 输出解析', () => {
  assert.deepEqual(parseVitestOutput('Tests  19 passed (19)'), { passed: 19, total: 19, failed: 0 })
  assert.deepEqual(parseVitestOutput('Tests  2 failed | 17 passed (19)'), { passed: 17, failed: 2, total: 19 })
  assert.equal(parseVitestOutput('no tests').failed, 1)
})
test('S06 渲染包含隔离与 19 行', () => {
  const text = renderEvidence(
    { vitest: { passed: 19, failed: 0, total: 19 }, typecheckExit: 0 },
    { windowClass: true, channelClass: true, bindingClass: true, incremental: true, dispose: true }
  )
  assert.ok(text.includes('isolation: window=true channel=true binding=true incremental=true'))
  assert.ok(text.includes('guards=29'))
  assert.ok(text.includes('vitest passed=19 failed=0 total=19'))
  assert.equal((text.match(/m10-s06 /g) ?? []).length, 19)
})
test('S06 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 19)
  assert.ok(EVIDENCE_ROWS[0].includes('window 2000'))
  assert.ok(EVIDENCE_ROWS[18].includes('invalid subscribe'))
})
test('S06 空源码不产生假清单', () => {
  assert.deepEqual(parseWindowInventory('', ''), {
    tests: 0,
    windowClass: false,
    channelClass: false,
    bindingClass: false,
    incremental: false,
    dispose: false
  })
})
test('S06 full:false 才算增量', () => {
  assert.equal(parseWindowInventory('full: false', '').incremental, true)
  assert.equal(parseWindowInventory('full: true', '').incremental, false)
})
test('S06 渲染失败仍输出证据', () => {
  const text = renderEvidence({ vitest: { passed: 17, failed: 2, total: 19 }, typecheckExit: 1 }, { windowClass: true, channelClass: true, bindingClass: true, incremental: true, dispose: true })
  assert.ok(text.includes('vitest passed=17 failed=2 total=19'))
  assert.ok(text.includes('typecheck exit=1'))
})
test('S06 空清单被拦下', () => {
  assert.equal(validateInventory(parseWindowInventory('', '')).length, 6)
})
