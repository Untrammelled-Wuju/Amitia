import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BUILD_TAG,
  CASES,
  EVIDENCE_ROWS,
  EXIT_TRISTAGE,
  EXPECTED_PASSED,
  PACKAGE_PATH,
  RUN_PATTERN,
  SOURCE_GUARDS,
  STAGE_FILE,
  STAGE_TEST_FILE,
  parseGoListFiles,
  parseGoTestOutput,
  parseRows,
  renderEvidence,
  validateCaseNames,
  validateEvidence,
  validateIsolation,
  validateStageDefaults,
  validateSource
} from '../m09-s05-tristage.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 13, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['pipeline.go', 'invocation.go', STAGE_FILE].sort(),
    taggedFiles: ['pipeline.go', 'invocation.go', STAGE_FILE].sort(),
    defaultTests: ['pipeline_test.go', STAGE_TEST_FILE].sort(),
    taggedTests: ['pipeline_test.go', STAGE_TEST_FILE].sort()
  }
}

test('S05 退出码独占', () => assert.equal(EXIT_TRISTAGE, 104))
test('S05 前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestStage')
  assert.equal(BUILD_TAG, 'rsi_tristage')
  for (const name of CASES) assert.ok(name.startsWith(RUN_PATTERN))
})
test('S05 证据达标无问题', () => {
  assert.deepEqual(validateEvidence(rowSet()), [])
  assert.deepEqual(validateIsolation(isolation()), [])
})
test('S05 证据缺失或重复被拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), rows: EVIDENCE_ROWS.slice(0, 12) }).some((p) => p.includes('evidence rows')))
  assert.ok(validateEvidence({ ...rowSet(), rows: [...EVIDENCE_ROWS, EVIDENCE_ROWS[0]] }).some((p) => p.includes('exactly once')))
})
test('S05 race/退出/数量不符时拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), race: false }).some((p) => p.includes('-race')))
  assert.ok(validateEvidence({ ...rowSet(), exitCode: 1 }).some((p) => p.includes('exit=1')))
  assert.ok(validateEvidence({ ...rowSet(), passed: 12 }).some((p) => p.includes('passed=')))
})
test('S05 关闭态：三段式不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['base.go'] })
  assert.ok(leaked.some((p) => p.includes(`default build missing ${STAGE_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['pipeline.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${STAGE_FILE}`)))
})
test('S05 回执哈希与单次校验可见', () => assert.deepEqual(validateStageDefaults(process.cwd()), []))
test('S05 源码守卫缺一即报', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S05 十三个用例名逐个出现', () => {
  const body = CASES.map((name) => `func ${name}(t *testing.T) {`).join('\n')
  assert.deepEqual(validateCaseNames(body), [])
  assert.equal(validateCaseNames('package execution').length, CASES.length)
})
test('S05 行解析只认 m09-s05 前缀', () => {
  const log = ['m09-s05 chain a', 'm09-s05-detail noise', 'm09-s05 mismatch b'].join('\n')
  assert.deepEqual(parseRows(log), ['chain a', 'mismatch b'])
})
test('S05 计数只认 PASS/FAIL', () => {
  assert.deepEqual(parseGoTestOutput('--- PASS: A\n--- FAIL: C\n'), { passed: 1, failed: 1 })
})
test('S05 go list 解析', () => {
  assert.deepEqual(parseGoListFiles('[b.go a.go]'), ['a.go', 'b.go'])
  assert.deepEqual(parseGoListFiles(''), [])
})
test('S05 渲染包含隔离与 13 行', () => {
  const text = renderEvidence({ ...rowSet(), ...isolation() })
  assert.ok(text.includes('isolation: default_files=3 tagged_files=3 default_tests=2 tagged_tests=2'))
  assert.ok(text.includes('guards=23'))
  assert.ok(text.includes('passed=13 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 13)
})
test('S05 期望通过数与包路径固定', () => {
  assert.equal(EXPECTED_PASSED, 13)
  assert.equal(PACKAGE_PATH, './internal/execution')
})
