import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { tmpdir } from 'node:os'
import {
  EVIDENCE_ROWS,
  EXIT_EVOLUTION_STOP,
  SOURCE_GUARDS,
  SOURCE_FILE,
  renderEvidence,
  validateSource
} from '../m15-s11-stop.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

function damagedRoot(mutate) {
  const root = mkdtempSync(join(tmpdir(), 'm15-s11-'))
  mkdirSync(join(root, 'backend', 'internal', 'interaction'), { recursive: true })
  mkdirSync(join(root, 'backend', 'cmd', 'server'), { recursive: true })
  writeFileSync(join(root, SOURCE_FILE), mutate(readFileSync(resolve(repoRoot, SOURCE_FILE), 'utf8')))
  writeFileSync(join(root, 'backend', 'cmd', 'server', 'services.go'), 'package main\n')
  return root
}

test('S11 退出码独占', () => assert.equal(EXIT_EVOLUTION_STOP, 179))
test('S11 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 7))
test('S11 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S11 渲染前缀与计数', () => {
  const text = renderEvidence({ exit: 0, passed: 7, log: '' })
  assert.ok(text.includes('invocation=evolution-stop rows=7 guards=8 goPassed=7'))
  assert.equal((text.match(/m15-s11 /g) ?? []).length, 7)
})
test('S11 复用候选状态机时点名失败', () => {
  const root = damagedRoot((source) => `${source}\nfunc leak(state EvolutionState) EvolutionState { return state }\n`)
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('EvolutionState')))
  assert.ok(problems.some((problem) => problem.includes('不得复用')))
})
test('S11 缺少终态短路与守卫被拦截', () => {
  const root = damagedRoot((source) => source.replaceAll('StopStateTerminal(state)', 'state == StopStateStopped').replaceAll('ApplyStopSignal', 'applySignal'))
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('ApplyStopSignal')))
  assert.ok(problems.some((problem) => problem.includes('终态必须短路')))
})
