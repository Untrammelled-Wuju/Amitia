import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BUILD_TAG,
  CASES,
  CHAIN_FILE,
  CHAIN_TEST_FILE,
  EVIDENCE_ROWS,
  EXIT_CHAIN,
  EXPECTED_PASSED,
  PACKAGE_PATH,
  RUN_PATTERN,
  SOURCE_GUARDS,
  parseGoListFiles,
  parseGoTestOutput,
  parseRows,
  renderEvidence,
  validateCaseNames,
  validateChainDefaults,
  validateEvidence,
  validateIsolation,
  validateSource
} from '../m08-s08-chain.mjs'

function rowSet() {
  return { rows: [...EVIDENCE_ROWS], passed: 14, failed: 0, exitCode: 0, race: true }
}

function isolation() {
  return {
    defaultFiles: ['installer.go', 'plan.go', CHAIN_FILE].sort(),
    taggedFiles: ['installer.go', 'plan.go', CHAIN_FILE].sort(),
    defaultTests: ['installer_test.go', CHAIN_TEST_FILE].sort(),
    taggedTests: ['installer_test.go', CHAIN_TEST_FILE].sort()
  }
}

test('S08 退出码独占', () => assert.equal(EXIT_CHAIN, 96))
test('S08 前缀与标签固定', () => {
  assert.equal(RUN_PATTERN, 'TestCreationChain')
  assert.equal(BUILD_TAG, 'rsi_chain')
  for (const name of CASES) assert.ok(name.startsWith(RUN_PATTERN))
})
test('S08 证据达标无问题', () => {
  assert.deepEqual(validateEvidence(rowSet()), [])
  assert.deepEqual(validateIsolation(isolation()), [])
})
test('S08 证据缺失或重复被拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), rows: EVIDENCE_ROWS.slice(0, 13) }).some((p) => p.includes('evidence rows')))
  assert.ok(validateEvidence({ ...rowSet(), rows: [...EVIDENCE_ROWS, EVIDENCE_ROWS[0]] }).some((p) => p.includes('exactly once')))
})
test('S08 race/退出/数量不符时拦下', () => {
  assert.ok(validateEvidence({ ...rowSet(), race: false }).some((p) => p.includes('-race')))
  assert.ok(validateEvidence({ ...rowSet(), exitCode: 1 }).some((p) => p.includes('exit=1')))
  assert.ok(validateEvidence({ ...rowSet(), passed: 13 }).some((p) => p.includes('passed=')))
})
test('S08 关闭态：创造链不得进入默认构建', () => {
  const leaked = validateIsolation({ ...isolation(), defaultFiles: ['base.go'] })
  assert.ok(leaked.some((p) => p.includes(`default build missing ${CHAIN_FILE}`)))
  const missing = validateIsolation({ ...isolation(), taggedFiles: ['installer.go'] })
  assert.ok(missing.some((p) => p.includes(`tagged build missing ${CHAIN_FILE}`)))
})
test('S08 核心身份与评估门槛可见', () => assert.deepEqual(validateChainDefaults(process.cwd()), []))
test('S08 源码守卫缺一即报', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S08 十四个用例名逐个出现', () => {
  const body = CASES.map((name) => `func ${name}(t *testing.T) {`).join('\n')
  assert.deepEqual(validateCaseNames(body), [])
  assert.equal(validateCaseNames('package acquisition').length, CASES.length)
})
test('S08 行解析只认 m08-s08 前缀', () => {
  const log = ['m08-s08 happy a', 'm08-s08-detail noise', 'm08-s08 rollback b'].join('\n')
  assert.deepEqual(parseRows(log), ['happy a', 'rollback b'])
})
test('S08 计数只认 PASS/FAIL', () => {
  assert.deepEqual(parseGoTestOutput('--- PASS: A\n--- FAIL: C\n'), { passed: 1, failed: 1 })
})
test('S08 go list 解析', () => {
  assert.deepEqual(parseGoListFiles('[b.go a.go]'), ['a.go', 'b.go'])
  assert.deepEqual(parseGoListFiles(''), [])
})
test('S08 渲染包含隔离与 14 行', () => {
  const text = renderEvidence({ ...rowSet(), ...isolation() })
  assert.ok(text.includes('isolation: default_files=3 tagged_files=3 default_tests=2 tagged_tests=2'))
  assert.ok(text.includes('guards=24'))
  assert.ok(text.includes('passed=14 failed=0 exit=0 race=true'))
  assert.equal(parseRows(text).length, 14)
})
test('S08 期望通过数与包路径固定', () => {
  assert.equal(EXPECTED_PASSED, 14)
  assert.equal(PACKAGE_PATH, './internal/extension/kernel/capability/acquisition')
})
