import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_FLUTTER_BOUNDARY,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseFlutterOutput,
  parsePolicy,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m11-s01-flutter-boundary.mjs'

const SOURCE = `const Set<String> kSupportedLayouts = <String>{
  'inline','stack','row','grid','tabs','panel','drawer','modal','hidden',
};
const Set<String> kDynamicPageFields = <String>{
  'slotId','kind','layout','fallbackPolicy','supportedKinds','scope','contractVersion','parentSlotId','ownerExtension',
};
const message = 'Dart source patch is required';
bool get runtimeMutable => false;`

test('S01 退出码独占', () => assert.equal(EXIT_FLUTTER_BOUNDARY, 123))
test('S01 用例数固定', () => assert.equal(EXPECTED_TESTS, 13))
test('S01 清单解析', () => {
  assert.deepEqual(parsePolicy(SOURCE), { layouts: 9, fields: 9, patchMessage: true, runtimeImmutable: true })
})
test('S01 清单缺失即报', () => {
  const inventory = { layouts: 9, fields: 9, patchMessage: true, runtimeImmutable: true }
  assert.deepEqual(validateInventory(inventory), [])
  assert.ok(validateInventory({ ...inventory, layouts: 8 }).some((problem) => problem.includes('layouts=8')))
  assert.ok(validateInventory({ ...inventory, fields: 8 }).some((problem) => problem.includes('fields=8')))
  assert.ok(validateInventory({ ...inventory, patchMessage: false }).some((problem) => problem.includes('source patch')))
  assert.ok(validateInventory({ ...inventory, runtimeImmutable: false }).some((problem) => problem.includes('runtime immutable')))
})
test('S01 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S01 Flutter 输出解析成功', () => {
  assert.deepEqual(parseFlutterOutput('00:01 +13: All tests passed!'), { passed: 13, failed: 0 })
})
test('S01 Flutter 输出解析失败', () => {
  assert.deepEqual(parseFlutterOutput('00:01 +10 -2: Some tests failed.'), { passed: 10, failed: 2 })
  assert.equal(parseFlutterOutput('no output').failed, 1)
})
test('S01 渲染包含隔离与 13 行', () => {
  const text = renderEvidence(
    { tests: { passed: 13, failed: 0 }, analyzeExit: 0 },
    { layouts: 9, fields: 9 }
  )
  assert.ok(text.includes('isolation: layouts=9 fields=9 runtime_mutable_for_unsupported=false'))
  assert.ok(text.includes('guards=21'))
  assert.ok(text.includes('flutter passed=13 failed=0'))
  assert.ok(text.includes('analyze exit=0'))
  assert.equal((text.match(/m11-s01 /g) ?? []).length, 13)
})
test('S01 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 13)
  assert.ok(EVIDENCE_ROWS[4].includes('requires patch'))
  assert.ok(EVIDENCE_ROWS[12].includes('error text'))
})
