import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { tmpdir } from 'node:os'
import {
  BANNED_TOKENS,
  CASE_NAMES,
  EVIDENCE_ROWS,
  EXIT_SCENARIO_MAP,
  SERVER_FILE,
  SOURCE_FILE,
  SOURCE_GUARDS,
  SURFACE_LITERALS,
  TEST_FILE,
  parseSurfaceOrder,
  renderEvidence,
  validateCases,
  validateSource
} from '../m18-s07-scenarios.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

function damagedRoot(mutate = {}) {
  const root = mkdtempSync(join(tmpdir(), 'm18-s07-'))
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

test('M18S07 退出码独占', () => assert.equal(EXIT_SCENARIO_MAP, 210))

test('M18S07 证据行与守卫计数固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 6)
  assert.equal(CASE_NAMES.length, EVIDENCE_ROWS.length)
  assert.equal(SOURCE_GUARDS.length, 9)
  assert.equal(SURFACE_LITERALS.length, 7)
  assert.equal(BANNED_TOKENS.length, 3)
  assert.deepEqual(validateCases(repoRoot), [])
})

test('M18S07 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('M18S07 Surface 闭集顺序固定', () => {
  const body = readFileSync(resolve(repoRoot, SOURCE_FILE), 'utf8')
  assert.deepEqual(parseSurfaceOrder(body), SURFACE_LITERALS.map(([name]) => name))
})

test('M18S07 渲染前缀与计数', () => {
  const text = renderEvidence({ exit: 0, passed: 6, total: 18, failed: 0 })
  assert.ok(text.includes('rows=6 guards=15 goPassed=6 failed=0'))
  assert.equal((text.match(/m18-s07 /g) ?? []).length, 6)
  assert.ok(text.includes('-run TestM18C exit=0 scoped=6 total=18'))
})

test('M18S07 产出 PASS 的结构通路被拦截', () => {
  const root = damagedRoot({
    [SOURCE_FILE]: (body) => `${body}\nconst spareScenarioPassed meta.StepStatus = meta.StatusPassed\n`
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('出现 StatusPassed')))
})

test('M18S07 Surface 闭集漂移被点名', () => {
  const root = damagedRoot({
    [SOURCE_FILE]: (body) => body.replace('= "fault"', '= "fatal"').replace('\tSurfaceFlutter,\n', '')
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('Surface 闭集缺少 SurfaceFault="fault"')))
  assert.ok(problems.some((problem) => problem.includes('SurfaceOrder 必须固定为')))
})

test('M18S07 缺证据 BLOCKED 语义与用例缺失被点名', () => {
  const root = damagedRoot({
    [SOURCE_FILE]: (body) => body.replace('ScenarioBlocked meta.StepStatus = meta.StatusBlocked', 'ScenarioBlocked meta.StepStatus = "PASSED"'),
    [TEST_FILE]: (body) => body.replace('func TestM18CS07NeverPassed(t *testing.T) {', 'func spareM18CS07NeverPassed(t *testing.T) {')
  })
  const problems = [...validateSource(root), ...validateCases(root)]
  assert.ok(problems.some((problem) => problem.includes('缺少守卫 meta.StatusBlocked')))
  assert.ok(problems.some((problem) => problem.includes('缺少用例 TestM18CS07NeverPassed')))
})
