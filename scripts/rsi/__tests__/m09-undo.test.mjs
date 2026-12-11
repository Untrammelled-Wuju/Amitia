import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BUILD_TAG,
  CASES,
  EVIDENCE_ROWS,
  EXIT_UNDO,
  EXPECTED_PASSED,
  PACKAGE_PATH,
  RUN_PATTERN,
  SOURCE_GUARDS,
  UNDO_FILE,
  UNDO_TEST_FILE,
  parseGoListFiles,
  parseGoTestOutput,
  parseRows,
  renderEvidence,
  validateCaseNames,
  validateEvidence,
  validateIsolation,
  validateSource,
  validateUndoDefaults
} from '../m09-s06-undo.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 17, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['precise.go', 'precise_service.go', UNDO_FILE].sort(),
    taggedFiles: ['precise.go', 'precise_service.go', UNDO_FILE].sort(),
    defaultTests: ['precise_test.go', UNDO_TEST_FILE].sort(),
    taggedTests: ['precise_test.go', UNDO_TEST_FILE].sort()
  }
}

test('S06 退出码独占', () => assert.equal(EXIT_UNDO, 105))
test('S06 前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestUndo')
  assert.equal(BUILD_TAG, 'rsi_undo')
  for (const name of CASES) assert.ok(name.startsWith(RUN_PATTERN))
})
test('S06 证据达标无问题', () => {
  assert.deepEqual(validateEvidence(rowSet()), [])
  assert.deepEqual(validateIsolation(isolation()), [])
})
test('S06 证据缺失或重复被拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), rows: EVIDENCE_ROWS.slice(0, 13) }).some((p) => p.includes('evidence rows')))
  assert.ok(validateEvidence({ ...rowSet(), rows: [...EVIDENCE_ROWS, EVIDENCE_ROWS[0]] }).some((p) => p.includes('exactly once')))
})
test('S06 race/退出/数量不符时拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), race: false }).some((p) => p.includes('-race')))
  assert.ok(validateEvidence({ ...rowSet(), exitCode: 1 }).some((p) => p.includes('exit=1')))
  assert.ok(validateEvidence({ ...rowSet(), passed: 13 }).some((p) => p.includes('passed=')))
})
test('S06 关闭态：撤销不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['base.go'] })
  assert.ok(leaked.some((p) => p.includes(`default build missing ${UNDO_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['precise.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${UNDO_FILE}`)))
})
test('S06 不可逆与会话绑定可见', () => assert.deepEqual(validateUndoDefaults(process.cwd()), []))
test('S06 源码守卫缺一即报', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S06 十七个用例名逐个出现', () => {
  const body = CASES.map((name) => `func ${name}(t *testing.T) {`).join('\n')
  assert.deepEqual(validateCaseNames(body), [])
  assert.equal(validateCaseNames('package workspace').length, CASES.length)
})
test('S06 行解析只认 m09-s06 前缀', () => {
  const log = ['m09-s06 record a', 'm09-s06-detail noise', 'm09-s06 undo b'].join('\n')
  assert.deepEqual(parseRows(log), ['record a', 'undo b'])
})
test('S06 计数只认 PASS/FAIL', () => {
  assert.deepEqual(parseGoTestOutput('--- PASS: A\n--- FAIL: C\n'), { passed: 1, failed: 1 })
})
test('S06 go list 解析', () => {
  assert.deepEqual(parseGoListFiles('[b.go a.go]'), ['a.go', 'b.go'])
  assert.deepEqual(parseGoListFiles(''), [])
})
test('S06 渲染包含隔离与 14 行', () => {
  const text = renderEvidence({ ...rowSet(), ...isolation() })
  assert.ok(text.includes('isolation: default_files=3 tagged_files=3 default_tests=2 tagged_tests=2'))
  assert.ok(text.includes('guards=27'))
  assert.ok(text.includes('passed=17 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 14)
})
test('S06 期望通过数与包路径固定', () => {
  assert.equal(EXPECTED_PASSED, 17)
  assert.equal(PACKAGE_PATH, './internal/workspace')
})
