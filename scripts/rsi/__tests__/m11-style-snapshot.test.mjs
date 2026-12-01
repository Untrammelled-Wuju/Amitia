import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_STYLE_SNAPSHOT,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseFlutterOutput,
  parsePreview,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m11-s03-style-snapshot.mjs'

const SOURCE = `const Set<String> kMutableStyleBuckets = <String>{
  'palette','typography','layout','icons','components','componentVariants',
};
historyLimit _history.removeAt(0)`

test('S03 退出码独占', () => assert.equal(EXIT_STYLE_SNAPSHOT, 125))
test('S03 用例数固定', () => assert.equal(EXPECTED_TESTS, 13))
test('S03 清单解析', () => {
  assert.deepEqual(parsePreview(SOURCE), { buckets: 6, historyLimit: true, noGlobalState: true })
})
test('S03 清单缺失即报', () => {
  const inventory = { buckets: 6, historyLimit: true, noGlobalState: true }
  assert.deepEqual(validateInventory(inventory), [])
  assert.ok(validateInventory({ ...inventory, buckets: 5 }).some((problem) => problem.includes('buckets=5')))
  assert.ok(validateInventory({ ...inventory, historyLimit: false }).some((problem) => problem.includes('history')))
  assert.ok(validateInventory({ ...inventory, noGlobalState: false }).some((problem) => problem.includes('global state')))
})
test('S03 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S03 Flutter 输出解析', () => {
  assert.deepEqual(parseFlutterOutput('00:01 +13: All tests passed!'), { passed: 13, failed: 0 })
  assert.deepEqual(parseFlutterOutput('00:01 +11 -2: Some tests failed.'), { passed: 11, failed: 2 })
})
test('S03 渲染包含隔离与 15 行', () => {
  const text = renderEvidence({ tests: { passed: 13, failed: 0 }, analyzeExit: 0 }, { buckets: 6, historyLimit: true })
  assert.ok(text.includes('isolation: buckets=6 history_limit=true global_state=false'))
  assert.ok(text.includes('guards=23'))
  assert.ok(text.includes('flutter passed=13 failed=0'))
  assert.equal((text.match(/m11-s03 /g) ?? []).length, 15)
})
test('S03 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 15)
  assert.ok(EVIDENCE_ROWS[5].includes('stale revision'))
  assert.ok(EVIDENCE_ROWS[14].includes('undo one shot'))
})
