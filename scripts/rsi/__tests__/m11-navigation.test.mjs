import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_NAVIGATION,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseAdapter,
  parseFlutterOutput,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m11-s02-navigation.mjs'

const SOURCE = `class MobileNavigationAdapter {}
class NavigationAdapterException {}
const kWebOnlyEntryTypes = {'web_module','mobile_web_runtime','external_web_ui'};
web_only_provider cross_scope duplicate_route _validRouteId targetSurface
if (routeId.contains('?')) {}
Map<String, PlatformDescriptor> _routes = {};`

test('S02 退出码独占', () => assert.equal(EXIT_NAVIGATION, 124))
test('S02 用例数固定', () => assert.equal(EXPECTED_TESTS, 13))
test('S02 清单解析', () => {
  assert.deepEqual(parseAdapter(SOURCE), { webOnly: 3, routeValidation: true, isolatedTable: true, noRouterImport: true })
})
test('S02 清单缺失即报', () => {
  const inventory = { webOnly: 3, routeValidation: true, isolatedTable: true, noRouterImport: true }
  assert.deepEqual(validateInventory(inventory), [])
  assert.ok(validateInventory({ ...inventory, webOnly: 2 }).some((problem) => problem.includes('webOnly=2')))
  assert.ok(validateInventory({ ...inventory, routeValidation: false }).some((problem) => problem.includes('route validation')))
  assert.ok(validateInventory({ ...inventory, isolatedTable: false }).some((problem) => problem.includes('isolated')))
  assert.ok(validateInventory({ ...inventory, noRouterImport: false }).some((problem) => problem.includes('real router')))
})
test('S02 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S02 Flutter 输出解析', () => {
  assert.deepEqual(parseFlutterOutput('00:01 +13: All tests passed!'), { passed: 13, failed: 0 })
  assert.deepEqual(parseFlutterOutput('00:01 +11 -2: Some tests failed.'), { passed: 11, failed: 2 })
  assert.equal(parseFlutterOutput('no output').failed, 1)
})
test('S02 渲染包含隔离与 13 行', () => {
  const text = renderEvidence({ tests: { passed: 13, failed: 0 }, analyzeExit: 0 }, { webOnly: 3, isolatedTable: true, noRouterImport: true })
  assert.ok(text.includes('isolation: web_only=3 isolated_table=true real_router_untouched=true'))
  assert.ok(text.includes('guards=21'))
  assert.ok(text.includes('flutter passed=13 failed=0'))
  assert.equal((text.match(/m11-s02 /g) ?? []).length, 13)
})
test('S02 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 13)
  assert.ok(EVIDENCE_ROWS[9].includes('web-only'))
  assert.ok(EVIDENCE_ROWS[12].includes('error keeps code'))
})
test('S02 真实路由不得被引用', () => {
  assert.equal(parseAdapter('import go_router;').noRouterImport, false)
  assert.equal(parseAdapter('Navigator.push(x)').noRouterImport, false)
})
