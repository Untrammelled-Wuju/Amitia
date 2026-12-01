import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_RUNNER,
  FORBIDDEN_SOURCE,
  SOURCE_GUARDS,
  renderEvidence,
  validateSource
} from '../m16-s10-runner.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('M16S10 退出码独占', () => assert.equal(EXIT_RUNNER, 189))
test('M16S10 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 7))
test('M16S10 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.ok(SOURCE_GUARDS.length >= 10)
  assert.equal(new Set(SOURCE_GUARDS).size, SOURCE_GUARDS.length)
})
test('M16S10 反向守卫禁止并发与延迟唤醒', () => {
  for (const forbidden of ['go func(', 'time.After', 'sync.WaitGroup', 'errgroup']) {
    assert.ok(FORBIDDEN_SOURCE.includes(forbidden))
  }
  for (const forbidden of ['AutoMigrate', 'database/sql', 'net/http', 'os/exec']) {
    assert.ok(FORBIDDEN_SOURCE.includes(forbidden))
  }
})
test('M16S10 渲染包含 7 行证据', () => {
  const text = renderEvidence({ exit: 0, passed: 7 })
  assert.ok(text.startsWith('invocation=isolated-runner'))
  assert.ok(text.includes(`rows=7 guards=${SOURCE_GUARDS.length} goPassed=7`))
  assert.equal((text.match(/m16-s10 /g) ?? []).length, 7)
})
test('M16S10 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('serially'))
  assert.ok(EVIDENCE_ROWS[3].includes('budget exhaustion'))
  assert.ok(EVIDENCE_ROWS[6].includes('invalid input'))
})
