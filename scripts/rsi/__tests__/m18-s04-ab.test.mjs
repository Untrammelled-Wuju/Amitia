import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_AB_EXPERIMENT,
  FORBIDDEN_SOURCE,
  REQUIRED_VERDICT_SYMBOLS,
  SOURCE_FILES,
  SOURCE_GUARDS,
  renderEvidence,
  validateSource
} from '../m18-s04-ab.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('M18S04 退出码独占', () => assert.equal(EXIT_AB_EXPERIMENT, 207))
test('M18S04 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 12))
test('M18S04 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.ok(SOURCE_GUARDS.length >= 14)
  assert.equal(new Set(SOURCE_GUARDS).size, SOURCE_GUARDS.length)
  assert.equal(SOURCE_FILES.length, 2)
})
test('M18S04 结论符号覆盖四态', () => {
  assert.deepEqual(REQUIRED_VERDICT_SYMBOLS, [
    'meta.VerdictProven',
    'meta.VerdictNotProven',
    'meta.VerdictNoGain',
    'meta.VerdictInconclusive'
  ])
})
test('M18S04 反向守卫覆盖持久化与并发', () => {
  for (const forbidden of ['AutoMigrate', 'database/sql', 'net/http', 'go func(', 'time.After', 'internal/evaluation']) {
    assert.ok(FORBIDDEN_SOURCE.includes(forbidden))
  }
})
test('M18S04 渲染包含 12 行证据', () => {
  const text = renderEvidence({ exit: 0, passed: 12 })
  assert.ok(text.startsWith('invocation=meta-ab-experiment'))
  assert.ok(text.includes(`rows=12 guards=${SOURCE_GUARDS.length} goPassed=12`))
  assert.equal((text.match(/m18-s04 /g) ?? []).length, 12)
})
test('M18S04 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('unseen task set'))
  assert.ok(EVIDENCE_ROWS[1].includes('budget hash'))
  assert.ok(EVIDENCE_ROWS[4].includes('inconclusive'))
  assert.ok(EVIDENCE_ROWS[11].includes('stagnation'))
})
