import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_PROVIDER,
  SOURCE_GUARDS,
  collectPassed,
  missingRows,
  renderEvidence,
  validateSource
} from '../m17-s10-provider-canary.mjs'

test('M17S10 退出码独占', () => assert.equal(EXIT_PROVIDER, 202))

test('M17S10 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 8)
  assert.equal(new Set(EVIDENCE_ROWS).size, 8)
})

test('M17S10 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})

test('M17S10 渲染包含 8 行前缀', () => {
  const text = renderEvidence({ exit: 0, passed: 8 })
  assert.ok(text.includes('rows=8 guards=8 goPassed=8'))
  assert.equal((text.match(/m17-s10 /g) ?? []).length, 8)
})

test('M17S10 缺失用例可被点名', () => {
  const log = '    --- PASS: TestM17AS10Provider/assign_deterministic (0.00s)\n'
  assert.equal(collectPassed(log).size, 1)
  assert.equal(missingRows(log).length, 7)
  const text = renderEvidence({ exit: 1, passed: 1 }, missingRows(log))
  assert.ok(text.includes('m17-s10 rules_reject_duplicate_provider passed=false'))
})

test('M17S10 不接受错组用例', () => {
  assert.equal(missingRows('--- PASS: TestM17AS01Decision/rejects_missing_approval (0.00s)').length, 8)
})
