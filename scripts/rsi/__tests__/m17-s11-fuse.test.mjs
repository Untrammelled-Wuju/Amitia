import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { tmpdir } from 'node:os'
import {
  CASE_NAMES,
  EVIDENCE_ROWS,
  EXIT_FUSE,
  FORBIDDEN_TOKENS,
  SERVER_FILE,
  SOURCE_FILES,
  SOURCE_GUARDS,
  renderEvidence,
  validateSource
} from '../m17-s11-fuse.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const FUSE = 'backend/internal/promotion/lifecycle/fuse.go'

function damagedRoot(mutate = {}) {
  const root = mkdtempSync(join(tmpdir(), 'm17-s11-'))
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

test('M17S11 退出码独占', () => assert.equal(EXIT_FUSE, 203))

test('M17S11 用例行数固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 6)
  assert.equal(CASE_NAMES.length, EVIDENCE_ROWS.length)
  assert.equal(SOURCE_GUARDS.length, 11)
})

test('M17S11 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('M17S11 渲染前缀与计数', () => {
  const text = renderEvidence({ exit: 0, passed: 6, total: 24, failed: 0 })
  assert.ok(text.includes('rows=6 guards=17 goPassed=6 failed=0'))
  assert.equal((text.match(/m17-s11 /g) ?? []).length, 6)
  assert.ok(text.includes('-run TestM17B exit=0 scoped=6 total=24'))
})

test('M17S11 无保底原因为冻结字面量', () => {
  assert.equal(FORBIDDEN_TOKENS.length, 5)
  const body = readFileSync(resolve(repoRoot, FUSE), 'utf8')
  assert.ok(body.includes('"no_fallback_provider"'))
})

test('M17S11 熔断策略绑定冻结错误与 Fuser 契约', () => {
  const root = damagedRoot({
    [FUSE]: (body) =>
      body
        .replace('"no_fallback_provider"', '"no_fallback"')
        .replace('var _ core.Fuser = (*BreakerTable)(nil)', 'var _ = BreakerTable{}')
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('no_fallback_provider')))
  assert.ok(problems.some((problem) => problem.includes('core.Fuser')))
})

test('M17S11 复用外部熔断器被拦截', () => {
  const root = damagedRoot({
    [FUSE]: (body) => `${body}\nvar scoped = trusted_service.Breaker{}\n`
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('熔断表不得复用 trusted_service 熔断器') || problem.includes('trusted_service')))
})

test('M17S11 决策签名与用例缺失被点名', () => {
  const root = damagedRoot({
    [FUSE]: (body) => body.replace('func DecideFuse(policy FusePolicy, observations []core.Observation, hasFallback bool) (FuseDecision, error)', 'func DecideFuse(policy FusePolicy, observations []core.Observation) (FuseDecision, error)'),
    'backend/internal/promotion/lifecycle/m17_b_group_test.go': (body) =>
      body.replace('func TestM17BS11PolicyRejected(t *testing.T) {', 'func spareM17BS11(t *testing.T) {')
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('DecideFuse 签名被改动')))
  assert.ok(problems.some((problem) => problem.includes('缺少用例 TestM17BS11PolicyRejected')))
})
