import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { tmpdir } from 'node:os'
import {
  CASE_NAMES,
  EVIDENCE_ROWS,
  EXIT_SWITCH,
  FORBIDDEN_TOKENS,
  SERVER_FILE,
  SOURCE_FILES,
  SOURCE_GUARDS,
  renderEvidence,
  validateSource
} from '../m17-s03-switch.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

function damagedRoot(mutate = {}) {
  const root = mkdtempSync(join(tmpdir(), 'm17-s03-'))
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

test('M17S03 退出码独占', () => assert.equal(EXIT_SWITCH, 195))

test('M17S03 用例行数固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 9)
  assert.equal(CASE_NAMES.length, EVIDENCE_ROWS.length)
  assert.equal(SOURCE_GUARDS.length, 9)
})

test('M17S03 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('M17S03 渲染前缀与计数', () => {
  const text = renderEvidence({ exit: 0, passed: 9, total: 24, failed: 0 })
  assert.ok(text.includes('rows=9 guards=18 goPassed=9 failed=0'))
  assert.equal((text.match(/m17-s03 /g) ?? []).length, 9)
  assert.ok(text.includes('-run TestM17B exit=0 scoped=9 total=24'))
})

test('M17S03 禁止令牌覆盖持久化网络协程与外部熔断', () => {
  assert.equal(FORBIDDEN_TOKENS.length, 5)
  for (const token of ['AutoMigrate', 'database/sql', 'net/http', 'go func(', 'trusted_service']) {
    assert.ok(FORBIDDEN_TOKENS.includes(token))
  }
})

test('M17S03 持久化与外部熔断注入被点名', () => {
  const root = damagedRoot({
    'backend/internal/promotion/lifecycle/champion.go': (body) => `${body}\nvar autoMigrate = "AutoMigrate"\nvar fs = "database/sql"\nvar svc = "trusted_service/x"\n`
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('champion.go') && problem.includes('AutoMigrate')))
  assert.ok(problems.some((problem) => problem.includes('champion.go') && problem.includes('database/sql')))
  assert.ok(problems.some((problem) => problem.includes('champion.go') && problem.includes('trusted_service')))
})

test('M17S03 构建标签与提交签名被拦截', () => {
  const root = damagedRoot({
    'backend/internal/promotion/lifecycle/champion.go': (body) =>
      body
        .replace('//go:build rsi_promote', '//go:build ignore')
        .replace('func (t *ChampionTable) CommitChampion(expectedRevision uint64, next core.Champion) error', 'func (t *ChampionTable) CommitChampion(next core.Champion) error')
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('rsi_promote')))
  assert.ok(problems.some((problem) => problem.includes('CommitChampion 签名被改动')))
})

test('M17S03 守卫缺失与用例缺失被点名', () => {
  const root = damagedRoot({
    'backend/internal/promotion/lifecycle/champion.go': (body) => body.replaceAll('ChampionSnapshotDigest', 'snapshotDigest'),
    'backend/internal/promotion/lifecycle/m17_b_group_test.go': (body) =>
      body.replace('func TestM17BS03ConcurrentSingleWinner(t *testing.T) {', 'func spareM17BS03(t *testing.T) {')
  })
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('ChampionSnapshotDigest')))
  assert.ok(problems.some((problem) => problem.includes('缺少用例 TestM17BS03ConcurrentSingleWinner')))
})

test('M17S03 生产装配引用被拦截', () => {
  const root = damagedRoot()
  writeFileSync(join(root, SERVER_FILE), 'package main\n\nvar table = promotion.NewChampionTable()\n')
  const problems = validateSource(root)
  assert.ok(problems.some((problem) => problem.includes('services.go 不得引用 promotion')))
})
