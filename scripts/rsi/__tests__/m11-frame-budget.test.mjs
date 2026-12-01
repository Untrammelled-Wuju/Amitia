import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_FRAME_BUDGET,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseBudget,
  parseFlutterOutput,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m11-s07-frame-budget.mjs'

const SOURCE = [
  'FrameBudgetRecorder FrameBudgetSummary FrameSample supportedRefreshRates',
  'MobilePluginListBudget PluginListPlan overBudgetRatio percentileMs',
  '60 90 120 144',
  '(percentile * ordered.length).ceil()',
  '_samples.removeAt(0)',
  'defaultWindow = 20',
  'defaultOverscan = 2',
  'Stopwatch withinBudget'
].join(' ')

const INVENTORY = { refresh: 4, nearestRank: 'true', ring: true, window: true, overscan: true, measured: true, ceiling: true }

test('S07 退出码独占', () => assert.equal(EXIT_FRAME_BUDGET, 129))
test('S07 用例数固定', () => assert.equal(EXPECTED_TESTS, 14))
test('S07 清单解析', () => assert.deepEqual(parseBudget(SOURCE), INVENTORY))
test('S07 清单缺失即报', () => {
  assert.deepEqual(validateInventory(INVENTORY), [])
  assert.ok(validateInventory({ ...INVENTORY, refresh: 3 }).some((problem) => problem.includes('refresh rates=3')))
  assert.ok(validateInventory({ ...INVENTORY, nearestRank: 'false' }).some((problem) => problem.includes('nearest rank')))
  assert.ok(validateInventory({ ...INVENTORY, ring: false }).some((problem) => problem.includes('unbounded')))
  assert.ok(validateInventory({ ...INVENTORY, window: false }).some((problem) => problem.includes('window')))
  assert.ok(validateInventory({ ...INVENTORY, overscan: false }).some((problem) => problem.includes('overscan')))
  assert.ok(validateInventory({ ...INVENTORY, measured: false }).some((problem) => problem.includes('not measured')))
})
test('S07 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S07 Flutter 输出解析', () => {
  assert.deepEqual(parseFlutterOutput('00:01 +14: All tests passed!'), { passed: 14, failed: 0 })
  assert.deepEqual(parseFlutterOutput('00:01 +13 -1: Some tests failed.'), { passed: 13, failed: 1 })
})
test('S07 渲染包含隔离、设备探测与 14 行', () => {
  const text = renderEvidence(
    { tests: { passed: 14, failed: 0 }, analyzeExit: 0 },
    INVENTORY,
    { detail: 'android=0 emulator=0 adb=0', flutterExit: 0, adbExit: 0, blocked: true }
  )
  assert.ok(text.includes('isolation: refresh_rates=4 nearest_rank=true ring=true window=true'))
  assert.ok(text.includes('guards=22'))
  assert.ok(text.includes('real_device_blocked=true'))
  assert.equal((text.match(/m11-s07 /g) ?? []).length, 14)
})
test('S07 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 14)
  assert.ok(EVIDENCE_ROWS[0].includes('empty summary'))
  assert.ok(EVIDENCE_ROWS[13].includes('clamped'))
})
