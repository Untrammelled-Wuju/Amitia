import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { tmpdir } from 'node:os'
import {
  EVIDENCE_ROWS,
  EXIT_EVOLUTION_BUDGET,
  SOURCE_GUARDS,
  SOURCE_FILE,
  renderEvidence,
  validateSource
} from '../m15-s06-budget.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

function pristineSource() {
  return readFileSync(resolve(repoRoot, SOURCE_FILE), 'utf8')
}

function damagedRoot(mutate) {
  const root = mkdtempSync(join(tmpdir(), 'm15-s06-'))
  mkdirSync(join(root, 'backend', 'internal', 'interaction'), { recursive: true })
  mkdirSync(join(root, 'backend', 'cmd', 'server'), { recursive: true })
  writeFileSync(join(root, SOURCE_FILE), mutate(pristineSource()))
  writeFileSync(join(root, 'backend', 'cmd', 'server', 'services.go'), 'package main\n')
  return root
}

test('S06 退出码独占', () => assert.equal(EXIT_EVOLUTION_BUDGET, 174))
test('S06 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 8))
test('S06 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 9)
})
test('S06 渲染前缀与计数', () => {
  const text = renderEvidence({ exit: 0, passed: 8, log: '' })
  assert.ok(text.includes('invocation=evolution-budget rows=8 guards=9 goPassed=8'))
  assert.ok(text.includes('go test -tags rsi_evolve ./internal/interaction exit=0'))
  assert.equal((text.match(/m15-s06 /g) ?? []).length, 8)
})
test('S06 缺少守卫时点名失败', () => {
  const root = damagedRoot((source) => source.replaceAll('DecideEvolutionBudgetStop', 'decideStop'))
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('DecideEvolutionBudgetStop')))
  assert.ok(problems.some((problem) => problem.includes('进化预算缺少守卫')))
})
test('S06 禁止符号与构建标签缺失被拦截', () => {
  const root = damagedRoot((source) => `package interaction\n${source.replace('//go:build rsi_evolve\n\n', '')}\ngo func() {}\n`)
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('构建标签')))
  assert.ok(problems.some((problem) => problem.includes('go func(')))
  assert.ok(problems.some((problem) => problem.includes('不得包含')))
})
