import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { tmpdir } from 'node:os'
import {
  BANNED_VERDICT_WORDS,
  BUILD_SIGNATURE,
  CASE_NAMES,
  EVIDENCE_ROWS,
  EXIT_SCALE_MATRIX,
  PHASE_LIST,
  SERVER_FILE,
  SOURCE_FILE,
  SOURCE_GUARDS,
  TEST_FILE,
  TIER_LIST,
  renderEvidence,
  validateCases,
  validateSource
} from '../m18-s06-scale.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

function damagedRoot(mutate = {}) {
  const root = mkdtempSync(join(tmpdir(), 'm18-s06-'))
  mkdirSync(join(root, 'backend', 'internal', 'meta', 'accept'), { recursive: true })
  mkdirSync(join(root, 'backend', 'cmd', 'server'), { recursive: true })
  for (const file of [SOURCE_FILE, TEST_FILE]) {
    writeFileSync(join(root, file), readFileSync(resolve(repoRoot, file), 'utf8'))
  }
  for (const [file, mutateBody] of Object.entries(mutate)) {
    writeFileSync(join(root, file), mutateBody(readFileSync(resolve(repoRoot, file), 'utf8')))
  }
  writeFileSync(join(root, SERVER_FILE), 'package main\n')
  return root
}

test('M18S06 退出码独占', () => assert.equal(EXIT_SCALE_MATRIX, 209))

test('M18S06 证据行与守卫计数固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 6)
  assert.equal(CASE_NAMES.length, EVIDENCE_ROWS.length)
  assert.equal(SOURCE_GUARDS.length, 12)
  assert.ok(PHASE_LIST.includes('PhaseConcurrent'))
  assert.ok(TIER_LIST.includes('Tier2000'))
  assert.deepEqual(validateCases(repoRoot), [])
})

test('M18S06 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('M18S06 渲染前缀与计数', () => {
  const text = renderEvidence({ exit: 0, passed: 6, total: 18, failed: 0 })
  assert.ok(text.includes('rows=6 guards=18 goPassed=6 failed=0'))
  assert.equal((text.match(/m18-s06 /g) ?? []).length, 6)
  assert.ok(text.includes('-run TestM18C exit=0 scoped=6 total=18'))
})

test('M18S06 规模档次与阶段漂移被点名', () => {
  const root = damagedRoot({
    [SOURCE_FILE]: (body) =>
      body
        .replace('ScaleTiers = []ScaleTier{Tier100, Tier500, Tier1000, Tier2000}', 'ScaleTiers = []ScaleTier{Tier100, Tier500, Tier1000}')
        .replace('ScalePhases = []ScalePhase{PhaseInstalled, PhaseEnabled, PhaseActivated, PhaseConcurrent}', 'ScalePhases = []ScalePhase{PhaseInstalled, PhaseEnabled, PhaseActivated}')
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('规模档次必须固定为 100/500/1000/2000')))
  assert.ok(problems.some((problem) => problem.includes('规模阶段必须固定为 installed/enabled/activated/concurrent')))
})

test('M18S06 只采集却判通过被拦截', () => {
  assert.equal(BANNED_VERDICT_WORDS.length, 5)
  const root = damagedRoot({
    [SOURCE_FILE]: (body) => body.replace('\tDigest        string\n', '\tDigest        string\n\tPassed        bool\n\tVerdict       string\n')
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('不得出现判定字段 Passed')))
  assert.ok(problems.some((problem) => problem.includes('不得出现判定字段 Verdict')))
})

test('M18S06 签名与摘要来源漂移被点名', () => {
  const root = damagedRoot({
    [SOURCE_FILE]: (body) =>
      body
        .replace(BUILD_SIGNATURE, 'func BuildScaleMatrix(seed string) ([]Row, error)')
        .replaceAll('meta.MetaDigest', 'spareDigest')
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('BuildScaleMatrix 签名被改动')))
  assert.ok(problems.some((problem) => problem.includes('meta.MetaDigest')))
})

test('M18S06 用例缺失与 services.go 引用被点名', () => {
  const root = damagedRoot({
    [TEST_FILE]: (body) => body.replace('func TestM18CS06NoVerdictFields(t *testing.T) {', 'func spareM18CS06NoVerdict(t *testing.T) {')
  })
  writeFileSync(join(root, SERVER_FILE), 'package main\n\nvar spare = meta.CostSample{}\n')
  const problems = [...validateSource(root), ...validateCases(root)]
  assert.ok(problems.some((problem) => problem.includes('缺少用例 TestM18CS06NoVerdictFields')))
  assert.ok(problems.some((problem) => problem.includes('services.go 不得引用 meta.')))
})
