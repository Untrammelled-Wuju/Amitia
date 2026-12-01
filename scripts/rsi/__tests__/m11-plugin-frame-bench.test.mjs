import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS, EXIT_PLUGIN_BENCH, EXPECTED_TESTS, SOURCE_GUARDS,
  parseBench, parseFlutterOutput, renderEvidence, validateInventory, validateSource
} from '../m11-s10-plugin-frame-bench.mjs'

const SOURCE = 'PluginFrameCost PluginDropFrameRow PluginFrameBenchResult MobilePluginFrameBench realPluginsAvailable firstDropAt <int>[1, 3, 5, 10] 60 90 120 synthetic math.max'
const INVENTORY = { counts: true, budgets: 3, blocked: true, firstDrop: true, synthetic: true, repeatable: true }

test('S10 退出码独占', () => assert.equal(EXIT_PLUGIN_BENCH, 132))
test('S10 用例数固定', () => assert.equal(EXPECTED_TESTS, 12))
test('S10 清单解析', () => assert.deepEqual(parseBench(SOURCE), INVENTORY))
test('S10 清单缺失即报', () => {
  assert.deepEqual(validateInventory(INVENTORY), [])
  assert.ok(validateInventory({ ...INVENTORY, counts: false }).some((p) => p.includes('counts')))
  assert.ok(validateInventory({ ...INVENTORY, budgets: 2 }).some((p) => p.includes('budgets')))
  assert.ok(validateInventory({ ...INVENTORY, blocked: false }).some((p) => p.includes('availability')))
})
test('S10 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 6)
})
test('S10 Flutter 输出解析', () => {
  assert.deepEqual(parseFlutterOutput('00:01 +12: All tests passed!'), { passed: 12, failed: 0 })
  assert.deepEqual(parseFlutterOutput('00:01 +11 -1: Some tests failed.'), { passed: 11, failed: 1 })
})
test('S10 渲染包含 12 行与阻塞', () => {
  const text = renderEvidence({ tests: { passed: 12, failed: 0 }, analyzeExit: 0 }, INVENTORY)
  assert.ok(text.includes('guards=18'))
  assert.ok(text.includes('real plugins attached=0 blocked=true'))
  assert.equal((text.match(/m11-s10 /g) ?? []).length, 12)
})
test('S10 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 12)
  assert.ok(EVIDENCE_ROWS[0].includes('1 3 5 10'))
  assert.ok(EVIDENCE_ROWS[11].includes('first drop'))
})
