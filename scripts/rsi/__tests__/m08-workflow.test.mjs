import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BUILD_TAG,
  CASES,
  EVIDENCE_ROWS,
  EXIT_WORKFLOW,
  EXPECTED_PASSED,
  GO_TEST_FLAGS,
  PACKAGE_PATH,
  RUN_PATTERN,
  SOURCE_GUARDS,
  WORKFLOW_FILE,
  WORKFLOW_TEST_FILE,
  parseGoListFiles,
  parseGoTestOutput,
  parseRows,
  renderEvidence,
  validateCaseNames,
  validateEvidence,
  validateIsolation,
  validateSource,
  validateWorkflowDefaults
} from '../m08-s06-workflow.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 14, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['installer.go', 'plan.go', WORKFLOW_FILE].sort(),
    taggedFiles: ['installer.go', 'plan.go', WORKFLOW_FILE].sort(),
    defaultTests: ['installer_test.go', WORKFLOW_TEST_FILE].sort(),
    taggedTests: ['installer_test.go', WORKFLOW_TEST_FILE].sort()
  }
}

test('S06 退出码为该步独占', () => assert.equal(EXIT_WORKFLOW, 93))
test('S06 用例前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestCompositeWorkflow')
  assert.equal(BUILD_TAG, 'rsi_workflow')
  for (const name of CASES) assert.ok(name.startsWith(RUN_PATTERN))
})
test('S06 证据达标时无问题', () => {
  assert.deepEqual(validateEvidence(rowSet()), [])
  assert.deepEqual(validateIsolation(isolation()), [])
})
test('S06 证据行缺失或重复都会被拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), rows: EVIDENCE_ROWS.slice(0, 13) }).some((p) => p.includes('evidence rows')))
  assert.ok(validateEvidence({ ...rowSet(), rows: [...EVIDENCE_ROWS, EVIDENCE_ROWS[0]] }).some((p) => p.includes('exactly once')))
})
test('S06 未带 race、退出非零或数量不符时拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), race: false }).some((p) => p.includes('-race')))
  assert.ok(validateEvidence({ ...rowSet(), exitCode: 1 }).some((p) => p.includes('exit=1')))
  assert.ok(validateEvidence({ ...rowSet(), passed: 13 }).some((p) => p.includes('passed=')))
})
test('S06 关闭态：工作流不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['base.go'] })
  assert.ok(leaked.some((p) => p.includes(`default build missing ${WORKFLOW_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['installer.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${WORKFLOW_FILE}`)))
})
test('S06 工作流约束必须可见', () => assert.deepEqual(validateWorkflowDefaults(process.cwd()), []))
test('S06 源码守卫缺一即报', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S06 十四个用例名必须逐个出现', () => {
  const body = CASES.map((name) => `func ${name}(t *testing.T) {`).join('\n')
  assert.deepEqual(validateCaseNames(body), [])
  assert.equal(validateCaseNames('package acquisition').length, CASES.length)
})
test('S06 行解析只认 m08-s06 空格前缀', () => {
  const log = ['m08-s06 chain a', 'm08-s06-detail noise', 'm08-s06 cycle b'].join('\n')
  assert.deepEqual(parseRows(log), ['chain a', 'cycle b'])
})
test('S06 计数只认 PASS/FAIL', () => {
  assert.deepEqual(parseGoTestOutput('--- PASS: A\n--- FAIL: C\n'), { passed: 1, failed: 1 })
})
test('S06 go list 解析', () => {
  assert.deepEqual(parseGoListFiles('[b.go a.go]'), ['a.go', 'b.go'])
  assert.deepEqual(parseGoListFiles('garbage'), [])
})
test('S06 渲染包含隔离与 14 行', () => {
  const text = renderEvidence({ ...rowSet(), ...isolation() })
  assert.ok(text.includes('isolation: default_files=3 tagged_files=3 default_tests=2 tagged_tests=2'))
  assert.ok(text.includes('guards=24'))
  assert.ok(text.includes('passed=14 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 14)
})
test('S06 期望通过数与包路径固定', () => {
  assert.equal(EXPECTED_PASSED, 14)
  assert.ok(GO_TEST_FLAGS.includes('-race'))
  assert.equal(PACKAGE_PATH, './internal/extension/kernel/capability/acquisition')
})
