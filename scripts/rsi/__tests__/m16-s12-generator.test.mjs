import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { repoRoot } from '../toolchain-preflight.mjs'
import {
  CASE_NAMES,
  EVIDENCE_ROWS,
  EXIT_GENERATOR,
  RUN_PATTERN,
  SOURCE_GUARDS,
  STRUCTURE_GUARDS,
  TEST_PREFIX,
  renderEvidence,
  validateCases,
  validateSource
} from '../m16-s12-generator.mjs'

function fixture(sourceMutator, testMutator = (body) => body) {
  const root = mkdtempSync(join(tmpdir(), 'm16-s12-'))
  mkdirSync(join(root, 'backend/internal/evaluation'), { recursive: true })
  mkdirSync(join(root, 'backend/cmd/server'), { recursive: true })
  const source = readFileSync(join(repoRoot, 'backend/internal/evaluation/generator.go'), 'utf8')
  const testBody = readFileSync(join(repoRoot, 'backend/internal/evaluation/m16_a_group_test.go'), 'utf8')
  writeFileSync(join(root, 'backend/internal/evaluation/generator.go'), sourceMutator(source))
  writeFileSync(join(root, 'backend/internal/evaluation/m16_a_group_test.go'), testMutator(testBody))
  writeFileSync(join(root, 'backend/cmd/server/services.go'), 'package server\n')
  return root
}

test('M16S12 退出码独占', () => assert.equal(EXIT_GENERATOR, 191))
test('M16S12 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 6))
test('M16S12 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.deepEqual(validateCases(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 11)
  assert.equal(STRUCTURE_GUARDS.length, 4)
  assert.equal(CASE_NAMES.length, 6)
  assert.ok(SOURCE_GUARDS.includes('Canonicalize'))
  assert.ok(SOURCE_GUARDS.includes('FreezeVerdict'))
})
test('M16S12 用例前缀统一', () => {
  assert.equal(TEST_PREFIX, 'TestM16AS12')
  assert.ok(RUN_PATTERN.startsWith('TestM16A'))
})
test('M16S12 渲染包含六行证据', () => {
  const text = renderEvidence({ exit: 0, passed: 6, failed: 0 })
  assert.ok(text.includes('rows=6 guards=21 goPassed=6'))
  assert.equal((text.match(/m16-s12 /g) ?? []).length, 6)
})
test('M16S12 缺 shuffle 被点名', () => {
  const root = fixture((body) => body.replace('rng.Shuffle(len(order)', 'rng.Perm(len(order)'))
  try {
    assert.ok(validateSource(root).some((item) => item.includes('rng.Shuffle')))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
test('M16S12 缺排序被点名', () => {
  const root = fixture((body) => body.replace('ordered[left].CaseID < ordered[right].CaseID', 'ordered[left].CaseID <= ordered[right].CaseID'))
  try {
    assert.ok(validateSource(root).some((item) => item.includes('ordered[left].CaseID')))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
test('M16S12 缺用例与断言被点名', () => {
  const root = fixture(
    (body) => body,
    (body) =>
      body
        .replace('func TestM16AS12CanonicalizeIdempotent(t *testing.T) {', 'func TestM16AS12CanonicalizeIdempotentX(t *testing.T) {')
        .replaceAll('first.Digest != second.Digest', 'first.Digest == second.Digest')
  )
  try {
    const problems = validateCases(root)
    assert.ok(problems.some((item) => item.includes('TestM16AS12CanonicalizeIdempotent')))
    assert.ok(problems.some((item) => item.includes('顺序不影响冻结摘要')))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
