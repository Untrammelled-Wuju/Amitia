import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  ARTIFACT_FILE,
  ARTIFACT_TEST_FILE,
  BUILD_TAG,
  CASES,
  EVIDENCE_ROWS,
  EXIT_ARTIFACT,
  EXPECTED_PASSED,
  GO_TEST_FLAGS,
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
  validateNamingReuse,
  validateSource
} from '../m08-s02-artifact.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 14, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['installer.go', 'plan.go'],
    taggedFiles: ['installer.go', 'plan.go', ARTIFACT_FILE].sort(),
    defaultTests: ['installer_test.go'],
    taggedTests: ['installer_test.go', ARTIFACT_TEST_FILE].sort()
  }
}

test('S02 退出码为该步独占', () => assert.equal(EXIT_ARTIFACT, 88))

test('S02 用例前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestArtifact')
  assert.equal(BUILD_TAG, 'rsi_artifact')
  assert.equal(PACKAGE_PATH, './internal/extension/kernel/capability/acquisition')
  for (const name of CASES) assert.ok(name.startsWith(RUN_PATTERN))
})

test('S02 证据达标时无问题', () => {
  assert.deepEqual(validateEvidence(rowSet()), [])
  assert.deepEqual(validateIsolation(isolation()), [])
})

test('S02 证据行缺失或重复都会被拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), rows: EVIDENCE_ROWS.slice(0, 13) }).some((p) => p.includes('evidence rows')))
  assert.ok(validateEvidence({ ...rowSet(), rows: [...EVIDENCE_ROWS, EVIDENCE_ROWS[0]] }).some((p) => p.includes('exactly once')))
})

test('S02 未带 race、退出非零或数量不符时拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), race: false }).some((p) => p.includes('-race')))
  assert.ok(validateEvidence({ ...rowSet(), exitCode: 1 }).some((p) => p.includes('exit=1')))
  assert.ok(validateEvidence({ ...rowSet(), passed: 13 }).some((p) => p.includes('passed=')))
  assert.ok(validateEvidence({ ...rowSet(), failed: 1 }).some((p) => p.includes('failed=1')))
})

test('S02 关闭态：身份分配不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['installer.go', ARTIFACT_FILE].sort() })
  assert.ok(leaked.some((p) => p.includes(`default build leaked ${ARTIFACT_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['installer.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${ARTIFACT_FILE}`)))
  const leakedTest = validateIsolation({ ...isolation(), defaultTests: ['installer_test.go', ARTIFACT_TEST_FILE].sort() })
  assert.ok(leakedTest.some((p) => p.includes(`default tests leaked ${ARTIFACT_TEST_FILE}`)))
})

test('S02 必须用内容哈希且只写 plugins-code', () => {
  assert.deepEqual(validateNamingReuse(process.cwd()), [])
})

test('S02 源码守卫缺一即报', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})

test('S02 十四个用例名必须逐个出现', () => {
  const body = CASES.map((name) => `func ${name}(t *testing.T) {`).join('\n')
  assert.deepEqual(validateCaseNames(body), [])
  assert.equal(validateCaseNames('package acquisition').length, CASES.length)
})

test('S02 行解析只认 m08-s02 空格前缀', () => {
  const log = [
    '--- PASS: TestArtifactAssignValid',
    '    artifact_identity_test.go:1: m08-s02 valid a',
    '    artifact_identity_test.go:2: m08-s02-detail noise',
    '    artifact_identity_test.go:3: m08-s02 lineage b'
  ].join('\n')
  assert.deepEqual(parseRows(log), ['valid a', 'lineage b'])
})

test('S02 测试计数只认 PASS/FAIL 行', () => {
  assert.deepEqual(parseGoTestOutput('--- PASS: A\n=== RUN x\n--- FAIL: C\n'), { passed: 1, failed: 1 })
})

test('S02 go list 文件列表解析', () => {
  assert.deepEqual(parseGoListFiles('[b.go a.go]'), ['a.go', 'b.go'])
  assert.deepEqual(parseGoListFiles('[]'), [])
  assert.deepEqual(parseGoListFiles(''), [])
  assert.deepEqual(parseGoListFiles('garbage'), [])
})

test('S02 渲染结果包含隔离计数与 14 行', () => {
  const text = renderEvidence({ ...rowSet(), ...isolation() })
  assert.ok(text.includes('isolation: default_files=2 tagged_files=3 default_tests=1 tagged_tests=2'))
  assert.ok(text.includes('invocation=artifact package=' + PACKAGE_PATH))
  assert.ok(text.includes('passed=14 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 14)
})

test('S02 期望通过数固定', () => {
  assert.equal(EXPECTED_PASSED, 14)
  assert.equal(EXPECTED_PASSED, CASES.length)
  assert.ok(GO_TEST_FLAGS.includes('-race'))
})
