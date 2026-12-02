import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  ALL_TAGS,
  EXIT_BUNDLE,
  PACKAGE_INDEX,
  STEPS,
  computeBundleDigest,
  parseSummary,
  validateClosedState,
  validateStepResults
} from '../m09-s08-bundle.mjs'

function results() {
  return STEPS.map((step) => ({ id: step.id, exit: 0, logSha: `sha-${step.id}`, summary: { passed: 1, failed: 0, exit: 0 } }))
}

function closed() {
  const state = {}
  for (const entry of PACKAGE_INDEX) {
    state[entry.packagePath] = {
      defaultFiles: ['base.go', ...entry.taggedFiles].sort(),
      taggedFiles: ['base.go', ...entry.taggedFiles].sort(),
      defaultBuildExit: 0
    }
  }
  return state
}

test('S08 退出码独占', () => assert.equal(EXIT_BUNDLE, 107))
test('S08 七个步骤全覆盖', () => {
  assert.deepEqual(STEPS.map((step) => step.id), ['S01', 'S02', 'S03', 'S04', 'S05', 'S06', 'S07'])
  assert.equal(STEPS.length, 7)
})
test('S08 完整结果无问题', () => assert.deepEqual(validateStepResults(results()), []))
test('S08 缺步骤被拦下', () => {
  const partial = results().filter((entry) => entry.id !== 'S04')
  assert.ok(validateStepResults(partial).some((p) => p.includes('missing step S04')))
})
test('S08 门禁非零退出被拦下', () => {
  const broken = results()
  broken[2].exit = 102
  assert.ok(validateStepResults(broken).some((p) => p.includes('step S03 gate exit=102')))
})
test('S08 日志缺摘要被拦下', () => {
  const broken = results()
  broken[4].summary = null
  assert.ok(validateStepResults(broken).some((p) => p.includes('no summary')))
})
test('S08 失败用例被拦下', () => {
  const broken = results()
  broken[0].summary.failed = 1
  assert.ok(validateStepResults(broken).some((p) => p.includes('failed=1')))
})
test('S08 零通过被拦下', () => {
  const broken = results()
  broken[0].summary.passed = 0
  assert.ok(validateStepResults(broken).some((p) => p.includes('passed=0')))
})
test('S08 关闭态达标无问题', () => assert.deepEqual(validateClosedState(PACKAGE_INDEX, closed()), []))
test('S08 默认构建必须包含全部包文件', () => {
  const state = closed()
  state[PACKAGE_INDEX[0].packagePath].defaultFiles = ['base.go']
  assert.ok(validateClosedState(PACKAGE_INDEX, state).some((p) => p.includes('default build missing')))
})
test('S08 带标签构建缺失被拦下', () => {
  const state = closed()
  state[PACKAGE_INDEX[1].packagePath].taggedFiles = []
  assert.ok(validateClosedState(PACKAGE_INDEX, state).some((p) => p.includes('tagged build missing')))
})
test('S08 默认构建失败被拦下', () => {
  const state = closed()
  state[PACKAGE_INDEX[2].packagePath].defaultBuildExit = 1
  assert.ok(validateClosedState(PACKAGE_INDEX, state).some((p) => p.includes('default build failed')))
})
test('S08 摘要解析只认 passed/failed/exit', () => {
  assert.deepEqual(parseSummary('passed=12 failed=0 exit=0 race=true'), { passed: 12, failed: 0, exit: 0 })
  assert.equal(parseSummary('no summary'), null)
})
test('S08 打包摘要确定且随日志变化', () => {
  const first = computeBundleDigest(results(), closed())
  const second = computeBundleDigest(results(), closed())
  assert.equal(first, second)
  const changed = results()
  changed[0].logSha = 'different'
  assert.notEqual(first, computeBundleDigest(changed, closed()))
  assert.ok(ALL_TAGS.includes('rsi_isolation'))
})
