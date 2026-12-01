import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_DISPOSAL,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseDisposal,
  parseFlutterOutput,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m11-s04-disposal.mjs'

const SOURCE = 'widget subscription timer cache if (action == null) return; Map<String, int> leakReport() _resources.remove(pageId)'

test('S04 退出码独占', () => assert.equal(EXIT_DISPOSAL, 126))
test('S04 用例数固定', () => assert.equal(EXPECTED_TESTS, 11))
test('S04 清单解析', () => {
  assert.deepEqual(parseDisposal(SOURCE), { kinds: 4, idempotent: true, leakReport: true, removesPage: true })
})
test('S04 清单缺失即报', () => {
  const inventory = { kinds: 4, idempotent: true, leakReport: true, removesPage: true }
  assert.deepEqual(validateInventory(inventory), [])
  assert.ok(validateInventory({ ...inventory, kinds: 3 }).some((problem) => problem.includes('kinds=3')))
  assert.ok(validateInventory({ ...inventory, idempotent: false }).some((problem) => problem.includes('idempotent')))
  assert.ok(validateInventory({ ...inventory, leakReport: false }).some((problem) => problem.includes('leak report')))
})
test('S04 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S04 Flutter 输出解析', () => {
  assert.deepEqual(parseFlutterOutput('00:01 +11: All tests passed!'), { passed: 11, failed: 0 })
  assert.deepEqual(parseFlutterOutput('00:01 +9 -2: Some tests failed.'), { passed: 9, failed: 2 })
})
test('S04 渲染包含隔离与 11 行', () => {
  const text = renderEvidence({ tests: { passed: 11, failed: 0 }, analyzeExit: 0 }, { kinds: 4, idempotent: true, leakReport: true })
  assert.ok(text.includes('isolation: kinds=4 idempotent=true leak_report=true'))
  assert.ok(text.includes('guards=19'))
  assert.ok(text.includes('flutter passed=11 failed=0'))
  assert.equal((text.match(/m11-s04 /g) ?? []).length, 11)
})
test('S04 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 11)
  assert.ok(EVIDENCE_ROWS[0].includes('releases all'))
  assert.ok(EVIDENCE_ROWS[10].includes('does not block'))
})
