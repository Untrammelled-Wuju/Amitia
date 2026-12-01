import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_BOUNDARY_HOST,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseBoundaryInventory,
  parseVitestOutput,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m10-s05-boundary-host.mjs'

test('S05 退出码独占', () => assert.equal(EXIT_BOUNDARY_HOST, 115))
test('S05 用例数固定', () => assert.equal(EXPECTED_TESTS, 15))
test('S05 清单解析', () => {
  const source = 'import onErrorCaptured\nonErrorCaptured(() => { return false; })'
  const host = '<ExtensionErrorBoundary slot-id="extension.page.main">'
  const tests = 'it("a", () => {}); it("b", () => {});'
  assert.deepEqual(parseBoundaryInventory(source, host, tests), {
    tests: 2,
    captures: 2,
    stopPropagation: 1,
    hostWraps: true,
    stackSurface: false
  })
})
test('S05 清单缺失即报', () => {
  const inventory = { tests: 15, captures: 1, stopPropagation: 1, hostWraps: true, stackSurface: true }
  assert.deepEqual(validateInventory(inventory), [])
  assert.ok(validateInventory({ ...inventory, tests: 14 }).some((problem) => problem.includes('tests=14')))
  assert.ok(validateInventory({ ...inventory, captures: 0 }).some((problem) => problem.includes('captures=0')))
  assert.ok(validateInventory({ ...inventory, stopPropagation: 0 }).some((problem) => problem.includes('stopPropagation=0')))
  assert.ok(validateInventory({ ...inventory, hostWraps: false }).some((problem) => problem.includes('does not wrap')))
  assert.ok(validateInventory({ ...inventory, stackSurface: false }).some((problem) => problem.includes('original stack')))
})
test('S05 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('S05 vitest 输出解析', () => {
  assert.deepEqual(parseVitestOutput('Tests  15 passed (15)'), { passed: 15, total: 15, failed: 0 })
  assert.deepEqual(parseVitestOutput('Tests  2 failed | 13 passed (15)'), { passed: 13, failed: 2, total: 15 })
  assert.equal(parseVitestOutput('no tests').failed, 1)
})
test('S05 渲染包含隔离与 15 行', () => {
  const text = renderEvidence(
    { vitest: { passed: 15, failed: 0, total: 15 }, typecheckExit: 0 },
    { captures: 2, stopPropagation: 1, hostWraps: true }
  )
  assert.ok(text.includes('isolation: captures=2 stop_propagation=1 page_host_wraps=true'))
  assert.ok(text.includes('guards=25'))
  assert.ok(text.includes('vitest passed=15 failed=0 total=15'))
  assert.equal((text.match(/m10-s05 /g) ?? []).length, 15)
})
test('S05 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 15)
  assert.ok(EVIDENCE_ROWS[0].includes('healthy'))
  assert.ok(EVIDENCE_ROWS[14].includes('page host wraps'))
})
test('S05 空源码不产生假清单', () => {
  assert.deepEqual(parseBoundaryInventory('', '', ''), {
    tests: 0,
    captures: 0,
    stopPropagation: 0,
    hostWraps: false,
    stackSurface: false
  })
})
test('S05 页面宿主必须使用边界并带槽位', () => {
  assert.equal(parseBoundaryInventory('', '<ExtensionErrorBoundary>', '').hostWraps, false)
  assert.equal(parseBoundaryInventory('', 'slot-id="extension.page.main"', '').hostWraps, false)
})
test('S05 堆栈表面只认 failure.stack', () => {
  assert.equal(parseBoundaryInventory('failure?.stack', '', '').stackSurface, true)
  assert.equal(parseBoundaryInventory('error.message', '', '').stackSurface, false)
})
test('S05 传播拦截只认 return false', () => {
  assert.equal(parseBoundaryInventory('return false', '', '').stopPropagation, 1)
  assert.equal(parseBoundaryInventory('return true', '', '').stopPropagation, 0)
})
test('S05 渲染失败仍输出证据', () => {
  const text = renderEvidence({ vitest: { passed: 13, failed: 2, total: 15 }, typecheckExit: 1 }, { captures: 2, stopPropagation: 1, hostWraps: true })
  assert.ok(text.includes('vitest passed=13 failed=2 total=15'))
  assert.ok(text.includes('typecheck exit=1'))
})
test('S05 空清单被拦下', () => {
  assert.equal(validateInventory(parseBoundaryInventory('', '', '')).length, 5)
})
