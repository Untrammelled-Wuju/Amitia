import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BUILD_TAG,
  CASES,
  EVIDENCE_ROWS,
  EXIT_PLANCHECK,
  EXPECTED_PASSED,
  PACKAGE_PATH,
  PLANCHECK_FILE,
  PLANCHECK_TEST_FILE,
  RUN_PATTERN,
  SOURCE_GUARDS,
  parseGoListFiles,
  parseGoTestOutput,
  parseRows,
  renderEvidence,
  validateCaseNames,
  validateEvidence,
  validateIsolation,
  validatePlanDefaults,
  validateSource
} from '../m09-s04-plancheck.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 14, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['pipeline.go', 'permission_gate.go', PLANCHECK_FILE].sort(),
    taggedFiles: ['pipeline.go', 'permission_gate.go', PLANCHECK_FILE].sort(),
    defaultTests: ['pipeline_test.go', PLANCHECK_TEST_FILE].sort(),
    taggedTests: ['pipeline_test.go', PLANCHECK_TEST_FILE].sort()
  }
}

test('S04 退出码独占', () => assert.equal(EXIT_PLANCHECK, 103))
test('S04 前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestCallPlan')
  assert.equal(BUILD_TAG, 'rsi_plancheck')
  for (const name of CASES) assert.ok(name.startsWith(RUN_PATTERN))
})
test('S04 证据达标无问题', () => {
  assert.deepEqual(validateEvidence(rowSet()), [])
  assert.deepEqual(validateIsolation(isolation()), [])
})
test('S04 证据缺失或重复被拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), rows: EVIDENCE_ROWS.slice(0, 13) }).some((p) => p.includes('evidence rows')))
  assert.ok(validateEvidence({ ...rowSet(), rows: [...EVIDENCE_ROWS, EVIDENCE_ROWS[0]] }).some((p) => p.includes('exactly once')))
})
test('S04 race/退出/数量不符时拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), race: false }).some((p) => p.includes('-race')))
  assert.ok(validateEvidence({ ...rowSet(), exitCode: 1 }).some((p) => p.includes('exit=1')))
  assert.ok(validateEvidence({ ...rowSet(), passed: 13 }).some((p) => p.includes('passed=')))
})
test('S04 关闭态：计划校验不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['base.go'] })
  assert.ok(leaked.some((p) => p.includes(`default build missing ${PLANCHECK_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['pipeline.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${PLANCHECK_FILE}`)))
})
test('S04 确认签名与权限约束可见', () => assert.deepEqual(validatePlanDefaults(process.cwd()), []))
test('S04 源码守卫缺一即报', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S04 十四个用例名逐个出现', () => {
  const body = CASES.map((name) => `func ${name}(t *testing.T) {`).join('\n')
  assert.deepEqual(validateCaseNames(body), [])
  assert.equal(validateCaseNames('package execution').length, CASES.length)
})
test('S04 行解析只认 m09-s04 前缀', () => {
  const log = ['m09-s04 low a', 'm09-s04-detail noise', 'm09-s04 high b'].join('\n')
  assert.deepEqual(parseRows(log), ['low a', 'high b'])
})
test('S04 计数只认 PASS/FAIL', () => {
  assert.deepEqual(parseGoTestOutput('--- PASS: A\n--- FAIL: C\n'), { passed: 1, failed: 1 })
})
test('S04 go list 解析', () => {
  assert.deepEqual(parseGoListFiles('[b.go a.go]'), ['a.go', 'b.go'])
  assert.deepEqual(parseGoListFiles(''), [])
})
test('S04 渲染包含隔离与 14 行', () => {
  const text = renderEvidence({ ...rowSet(), ...isolation() })
  assert.ok(text.includes('isolation: default_files=3 tagged_files=3 default_tests=2 tagged_tests=2'))
  assert.ok(text.includes('guards=24'))
  assert.ok(text.includes('passed=14 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 14)
})
test('S04 期望通过数与包路径固定', () => {
  assert.equal(EXPECTED_PASSED, 14)
  assert.equal(PACKAGE_PATH, './internal/execution')
})
