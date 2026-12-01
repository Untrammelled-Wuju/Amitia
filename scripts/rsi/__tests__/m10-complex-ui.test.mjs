import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_COMPLEX,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseVitestOutput,
  renderEvidence,
  validateArtifact,
  validateSource
} from '../m10-s11-complex-ui.mjs'

function good() {
  return {
    schemaVersion: 1,
    environment: 'synthetic-fixture',
    baseline: { samples: 2, p95: 100 },
    candidates: [{ pluginCount: 1, p95: 110 }, { pluginCount: 3, p95: 130 }],
    realPlugins: { observed: 4, measured: [1, 3], blocked: [5, 10] }
  }
}

test('S11 退出码独占', () => assert.equal(EXIT_COMPLEX, 121))
test('S11 用例数固定', () => assert.equal(EXPECTED_TESTS, 10))
test('S11 合规工件无问题', () => assert.deepEqual(validateArtifact(good()), []))
test('S11 缺失工件被拦下', () => {
  assert.ok(validateArtifact(null).some((problem) => problem.includes('missing')))
  assert.ok(validateArtifact({ schemaVersion: 2 }).some((problem) => problem.includes('missing')))
})
test('S11 环境与基线被校验', () => {
  const report = good()
  report.environment = 'browser'
  report.baseline.samples = 0
  const problems = validateArtifact(report)
  assert.ok(problems.some((problem) => problem.includes('environment=browser')))
  assert.ok(problems.some((problem) => problem.includes('baseline samples')))
})
test('S11 真实插件缺口被固定', () => {
  const report = good()
  report.realPlugins.blocked = [10]
  assert.ok(validateArtifact(report).some((problem) => problem.includes('blocked=')))
})
test('S11 候选项数量被校验', () => {
  const report = good()
  report.candidates = report.candidates.slice(0, 1)
  assert.ok(validateArtifact(report).some((problem) => problem.includes('candidate tiers')))
})
test('S11 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S11 渲染包含隔离与 10 行', () => {
  const text = renderEvidence({ vitest: { passed: 10, failed: 0, total: 10 }, typecheckExit: 0 }, good())
  assert.ok(text.includes('isolation: baseline_p95=100 measured=1,3 blocked=5,10'))
  assert.ok(text.includes('guards=18'))
  assert.ok(text.includes('vitest passed=10 failed=0 total=10'))
  assert.equal((text.match(/m10-s11 /g) ?? []).length, 10)
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.deepEqual(parseVitestOutput('Tests  10 passed (10)'), { passed: 10, total: 10, failed: 0 })
})
