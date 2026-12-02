import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BUILD_TAG,
  CASES,
  EVIDENCE_ROWS,
  EXIT_WORKSPACE,
  EXPECTED_PASSED,
  GO_TEST_FLAGS,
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
  validateIsolation,
  validateSealedDefaults,
  validateSource
} from '../m08-s03-workspace.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 12, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['installer.go', 'plan.go', GUARD_FILE].sort(),
    taggedFiles: ['installer.go', 'plan.go', GUARD_FILE].sort(),
    defaultTests: ['installer_test.go', GUARD_TEST_FILE].sort(),
    taggedTests: ['installer_test.go', GUARD_TEST_FILE].sort()
  }
}

test('S03 退出码为该步独占', () => assert.equal(EXIT_WORKSPACE, 90))
test('S03 用例前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestWorkspace')
  assert.equal(BUILD_TAG, 'rsi_workspace')
  for (const name of CASES) assert.ok(name.startsWith(RUN_PATTERN))
})
test('S03 证据达标时无问题', () => {
  assert.deepEqual(validateEvidence(rowSet()), [])
  assert.deepEqual(validateIsolation(isolation()), [])
})
test('S03 证据行缺失或重复都会被拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), rows: EVIDENCE_ROWS.slice(0, 11) }).some((p) => p.includes('evidence rows')))
  assert.ok(validateEvidence({ ...rowSet(), rows: [...EVIDENCE_ROWS, EVIDENCE_ROWS[0]] }).some((p) => p.includes('exactly once')))
})
test('S03 未带 race、退出非零或数量不符时拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), race: false }).some((p) => p.includes('-race')))
  assert.ok(validateEvidence({ ...rowSet(), exitCode: 1 }).some((p) => p.includes('exit=1')))
  assert.ok(validateEvidence({ ...rowSet(), passed: 11 }).some((p) => p.includes('passed=')))
})
test('S03 关闭态：工作树守卫不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['base.go'] })
  assert.ok(leaked.some((p) => p.includes(`default build missing ${GUARD_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['installer.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${GUARD_FILE}`)))
})
test('S03 默认封印必须可见', () => assert.deepEqual(validateSealedDefaults(process.cwd()), []))
test('S03 源码守卫缺一即报', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S03 十二个用例名必须逐个出现', () => {
  const body = CASES.map((name) => `func ${name}(t *testing.T) {`).join('\n')
  assert.deepEqual(validateCaseNames(body), [])
  assert.equal(validateCaseNames('package acquisition').length, CASES.length)
})
test('S03 行解析只认 m08-s03 空格前缀', () => {
  const log = ['m08-s03 valid a', 'm08-s03-detail noise', 'm08-s03 signing b'].join('\n')
  assert.deepEqual(parseRows(log), ['valid a', 'signing b'])
})
test('S03 计数只认 PASS/FAIL', () => {
  assert.deepEqual(parseGoTestOutput('--- PASS: A\n--- FAIL: C\n'), { passed: 1, failed: 1 })
})
test('S03 go list 解析', () => {
  assert.deepEqual(parseGoListFiles('[b.go a.go]'), ['a.go', 'b.go'])
  assert.deepEqual(parseGoListFiles(''), [])
})
test('S03 渲染包含隔离与 12 行', () => {
  const text = renderEvidence({ ...rowSet(), ...isolation() })
  assert.ok(text.includes('isolation: default_files=3 tagged_files=3 default_tests=2 tagged_tests=2'))
  assert.ok(text.includes('passed=12 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 12)
})
test('S03 期望通过数固定', () => {
  assert.equal(EXPECTED_PASSED, 12)
  assert.ok(GO_TEST_FLAGS.includes('-race'))
})
