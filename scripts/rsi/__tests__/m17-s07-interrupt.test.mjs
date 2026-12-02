import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { tmpdir } from 'node:os'
import {
  CASE_NAMES,
  EVIDENCE_ROWS,
  EXIT_INTERRUPT,
  FORBIDDEN_TOKENS,
  SERVER_FILE,
  SOURCE_FILES,
  SOURCE_GUARDS,
  renderEvidence,
  validateSource
} from '../m17-s07-interrupt.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const INTERRUPT = 'backend/internal/promotion/lifecycle/interrupt.go'
const TEST_FILE = 'backend/internal/promotion/lifecycle/m17_b_group_test.go'

function damagedRoot(mutate = {}) {
  const root = mkdtempSync(join(tmpdir(), 'm17-s07-'))
  mkdirSync(join(root, 'backend', 'internal', 'promotion', 'lifecycle'), { recursive: true })
  mkdirSync(join(root, 'backend', 'cmd', 'server'), { recursive: true })
  for (const file of SOURCE_FILES) {
    writeFileSync(join(root, file), readFileSync(resolve(repoRoot, file), 'utf8'))
  }
  for (const [file, mutateBody] of Object.entries(mutate)) {
    writeFileSync(join(root, file), mutateBody(readFileSync(resolve(repoRoot, file), 'utf8')))
  }
  writeFileSync(join(root, SERVER_FILE), 'package main\n')
  return root
}

test('M17S07 退出码独占', () => assert.equal(EXIT_INTERRUPT, 199))

test('M17S07 用例行数固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 9)
  assert.equal(CASE_NAMES.length, EVIDENCE_ROWS.length)
  assert.equal(SOURCE_GUARDS.length, 12)
})

test('M17S07 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('M17S07 渲染前缀与计数', () => {
  const text = renderEvidence({ exit: 0, passed: 9, total: 24, failed: 0 })
  assert.ok(text.includes('rows=9 guards=21 goPassed=9 failed=0'))
  assert.equal((text.match(/m17-s07 /g) ?? []).length, 9)
  assert.ok(text.includes('-run TestM17B exit=0 scoped=9 total=24'))
})

test('M17S07 五类事件守卫齐全', () => {
  for (const guard of ['EventPublishInterrupted', 'EventPluginCrash', 'EventVersionConflict', 'EventUnknownSideEffect', 'EventUndoDuringCommit']) {
    assert.ok(SOURCE_GUARDS.includes(guard))
  }
  assert.equal(FORBIDDEN_TOKENS.length, 5)
})

test('M17S07 重放签名与未知副作用错误被拦截', () => {
  const root = damagedRoot({
    [INTERRUPT]: (body) =>
      body
        .replace('func ReplayInterrupt(script []Event, start core.State) (core.State, core.Evidence, error)', 'func ReplayInterrupt(script []Event) (core.State, core.Evidence, error)')
        .replaceAll('ErrLifecycleSideEffect', 'errUnknown')
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('ReplayInterrupt 签名被改动')))
  assert.ok(problems.some((problem) => problem.includes('未知副作用必须返回明确错误')))
})

test('M17S07 事件守卫缺失与人工动作丢失被点名', () => {
  const root = damagedRoot({
    [INTERRUPT]: (body) => body.replaceAll('EventUndoDuringCommit', 'EventUndo').replaceAll('ActionManual', 'ActionHold')
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('EventUndoDuringCommit')))
  assert.ok(problems.some((problem) => problem.includes('ActionManual')))
})

test('M17S07 外部熔断依赖与生产装配被拦截', () => {
  const root = damagedRoot({
    [INTERRUPT]: (body) => `${body}\nvar breaker = "internal/trusted_service/breaker"\n`
  })
  writeFileSync(join(root, SERVER_FILE), 'package main\n\nvar replay = promotion.ReplayInterrupt\n')
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('trusted_service')))
  assert.ok(problems.some((problem) => problem.includes('services.go 不得引用 promotion.')))
})

test('M17S07 用例缺失被点名', () => {
  const root = damagedRoot({
    [TEST_FILE]: (body) => body.replace('func TestM17BS07ScriptSequence(t *testing.T) {', 'func spareM17BS07(t *testing.T) {')
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('缺少用例 TestM17BS07ScriptSequence')))
})
