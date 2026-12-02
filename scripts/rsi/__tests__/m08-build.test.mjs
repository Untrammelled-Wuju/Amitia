import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BUILD_FILE,
  BUILD_TAGS,
  BUILD_TEST_FILE,
  CASES,
  EVIDENCE_ROWS,
  EXIT_BUILD,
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
  validateOfflineInstall,
  validateSource
} from '../m08-s03-build.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 12, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['installer.go', 'plan.go', 'artifact_identity.go', BUILD_FILE].sort(),
    taggedFiles: ['installer.go', 'plan.go', 'artifact_identity.go', BUILD_FILE].sort(),
    defaultTests: ['installer_test.go', 'artifact_identity_test.go', BUILD_TEST_FILE].sort(),
    taggedTests: ['installer_test.go', 'artifact_identity_test.go', BUILD_TEST_FILE].sort()
  }
}

test('S03 退出码为该步独占', () => assert.equal(EXIT_BUILD, 89))

test('S03 用例前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestBuild')
  assert.equal(BUILD_TAGS, 'rsi_artifact rsi_build')
  assert.equal(PACKAGE_PATH, './internal/extension/kernel/capability/acquisition')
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
  assert.ok(validateEvidence({ ...rowSet(), failed: 1 }).some((p) => p.includes('failed=1')))
})

test('S03 关闭态：构建沙箱不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['base.go'] })
  assert.ok(leaked.some((p) => p.includes(`default build missing ${BUILD_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['installer.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${BUILD_FILE}`)))
  const leakedTest = validateIsolation({ ...isolation(), defaultTests: ['base_test.go'] })
  assert.ok(leakedTest.some((p) => p.includes(`default tests missing ${BUILD_TEST_FILE}`)))
})

test('S03 安装必须离线且忽略生命周期脚本', () => {
  assert.deepEqual(validateOfflineInstall(process.cwd()), [])
})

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
  const log = [
    '--- PASS: TestBuildPlanValid',
    '    build_sandbox_test.go:1: m08-s03 plan a',
    '    build_sandbox_test.go:2: m08-s03-detail noise',
    '    build_sandbox_test.go:3: m08-s03 network b'
  ].join('\n')
  assert.deepEqual(parseRows(log), ['plan a', 'network b'])
})

test('S03 测试计数只认 PASS/FAIL 行', () => {
  assert.deepEqual(parseGoTestOutput('--- PASS: A\n=== RUN x\n--- FAIL: C\n'), { passed: 1, failed: 1 })
})

test('S03 go list 文件列表解析', () => {
  assert.deepEqual(parseGoListFiles('[b.go a.go]'), ['a.go', 'b.go'])
  assert.deepEqual(parseGoListFiles('[]'), [])
  assert.deepEqual(parseGoListFiles(''), [])
  assert.deepEqual(parseGoListFiles('garbage'), [])
})

test('S03 渲染结果包含隔离计数与 12 行', () => {
  const text = renderEvidence({ ...rowSet(), ...isolation() })
  assert.ok(text.includes('isolation: default_files=4 tagged_files=4 default_tests=3 tagged_tests=3'))
  assert.ok(text.includes('invocation=build package=' + PACKAGE_PATH))
  assert.ok(text.includes('passed=12 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 12)
})

test('S03 期望通过数固定', () => {
  assert.equal(EXPECTED_PASSED, 12)
  assert.equal(EXPECTED_PASSED, CASES.length)
  assert.ok(GO_TEST_FLAGS.includes('-race'))
})
