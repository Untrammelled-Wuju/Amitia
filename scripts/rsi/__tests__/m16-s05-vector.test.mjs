import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { repoRoot } from '../toolchain-preflight.mjs'
import {
  CASE_NAMES,
  EVIDENCE_ROWS,
  EXIT_VECTOR,
  RUN_PATTERN,
  SOURCE_GUARDS,
  TEST_PREFIX,
  renderEvidence,
  validateCases,
  validateSource
} from '../m16-s05-vector.mjs'

function fixture(mutator) {
  const root = mkdtempSync(join(tmpdir(), 'm16-s05-'))
  mkdirSync(join(root, 'backend/internal/evaluation'), { recursive: true })
  mkdirSync(join(root, 'backend/cmd/server'), { recursive: true })
  const source = readFileSync(join(repoRoot, 'backend/internal/evaluation/vector.go'), 'utf8')
  const testBody = readFileSync(join(repoRoot, 'backend/internal/evaluation/m16_a_group_test.go'), 'utf8')
  writeFileSync(join(root, 'backend/internal/evaluation/vector.go'), mutator(source, testBody))
  writeFileSync(join(root, 'backend/internal/evaluation/m16_a_group_test.go'), testBody)
  writeFileSync(join(root, 'backend/cmd/server/services.go'), 'package server\n')
  return root
}

test('M16S05 退出码独占', () => assert.equal(EXIT_VECTOR, 184))
test('M16S05 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 11))
test('M16S05 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.deepEqual(validateCases(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 11)
  assert.equal(CASE_NAMES.length, 11)
})
test('M16S05 用例前缀统一', () => {
  assert.equal(TEST_PREFIX, 'TestM16AS05')
  assert.ok(RUN_PATTERN.startsWith('TestM16A'))
})
test('M16S05 渲染包含十一行证据', () => {
  const text = renderEvidence({ exit: 0, passed: 11, failed: 0 })
  assert.ok(text.includes('rows=11 guards=22 goPassed=11'))
  assert.equal((text.match(/m16-s05 /g) ?? []).length, 11)
})
test('M16S05 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('wilson zero success'))
  assert.ok(EVIDENCE_ROWS[8].includes('normalize rejects non finite'))
  assert.ok(EVIDENCE_ROWS[10].includes('interval validation'))
})
test('M16S05 缺守卫被点名', () => {
  const root = fixture((body) => body.replace('func WilsonInterval(', 'func wilsonEntry('))
  try {
    const problems = validateSource(root)
    assert.ok(problems.some((item) => item.includes('WilsonInterval')))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
test('M16S05 判定词禁入向量', () => {
  const root = fixture((body) => `${body}\nconst extraPassed = "Passed"\n`)
  try {
    assert.ok(validateSource(root).some((item) => item.includes('Passed')))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
test('M16S05 缺用例被点名', () => {
  const root = fixture((body, testBody) => body)
  try {
    const testPath = join(root, 'backend/internal/evaluation/m16_a_group_test.go')
    const stripped = readFileSync(testPath, 'utf8').replace('func TestM16AS05IntervalValidation(t *testing.T) {', 'func TestM16AS05IntervalValidationX(t *testing.T) {')
    writeFileSync(testPath, stripped)
    assert.ok(validateCases(root).some((item) => item.includes('TestM16AS05IntervalValidation')))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
