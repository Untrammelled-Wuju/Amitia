import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BUILD_TAGS,
  CASES,
  COMPANION_FILE,
  COMPANION_TEST_FILE,
  EVIDENCE_ROWS,
  EXIT_PUBLISH,
  EXPECTED_PASSED,
  GO_TEST_FLAGS,
  PACKAGE_PATH,
  PUBLISH_FILE,
  PUBLISH_TEST_FILE,
  RUN_PATTERN,
  SOURCE_GUARDS,
  parseGoListFiles,
  parseGoTestOutput,
  parseRows,
  renderEvidence,
  validateCaseNames,
  validateEvidence,
  validateIsolation,
  validatePublishDefaults,
  validateSource
} from '../m08-s07-publish.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 16, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['installer.go', 'plan.go', COMPANION_FILE, PUBLISH_FILE].sort(),
    taggedFiles: ['installer.go', 'plan.go', COMPANION_FILE, PUBLISH_FILE].sort(),
    defaultTests: ['installer_test.go', COMPANION_TEST_FILE, PUBLISH_TEST_FILE].sort(),
    taggedTests: ['installer_test.go', COMPANION_TEST_FILE, PUBLISH_TEST_FILE].sort()
  }
}

test('S07 退出码为该步独占', () => assert.equal(EXIT_PUBLISH, 94))
test('S07 用例前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestRelease')
  assert.equal(BUILD_TAGS, 'rsi_publish rsi_artifact')
  for (const name of CASES) assert.ok(name.startsWith(RUN_PATTERN))
})
test('S07 证据达标时无问题', () => {
  assert.deepEqual(validateEvidence(rowSet()), [])
  assert.deepEqual(validateIsolation(isolation()), [])
})
test('S07 证据行缺失或重复都会被拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), rows: EVIDENCE_ROWS.slice(0, 13) }).some((p) => p.includes('evidence rows')))
  assert.ok(validateEvidence({ ...rowSet(), rows: [...EVIDENCE_ROWS, EVIDENCE_ROWS[0]] }).some((p) => p.includes('exactly once')))
})
test('S07 未带 race、退出非零或数量不符时拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), race: false }).some((p) => p.includes('-race')))
  assert.ok(validateEvidence({ ...rowSet(), exitCode: 1 }).some((p) => p.includes('exit=1')))
  assert.ok(validateEvidence({ ...rowSet(), passed: 13 }).some((p) => p.includes('passed=')))
})
test('S07 关闭态：签名与注册不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['base.go'] })
  assert.ok(leaked.some((p) => p.includes(`default build missing ${PUBLISH_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['installer.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${PUBLISH_FILE}`)))
})
test('S07 签名约束必须可见', () => assert.deepEqual(validatePublishDefaults(process.cwd()), []))
test('S07 源码守卫缺一即报', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S07 十六个用例名必须逐个出现', () => {
  const body = CASES.map((name) => `func ${name}(t *testing.T) {`).join('\n')
  assert.deepEqual(validateCaseNames(body), [])
  assert.equal(validateCaseNames('package acquisition').length, CASES.length)
})
test('S07 行解析只认 m08-s07 空格前缀', () => {
  const log = ['m08-s07 signed a', 'm08-s07-detail noise', 'm08-s07 revoked b'].join('\n')
  assert.deepEqual(parseRows(log), ['signed a', 'revoked b'])
})
test('S07 计数只认 PASS/FAIL', () => {
  assert.deepEqual(parseGoTestOutput('--- PASS: A\n--- FAIL: C\n'), { passed: 1, failed: 1 })
})
test('S07 go list 解析', () => {
  assert.deepEqual(parseGoListFiles('[b.go a.go]'), ['a.go', 'b.go'])
  assert.deepEqual(parseGoListFiles(''), [])
})
test('S07 渲染包含隔离与 14 行', () => {
  const text = renderEvidence({ ...rowSet(), ...isolation() })
  assert.ok(text.includes('isolation: default_files=4 tagged_files=4 default_tests=3 tagged_tests=3'))
  assert.ok(text.includes('guards=26'))
  assert.ok(text.includes('passed=16 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 14)
})
test('S07 期望通过数与包路径固定', () => {
  assert.equal(EXPECTED_PASSED, 16)
  assert.ok(GO_TEST_FLAGS.includes('-race'))
  assert.equal(PACKAGE_PATH, './internal/extension/kernel/capability/acquisition')
})
