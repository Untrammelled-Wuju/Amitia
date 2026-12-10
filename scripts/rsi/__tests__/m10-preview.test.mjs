import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_PREVIEW,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parsePreviewInventory,
  parseVitestOutput,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m10-s03-preview.mjs'

test('S03 退出码独占', () => assert.equal(EXIT_PREVIEW, 113))
test('S03 用例数固定', () => assert.equal(EXPECTED_TESTS, 16))
test('S03 清单解析', () => {
  const source = [
    'type Code = "revision_required" | "revision_conflict" | "invalid_field" | "unsafe_style" | "empty_command" | "unsupported_action";',
    'if (action === "apply" || action === "reset" || action === "inspect" || action === "undo") return action;'
  ].join('\n')
  const tests = 'it("a", () => {}); it("b", () => {}); expect(document.head).toBe(x); expect(document.body).toBe(y);'
  assert.deepEqual(parsePreviewInventory(source, tests), {
    errorCodes: 6,
    actions: 4,
    previewTests: 2,
    domAssertions: 2
  })
})
test('S03 清单缺失即报', () => {
  const inventory = { errorCodes: 6, actions: 4, previewTests: 16, domAssertions: 3 }
  assert.deepEqual(validateInventory(inventory), [])
  assert.ok(validateInventory({ ...inventory, errorCodes: 5 }).some((problem) => problem.includes('errorCodes=5')))
  assert.ok(validateInventory({ ...inventory, actions: 3 }).some((problem) => problem.includes('actions=3')))
  assert.ok(validateInventory({ ...inventory, previewTests: 15 }).some((problem) => problem.includes('previewTests=15')))
  assert.ok(validateInventory({ ...inventory, domAssertions: 1 }).some((problem) => problem.includes('domAssertions=1')))
})
test('S03 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('S03 vitest 输出解析', () => {
  assert.deepEqual(parseVitestOutput('Tests  18 passed (18)'), { passed: 18, total: 18, failed: 0 })
  assert.deepEqual(parseVitestOutput('Tests  5 failed | 13 passed (18)'), { passed: 13, failed: 5, total: 18 })
  assert.equal(parseVitestOutput('no tests').failed, 1)
})
test('S03 渲染包含隔离与 15 行', () => {
  const text = renderEvidence(
    { vitest: { passed: 18, failed: 0, total: 18 }, typecheckExit: 0 },
    { errorCodes: 6, actions: 4, domAssertions: 5 }
  )
  assert.ok(text.includes('isolation: error_codes=6 actions=4 dom_assertions=5'))
  assert.ok(text.includes('guards=25'))
  assert.ok(text.includes('vitest passed=18 failed=0 total=18'))
  assert.equal((text.match(/m10-s03 /g) ?? []).length, 15)
})
test('S03 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 15)
  assert.ok(EVIDENCE_ROWS[0].includes('applied=false'))
  assert.ok(EVIDENCE_ROWS[5].includes('expected=2 actual=3'))
})
test('S03 无源码不产生假清单', () => {
  assert.deepEqual(parsePreviewInventory('', ''), { errorCodes: 0, actions: 0, previewTests: 0, domAssertions: 0 })
})
test('S03 错误码去重计数', () => {
  const source = '"revision_conflict" "revision_conflict" "empty_command"'
  assert.equal(parsePreviewInventory(source, '').errorCodes, 2)
})
test('S03 动作只认四个分支', () => {
  const source = 'action === "apply" action === "reset" action === "inspect" action === "undo" action === "apply"'
  assert.equal(parsePreviewInventory(source, '').actions, 5)
})
test('S03 渲染失败仍输出证据', () => {
  const text = renderEvidence({ vitest: { passed: 13, failed: 5, total: 18 }, typecheckExit: 1 }, { errorCodes: 6, actions: 4, domAssertions: 5 })
  assert.ok(text.includes('vitest passed=13 failed=5 total=18'))
  assert.ok(text.includes('typecheck exit=1'))
})
test('S03 空清单被拦下', () => {
  assert.equal(validateInventory(parsePreviewInventory('', '')).length, 4)
})
test('S03 DOM 断言阈值', () => {
  assert.deepEqual(validateInventory({ errorCodes: 6, actions: 4, previewTests: 16, domAssertions: 2 }), [])
})
