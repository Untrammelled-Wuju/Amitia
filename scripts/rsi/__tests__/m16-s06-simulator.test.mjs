import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_SIMULATOR,
  FORBIDDEN_SOURCE,
  SENSITIVE_TARGETS,
  SOURCE_GUARDS,
  renderEvidence,
  validateSource
} from '../m16-s06-simulator.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('M16S06 退出码独占', () => assert.equal(EXIT_SIMULATOR, 185))
test('M16S06 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 6))
test('M16S06 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.ok(SOURCE_GUARDS.length >= 11)
  assert.equal(new Set(SOURCE_GUARDS).size, SOURCE_GUARDS.length)
})
test('M16S06 敏感目标三类固定', () => {
  assert.deepEqual(SENSITIVE_TARGETS, ['external_message', 'production_db', 'device_control'])
})
test('M16S06 反向守卫覆盖并发与持久化', () => {
  for (const forbidden of ['AutoMigrate', 'database/sql', 'net/http', 'os/exec', 'go func(', 'time.After']) {
    assert.ok(FORBIDDEN_SOURCE.includes(forbidden))
  }
})
test('M16S06 渲染包含 6 行证据', () => {
  const text = renderEvidence({ exit: 0, passed: 6 })
  assert.ok(text.startsWith('invocation=side-effect-simulator'))
  assert.ok(text.includes(`rows=6 guards=${SOURCE_GUARDS.length} goPassed=6`))
  assert.equal((text.match(/m16-s06 /g) ?? []).length, 6)
})
test('M16S06 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('sensitive targets blocked'))
  assert.ok(EVIDENCE_ROWS[3].includes('counters accurate'))
  assert.ok(EVIDENCE_ROWS[5].includes('empty effect type'))
})
