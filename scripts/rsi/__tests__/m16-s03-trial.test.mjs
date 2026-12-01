import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_TRIAL, FORBIDDEN_SOURCE, SOURCE_GUARDS, renderEvidence, validateSource } from '../m16-s03-trial.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('M16S03 退出码独占', () => assert.equal(EXIT_TRIAL, 182))
test('M16S03 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 9))
test('M16S03 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.ok(SOURCE_GUARDS.length >= 12)
  assert.equal(new Set(SOURCE_GUARDS).size, SOURCE_GUARDS.length)
})
test('M16S03 反向守卫覆盖并发与持久化', () => {
  for (const forbidden of ['AutoMigrate', 'database/sql', 'net/http', 'os/exec', 'go func(', 'time.After']) {
    assert.ok(FORBIDDEN_SOURCE.includes(forbidden))
  }
})
test('M16S03 渲染包含 9 行证据', () => {
  const text = renderEvidence({ exit: 0, passed: 9 })
  assert.ok(text.startsWith('invocation=trial-pairing'))
  assert.ok(text.includes(`rows=9 guards=${SOURCE_GUARDS.length} goPassed=9`))
  assert.equal((text.match(/m16-s03 /g) ?? []).length, 9)
})
test('M16S03 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('trial id deterministic'))
  assert.ok(EVIDENCE_ROWS[5].includes('paired trial accepts equal conditions'))
  assert.ok(EVIDENCE_ROWS[8].includes('trial result delta'))
})
