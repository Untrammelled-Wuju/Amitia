import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BUILD_TAG,
  CASES,
  EVIDENCE_ROWS,
  EXIT_INTENT,
  EXPECTED_PASSED,
  INTENT_FILE,
  INTENT_TEST_FILE,
  PACKAGE_PATH,
  RUN_PATTERN,
  SOURCE_GUARDS,
  parseGoListFiles,
  parseGoTestOutput,
  parseRows,
  renderEvidence,
  validateCaseNames,
  validateEvidence,
  validateIntentDefaults,
  validateIsolation,
  validateSource
} from '../m09-s01-intent.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 15, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['service.go', 'model.go', INTENT_FILE].sort(),
    taggedFiles: ['service.go', 'model.go', INTENT_FILE].sort(),
    defaultTests: ['service_test.go', INTENT_TEST_FILE].sort(),
    taggedTests: ['service_test.go', INTENT_TEST_FILE].sort()
  }
}

test('S01 退出码独占', () => assert.equal(EXIT_INTENT, 100))
test('S01 前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestInteraction')
  assert.equal(BUILD_TAG, 'rsi_intent')
  for (const name of CASES) assert.ok(name.startsWith(RUN_PATTERN))
})
test('S01 证据达标无问题', () => {
  assert.deepEqual(validateEvidence(rowSet()), [])
  assert.deepEqual(validateIsolation(isolation()), [])
})
test('S01 证据缺失或重复被拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), rows: EVIDENCE_ROWS.slice(0, 13) }).some((p) => p.includes('evidence rows')))
  assert.ok(validateEvidence({ ...rowSet(), rows: [...EVIDENCE_ROWS, EVIDENCE_ROWS[0]] }).some((p) => p.includes('exactly once')))
})
test('S01 race/退出/数量不符时拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), race: false }).some((p) => p.includes('-race')))
  assert.ok(validateEvidence({ ...rowSet(), exitCode: 1 }).some((p) => p.includes('exit=1')))
  assert.ok(validateEvidence({ ...rowSet(), passed: 13 }).some((p) => p.includes('passed=')))
})
test('S01 关闭态：意图分类不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['base.go'] })
  assert.ok(leaked.some((p) => p.includes(`default build missing ${INTENT_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['service.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${INTENT_FILE}`)))
})
test('S01 七类枚举与来源字段可见', () => assert.deepEqual(validateIntentDefaults(process.cwd()), []))
test('S01 源码守卫缺一即报', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S01 十五个用例名逐个出现', () => {
  const body = CASES.map((name) => `func ${name}(t *testing.T) {`).join('\n')
  assert.deepEqual(validateCaseNames(body), [])
  assert.equal(validateCaseNames('package chat').length, CASES.length)
})
test('S01 行解析只认 m09-s01 前缀', () => {
  const log = ['m09-s01 navigate a', 'm09-s01-detail noise', 'm09-s01 evolve b'].join('\n')
  assert.deepEqual(parseRows(log), ['navigate a', 'evolve b'])
})
test('S01 计数只认 PASS/FAIL', () => {
  assert.deepEqual(parseGoTestOutput('--- PASS: A\n--- FAIL: C\n'), { passed: 1, failed: 1 })
})
test('S01 go list 解析', () => {
  assert.deepEqual(parseGoListFiles('[b.go a.go]'), ['a.go', 'b.go'])
  assert.deepEqual(parseGoListFiles(''), [])
})
test('S01 渲染包含隔离与 14 行', () => {
  const text = renderEvidence({ ...rowSet(), ...isolation() })
  assert.ok(text.includes('isolation: default_files=3 tagged_files=3 default_tests=2 tagged_tests=2'))
  assert.ok(text.includes('guards=25'))
  assert.ok(text.includes('passed=15 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 14)
})
test('S01 期望通过数与包路径固定', () => {
  assert.equal(EXPECTED_PASSED, 15)
  assert.equal(PACKAGE_PATH, './internal/chat')
})
