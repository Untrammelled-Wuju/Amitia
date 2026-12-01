import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_RUNTIME,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseVitestOutput,
  renderEvidence,
  validateSource
} from '../m10-s12-runtime.mjs'

test('S12 退出码独占', () => assert.equal(EXIT_RUNTIME, 122))
test('S12 用例数固定', () => assert.equal(EXPECTED_TESTS, 10))
test('S12 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 7)
})
test('S12 渲染包含隔离与 10 行', () => {
  const text = renderEvidence({ vitest: { passed: 10, failed: 0, total: 10 }, typecheckExit: 0 })
  assert.ok(text.includes('isolation: electron_host=alive web_host=alive nodeIntegration=false sandbox=true'))
  assert.ok(text.includes('guards=17'))
  assert.ok(text.includes('vitest passed=10 failed=0 total=10'))
  assert.equal((text.match(/m10-s12 /g) ?? []).length, 10)
  assert.equal(EVIDENCE_ROWS.length, 10)
})
test('S12 vitest 输出解析', () => {
  assert.deepEqual(parseVitestOutput('Tests  10 passed (10)'), { passed: 10, total: 10, failed: 0 })
  assert.deepEqual(parseVitestOutput('Tests  2 failed | 8 passed (10)'), { passed: 8, failed: 2, total: 10 })
  assert.equal(parseVitestOutput('no tests').failed, 1)
})
test('S12 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('electron ua'))
  assert.ok(EVIDENCE_ROWS[6].includes('keeps electron host'))
})
test('S12 渲染失败仍输出证据', () => {
  const text = renderEvidence({ vitest: { passed: 8, failed: 2, total: 10 }, typecheckExit: 1 })
  assert.ok(text.includes('vitest passed=8 failed=2 total=10'))
  assert.ok(text.includes('typecheck exit=1'))
})
test('S12 守护符号不得缺失', () => {
  const body = SOURCE_GUARDS.join(' ')
  assert.ok(body.includes('nodeIntegration'))
  assert.ok(body.includes('containPluginFailure'))
})
