import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_BENCH,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseVitestOutput,
  renderEvidence,
  validateBench,
  validateSource
} from '../m10-s07-bench.mjs'

function good() {
  return {
    schemaVersion: 1,
    environment: 'node-simulated',
    catalog: [0, 100, 1000, 2000].map((count) => ({ count, planned: count / 2, imported: 0, planMs: 1, sliceMs: 0.001, windowItems: count === 0 ? 0 : 20, heapDeltaBytes: 1000 })),
    navigation: [0, 100, 1000, 2000].map((count) => ({ count, buildMs: 1, lookups: 10, totalMs: 0.01, averageUs: 1, hits: 10 })),
    fanout: { pages: 50, listenersPerPage: 20, deliveries: 20, expectedDeliveries: 20, totalMs: 1 },
    longTask: { totalMs: 1, longTasks: 0, thresholdMs: 50 },
    slo: { noImports: true, slice: true, navigation: true, fanout: true, longTaskFree: true },
    realPlugins: { observed: 4, required: [1, 3, 5, 10], blocked: [5, 10] },
    browserEvidence: { profile: 'blocked', screenshot: 'blocked', reason: 'no-chrome-runner' }
  }
}

test('S07 退出码独占', () => assert.equal(EXIT_BENCH, 117))
test('S07 用例数固定', () => assert.equal(EXPECTED_TESTS, 17))
test('S07 合规报告无问题', () => assert.deepEqual(validateBench(good()), []))
test('S07 缺失报告被拦下', () => {
  assert.ok(validateBench(null).some((problem) => problem.includes('missing')))
  assert.ok(validateBench({ schemaVersion: 2 }).some((problem) => problem.includes('missing')))
})
test('S07 规模不符被拦下', () => {
  const report = good()
  report.catalog = report.catalog.slice(0, 3)
  assert.ok(validateBench(report).some((problem) => problem.includes('counts=')))
})
test('S07 窗口不是 20 被拦下', () => {
  const report = good()
  report.catalog[1].windowItems = 100
  assert.ok(validateBench(report).some((problem) => problem.includes('window is not fixed at 20')))
})
test('S07 计划阶段发生 import 被拦下', () => {
  const report = good()
  report.catalog[3].imported = 1000
  assert.ok(validateBench(report).some((problem) => problem.includes('imports')))
})
test('S07 导航超 SLO 被拦下', () => {
  const report = good()
  report.navigation[3].averageUs = 500
  assert.ok(validateBench(report).some((problem) => problem.includes('navigation average')))
})
test('S07 扇出错误被拦下', () => {
  const report = good()
  report.fanout.deliveries = 1000
  assert.ok(validateBench(report).some((problem) => problem.includes('fanout')))
})
test('S07 Long Task 与 SLO 标记被拦下', () => {
  const report = good()
  report.longTask.longTasks = 1
  report.slo.navigation = false
  const problems = validateBench(report)
  assert.ok(problems.some((problem) => problem.includes('long task')))
  assert.ok(problems.some((problem) => problem.includes('slo.navigation')))
})
test('S07 浏览器证据必须是显式阻塞', () => {
  const report = good()
  report.browserEvidence = { profile: 'saved', screenshot: 'saved', reason: '' }
  assert.ok(validateBench(report).some((problem) => problem.includes('browser profile')))
})
test('S07 真实插件阻塞清单被固定', () => {
  const report = good()
  report.realPlugins.blocked = [10]
  assert.ok(validateBench(report).some((problem) => problem.includes('real plugin blocked')))
})
test('S07 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('S07 渲染包含隔离与 15 行', () => {
  const text = renderEvidence({ vitest: { passed: 17, failed: 0, total: 17 }, typecheckExit: 0 }, good())
  assert.ok(text.includes('isolation: environment=node-simulated'))
  assert.ok(text.includes('guards=25'))
  assert.ok(text.includes('vitest passed=17 failed=0 total=17'))
  assert.equal((text.match(/m10-s07 /g) ?? []).length, 15)
})
test('S07 vitest 输出解析', () => {
  assert.deepEqual(parseVitestOutput('Tests  17 passed (17)'), { passed: 17, total: 17, failed: 0 })
  assert.deepEqual(parseVitestOutput('Tests  2 failed | 15 passed (17)'), { passed: 15, failed: 2, total: 17 })
})
