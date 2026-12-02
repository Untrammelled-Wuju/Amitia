import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BUILD_TAG,
  CASES,
  CONFIRM_FILE,
  CONFIRM_TEST_FILE,
  EVIDENCE_ROWS,
  EXIT_CONFIRM,
  EXPECTED_PASSED,
  PACKAGE_PATH,
  RUN_PATTERN,
  SOURCE_GUARDS,
  parseGoListFiles,
  parseGoTestOutput,
  parseRows,
  renderEvidence,
  validateCaseNames,
  validateConfirmDefaults,
  validateEvidence,
  validateIsolation,
  validateSource
} from '../m09-s09-confirm.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 14, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['model.go', 'service.go', CONFIRM_FILE].sort(),
    taggedFiles: ['model.go', 'service.go', CONFIRM_FILE].sort(),
    defaultTests: ['service_test.go', CONFIRM_TEST_FILE].sort(),
    taggedTests: ['service_test.go', CONFIRM_TEST_FILE].sort()
  }
}

test('S09 退出码独占', () => assert.equal(EXIT_CONFIRM, 108))
test('S09 前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestUtterance')
  assert.equal(BUILD_TAG, 'rsi_confirm')
  for (const name of CASES) assert.ok(name.startsWith(RUN_PATTERN))
})
test('S09 证据达标无问题', () => {
  assert.deepEqual(validateEvidence(rowSet()), [])
  assert.deepEqual(validateIsolation(isolation()), [])
})
test('S09 证据缺失或重复被拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), rows: EVIDENCE_ROWS.slice(0, 13) }).some((p) => p.includes('evidence rows')))
  assert.ok(validateEvidence({ ...rowSet(), rows: [...EVIDENCE_ROWS, EVIDENCE_ROWS[0]] }).some((p) => p.includes('exactly once')))
})
test('S09 race/退出/数量不符时拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), race: false }).some((p) => p.includes('-race')))
  assert.ok(validateEvidence({ ...rowSet(), exitCode: 1 }).some((p) => p.includes('exit=1')))
  assert.ok(validateEvidence({ ...rowSet(), passed: 13 }).some((p) => p.includes('passed=')))
})
test('S09 关闭态：确认语义不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['base.go'] })
  assert.ok(leaked.some((p) => p.includes(`default build missing ${CONFIRM_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['model.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${CONFIRM_FILE}`)))
})
test('S09 问句与会话约束可见', () => assert.deepEqual(validateConfirmDefaults(process.cwd()), []))
test('S09 源码守卫缺一即报', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S09 十四个用例名逐个出现', () => {
  const body = CASES.map((name) => `func ${name}(t *testing.T) {`).join('\n')
  assert.deepEqual(validateCaseNames(body), [])
  assert.equal(validateCaseNames('package chat').length, CASES.length)
})
test('S09 行解析只认 m09-s09 前缀', () => {
  const log = ['m09-s09 install a', 'm09-s09-detail noise', 'm09-s09 quote b'].join('\n')
  assert.deepEqual(parseRows(log), ['install a', 'quote b'])
})
test('S09 计数只认 PASS/FAIL', () => {
  assert.deepEqual(parseGoTestOutput('--- PASS: A\n--- FAIL: C\n'), { passed: 1, failed: 1 })
})
test('S09 go list 解析', () => {
  assert.deepEqual(parseGoListFiles('[b.go a.go]'), ['a.go', 'b.go'])
  assert.deepEqual(parseGoListFiles(''), [])
})
test('S09 渲染包含隔离与 14 行', () => {
  const text = renderEvidence({ ...rowSet(), ...isolation() })
  assert.ok(text.includes('isolation: default_files=3 tagged_files=3 default_tests=2 tagged_tests=2'))
  assert.ok(text.includes('guards=24'))
  assert.ok(text.includes('passed=14 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 14)
})
test('S09 期望通过数与包路径固定', () => {
  assert.equal(EXPECTED_PASSED, 14)
  assert.equal(PACKAGE_PATH, './internal/chat')
})
