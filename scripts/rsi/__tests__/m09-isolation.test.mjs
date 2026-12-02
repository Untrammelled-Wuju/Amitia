import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BUILD_TAG,
  CASES,
  EVIDENCE_ROWS,
  EXIT_ISOLATION,
  EXPECTED_PASSED,
  GUARD_FILE,
  GUARD_TEST_FILE,
  PACKAGE_PATH,
  RUN_PATTERN,
  SOURCE_GUARDS,
  parseGoListFiles,
  parseGoTestOutput,
  parseRows,
  renderEvidence,
  validateCaseNames,
  validateEvidence,
  validateGuardDefaults,
  validateIsolation,
  validateSource
} from '../m09-s07-isolation.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 3, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['runtime.go', 'pipeline.go', GUARD_FILE].sort(),
    taggedFiles: ['runtime.go', 'pipeline.go', GUARD_FILE].sort(),
    defaultTests: ['runtime_test.go', GUARD_TEST_FILE].sort(),
    taggedTests: ['runtime_test.go', GUARD_TEST_FILE].sort()
  }
}

test('S07 退出码独占', () => assert.equal(EXIT_ISOLATION, 106))
test('S07 前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestIsolation')
  assert.equal(BUILD_TAG, 'rsi_isolation')
  for (const name of CASES) assert.ok(name.startsWith(RUN_PATTERN))
})
test('S07 证据达标无问题', () => {
  assert.deepEqual(validateEvidence(rowSet()), [])
  assert.deepEqual(validateIsolation(isolation()), [])
})
test('S07 证据缺失或重复被拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), rows: EVIDENCE_ROWS.slice(0, 12) }).some((p) => p.includes('evidence rows')))
  assert.ok(validateEvidence({ ...rowSet(), rows: [...EVIDENCE_ROWS, EVIDENCE_ROWS[0]] }).some((p) => p.includes('exactly once')))
})
test('S07 race/退出/数量不符时拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), race: false }).some((p) => p.includes('-race')))
  assert.ok(validateEvidence({ ...rowSet(), exitCode: 1 }).some((p) => p.includes('exit=1')))
  assert.ok(validateEvidence({ ...rowSet(), passed: 2 }).some((p) => p.includes('passed=')))
})
test('S07 关闭态：隔离守卫不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['base.go'] })
  assert.ok(leaked.some((p) => p.includes(`default build missing ${GUARD_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['runtime.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${GUARD_FILE}`)))
})
test('S07 五类结果与阈值可见', () => assert.deepEqual(validateGuardDefaults(process.cwd()), []))
test('S07 源码守卫缺一即报', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S07 三个用例名逐个出现', () => {
  const body = CASES.map((name) => `func ${name}(t *testing.T) {`).join('\n')
  assert.deepEqual(validateCaseNames(body), [])
  assert.equal(validateCaseNames('package interaction').length, CASES.length)
})
test('S07 行解析只认 m09-s07 前缀', () => {
  const log = ['m09-s07 denied outcome=denied', 'm09-s07-detail noise', 'm09-s07 offline outcome=deferred'].join('\n')
  assert.deepEqual(parseRows(log), ['denied outcome=denied', 'offline outcome=deferred'])
})
test('S07 计数只认 PASS/FAIL', () => {
  assert.deepEqual(parseGoTestOutput('--- PASS: A\n--- FAIL: C\n'), { passed: 1, failed: 1 })
})
test('S07 go list 解析', () => {
  assert.deepEqual(parseGoListFiles('[b.go a.go]'), ['a.go', 'b.go'])
  assert.deepEqual(parseGoListFiles(''), [])
})
test('S07 渲染包含隔离与 13 行', () => {
  const text = renderEvidence({ ...rowSet(), ...isolation() })
  assert.ok(text.includes('isolation: default_files=3 tagged_files=3 default_tests=2 tagged_tests=2'))
  assert.ok(text.includes('guards=13'))
  assert.ok(text.includes('passed=3 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 13)
})
test('S07 期望通过数与包路径固定', () => {
  assert.equal(EXPECTED_PASSED, 3)
  assert.equal(PACKAGE_PATH, './internal/interaction')
})
