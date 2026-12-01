import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { tmpdir } from 'node:os'
import {
  CASE_NAMES,
  EVIDENCE_ROWS,
  EXIT_GAP_BUDGET,
  SERVER_FILE,
  SOURCE_FILE,
  SOURCE_GUARDS,
  TEST_FILE,
  renderEvidence,
  validateCases,
  validateSource
} from '../m18-s05-gap.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

function damagedRoot(mutate = {}) {
  const root = mkdtempSync(join(tmpdir(), 'm18-s05-'))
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

test('M18S05 退出码独占', () => assert.equal(EXIT_GAP_BUDGET, 208))

test('M18S05 证据行与守卫计数固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 6)
  assert.equal(CASE_NAMES.length, EVIDENCE_ROWS.length)
  assert.equal(SOURCE_GUARDS.length, 10)
  assert.deepEqual(validateCases(repoRoot), [])
})

test('M18S05 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('M18S05 渲染前缀与计数', () => {
  const text = renderEvidence({ exit: 0, passed: 6, total: 18, failed: 0 })
  assert.ok(text.includes('rows=6 guards=16 goPassed=6 failed=0'))
  assert.equal((text.match(/m18-s05 /g) ?? []).length, 6)
  assert.ok(text.includes('-run TestM18C exit=0 scoped=6 total=18'))
})

test('M18S05 构建标签漂移被点名', () => {
  const root = damagedRoot({ [SOURCE_FILE]: (body) => body.replace('//go:build rsi_meta', '//go:build rsi_other') })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('rsi_meta 构建标签')))
})

test('M18S05 守卫与零成本语义漂移被点名', () => {
  const root = damagedRoot({
    [SOURCE_FILE]: (body) =>
      body
        .replace('func ScanGapWithinScope(', 'func scanGapWithinScope(')
        .replace('return 0, ErrGapCostZero', 'return math.Inf(1), nil')
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('缺少守卫 ScanGapWithinScope')))
  assert.ok(problems.some((problem) => problem.includes('不得返回无穷大')))
  assert.ok(problems.some((problem) => problem.includes('ErrGapCostZero')))
})

test('M18S05 越界 import 与生产装配被拦截', () => {
  const root = damagedRoot({
    [SOURCE_FILE]: (body) =>
      `${body.replace('import (', 'import (\n\t"net/http"')}\nvar spare = services.Scanner{}\n`
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('不得 import net/http')))
  assert.ok(problems.some((problem) => problem.includes('不得包含 services.')))
})

test('M18S05 用例缺失与 services.go 引用被点名', () => {
  const root = damagedRoot({
    [TEST_FILE]: (body) => body.replace('func TestM18CS05ZeroCostRejected(t *testing.T) {', 'func spareM18CS05ZeroCost(t *testing.T) {')
  })
  writeFileSync(join(root, SERVER_FILE), 'package main\n\nvar spare = meta.CostSample{}\n')
  const problems = [...validateSource(root), ...validateCases(root)]
  assert.ok(problems.some((problem) => problem.includes('缺少用例 TestM18CS05ZeroCostRejected')))
  assert.ok(problems.some((problem) => problem.includes('services.go 不得引用 meta.')))
})
