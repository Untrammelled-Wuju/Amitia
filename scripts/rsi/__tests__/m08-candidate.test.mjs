import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BUILD_TAGS,
  CASES,
  CANDIDATE_FILE,
  CANDIDATE_TEST_FILE,
  EVIDENCE_ROWS,
  EXIT_CANDIDATE,
  EXPECTED_PASSED,
  PACKAGE_PATH,
  PACKAGE_TEST_FILE,
  RUN_PATTERN,
  SOURCE_GUARDS,
  WORKSPACE_FILE,
  WORKSPACE_TEST_FILE,
  parseGoListFiles,
  parseGoTestOutput,
  parseRows,
  renderEvidence,
  validateCandidateDefaults,
  validateCaseNames,
  validateEvidence,
  validateIsolation,
  validateSource
} from '../m08-s07-candidate.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 19, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['installer.go', 'plan.go', CANDIDATE_FILE, WORKSPACE_FILE].sort(),
    taggedFiles: ['installer.go', 'plan.go', CANDIDATE_FILE, WORKSPACE_FILE].sort(),
    defaultTests: ['installer_test.go', CANDIDATE_TEST_FILE, PACKAGE_TEST_FILE, WORKSPACE_TEST_FILE].sort(),
    taggedTests: ['installer_test.go', CANDIDATE_TEST_FILE, PACKAGE_TEST_FILE, WORKSPACE_TEST_FILE].sort()
  }
}

test('S07 退出码独占', () => assert.equal(EXIT_CANDIDATE, 95))
test('S07 前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestCandidate')
  assert.equal(BUILD_TAGS, 'rsi_candidate rsi_workspace')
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
  assert.ok(validateEvidence({ ...rowSet(), passed: 12 }).some((p) => p.includes('passed=')))
})
test('S07 关闭态：候选与工作区不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['base.go'] })
  assert.ok(leaked.some((p) => p.includes(`default build missing ${CANDIDATE_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['installer.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${CANDIDATE_FILE}`)))
})
test('S07 候选约束可见', () => assert.deepEqual(validateCandidateDefaults(process.cwd()), []))
test('S07 源码守卫缺一即报', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S07 十九个用例名逐个出现', () => {
  const body = CASES.map((name) => `func ${name}(t *testing.T) {`).join('\n')
  assert.deepEqual(validateCaseNames(body), [])
  assert.equal(validateCaseNames('package acquisition').length, CASES.length)
})
test('S07 行解析只认 m08-s07s 前缀', () => {
  const log = ['m08-s07s generate a', 'm08-s07s-detail noise', 'm08-s07s discover b'].join('\n')
  assert.deepEqual(parseRows(log), ['generate a', 'discover b'])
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
  assert.ok(text.includes('isolation: default_files=4 tagged_files=4 default_tests=4 tagged_tests=4'))
  assert.ok(text.includes('guards=29'))
  assert.ok(text.includes('passed=19 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 13)
})
test('S07 期望通过数与包路径固定', () => {
  assert.equal(EXPECTED_PASSED, 19)
  assert.equal(PACKAGE_PATH, './internal/extension/kernel/capability/acquisition')
})
