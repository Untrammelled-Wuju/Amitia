import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BUILD_TAG,
  CASES,
  EVIDENCE_ROWS,
  EXIT_INSPECT,
  EXPECTED_PASSED,
  INSPECT_FILE,
  INSPECT_TEST_FILE,
  PACKAGE_PATH,
  RUN_PATTERN,
  SOURCE_GUARDS,
  parseGoListFiles,
  parseGoTestOutput,
  parseRows,
  renderEvidence,
  validateCaseNames,
  validateEvidence,
  validateInspectDefaults,
  validateIsolation,
  validateSource
} from '../m09-s10-inspect.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 15, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['settings_store.go', 'service.go', INSPECT_FILE].sort(),
    taggedFiles: ['settings_store.go', 'service.go', INSPECT_FILE].sort(),
    defaultTests: ['settings_store_test.go', INSPECT_TEST_FILE].sort(),
    taggedTests: ['settings_store_test.go', INSPECT_TEST_FILE].sort()
  }
}

test('S10 退出码独占', () => assert.equal(EXIT_INSPECT, 109))
test('S10 前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestRevisionedSetting')
  assert.equal(BUILD_TAG, 'rsi_inspectcas')
  for (const name of CASES) assert.ok(name.startsWith(RUN_PATTERN))
})
test('S10 证据达标无问题', () => {
  assert.deepEqual(validateEvidence(rowSet()), [])
  assert.deepEqual(validateIsolation(isolation()), [])
})
test('S10 证据缺失或重复被拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), rows: EVIDENCE_ROWS.slice(0, 14) }).some((p) => p.includes('evidence rows')))
  assert.ok(validateEvidence({ ...rowSet(), rows: [...EVIDENCE_ROWS, EVIDENCE_ROWS[0]] }).some((p) => p.includes('exactly once')))
})
test('S10 race/退出/数量不符时拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), race: false }).some((p) => p.includes('-race')))
  assert.ok(validateEvidence({ ...rowSet(), exitCode: 1 }).some((p) => p.includes('exit=1')))
  assert.ok(validateEvidence({ ...rowSet(), passed: 14 }).some((p) => p.includes('passed=')))
})
test('S10 关闭态：inspect CAS 不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['base.go'] })
  assert.ok(leaked.some((p) => p.includes(`default build missing ${INSPECT_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['settings_store.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${INSPECT_FILE}`)))
})
test('S10 版本必填与冲突类型可见', () => assert.deepEqual(validateInspectDefaults(process.cwd()), []))
test('S10 源码守卫缺一即报', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S10 十五个用例名逐个出现', () => {
  const body = CASES.map((name) => `func ${name}(t *testing.T) {`).join('\n')
  assert.deepEqual(validateCaseNames(body), [])
  assert.equal(validateCaseNames('package system').length, CASES.length)
})
test('S10 行解析只认 m09-s10 前缀', () => {
  const log = ['m09-s10 stale a', 'm09-s10-detail noise', 'm09-s10 create b'].join('\n')
  assert.deepEqual(parseRows(log), ['stale a', 'create b'])
})
test('S10 计数只认 PASS/FAIL', () => {
  assert.deepEqual(parseGoTestOutput('--- PASS: A\n--- FAIL: C\n'), { passed: 1, failed: 1 })
})
test('S10 go list 解析', () => {
  assert.deepEqual(parseGoListFiles('[b.go a.go]'), ['a.go', 'b.go'])
  assert.deepEqual(parseGoListFiles(''), [])
})
test('S10 渲染包含隔离与 15 行', () => {
  const text = renderEvidence({ ...rowSet(), ...isolation() })
  assert.ok(text.includes('isolation: default_files=3 tagged_files=3 default_tests=2 tagged_tests=2'))
  assert.ok(text.includes('guards=25'))
  assert.ok(text.includes('passed=15 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 15)
})
test('S10 期望通过数与包路径固定', () => {
  assert.equal(EXPECTED_PASSED, 15)
  assert.equal(PACKAGE_PATH, './internal/system')
})
