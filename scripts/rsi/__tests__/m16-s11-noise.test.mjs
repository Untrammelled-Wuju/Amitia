import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { repoRoot } from '../toolchain-preflight.mjs'
import {
  CASE_NAMES,
  EVIDENCE_ROWS,
  EXIT_NOISE,
  FORBIDDEN_TOKENS,
  RUN_PATTERN,
  SOURCE_GUARDS,
  TEST_PREFIX,
  renderEvidence,
  validateCases,
  validateSource
} from '../m16-s11-noise.mjs'

function fixture(sourceMutator, testMutator = (body) => body) {
  const root = mkdtempSync(join(tmpdir(), 'm16-s11-'))
  mkdirSync(join(root, 'backend/internal/evaluation'), { recursive: true })
  mkdirSync(join(root, 'backend/cmd/server'), { recursive: true })
  const source = readFileSync(join(repoRoot, 'backend/internal/evaluation/noise.go'), 'utf8')
  const testBody = readFileSync(join(repoRoot, 'backend/internal/evaluation/m16_a_group_test.go'), 'utf8')
  writeFileSync(join(root, 'backend/internal/evaluation/noise.go'), sourceMutator(source))
  writeFileSync(join(root, 'backend/internal/evaluation/m16_a_group_test.go'), testMutator(testBody))
  writeFileSync(join(root, 'backend/cmd/server/services.go'), 'package server\n')
  return root
}

test('M16S11 退出码独占', () => assert.equal(EXIT_NOISE, 190))
test('M16S11 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 5))
test('M16S11 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.deepEqual(validateCases(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 10)
  assert.equal(CASE_NAMES.length, 5)
  assert.ok(FORBIDDEN_TOKENS.includes('go func('))
  assert.ok(FORBIDDEN_TOKENS.includes('database/sql'))
})
test('M16S11 用例前缀统一', () => {
  assert.equal(TEST_PREFIX, 'TestM16AS11')
  assert.ok(RUN_PATTERN.startsWith('TestM16A'))
})
test('M16S11 渲染包含五行证据', () => {
  const text = renderEvidence({ exit: 0, passed: 5, failed: 0 })
  assert.ok(text.includes('rows=5 guards=17 goPassed=5'))
  assert.equal((text.match(/m16-s11 /g) ?? []).length, 5)
})
test('M16S11 缺不确定结论被点名', () => {
  const root = fixture((body) => body.replaceAll('PairedInconclusive', 'PairedUnknown'))
  try {
    assert.ok(validateSource(root).some((item) => item.includes('PairedInconclusive')))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
test('M16S11 缺差值比较被点名', () => {
  const root = fixture((body) => body.replace('math.Abs(delta.Point) < mde', 'math.Abs(delta.Point) <= mde'))
  try {
    assert.ok(validateSource(root).some((item) => item.includes('最小可检测效应')))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
test('M16S11 缺断言被点名', () => {
  const root = fixture(
    (body) => body,
    (body) => body.replace('verdict.Status != PairedInconclusive', 'verdict.Status != PairedPassed')
  )
  try {
    assert.ok(validateCases(root).some((item) => item.includes('不确定')))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
