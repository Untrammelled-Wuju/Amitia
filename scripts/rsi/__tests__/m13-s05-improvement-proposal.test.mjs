import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_IMPROVEMENT_PROPOSAL, SOURCE_GUARDS, renderEvidence, validateSource } from '../m13-s05-improvement-proposal.mjs'

test('S05 退出码独占', () => assert.equal(EXIT_IMPROVEMENT_PROPOSAL, 151))
test('S05 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 14))
test('S05 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 11)
})
test('S05 渲染包含 14 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 14 })
  assert.ok(text.includes('rows=14 guards=19 goPassed=14'))
  assert.equal((text.match(/m13-s05 /g) ?? []).length, 14)
})
test('S05 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('carries evidence refs'))
  assert.ok(EVIDENCE_ROWS[1].includes('fabricated evidence ref rejected'))
  assert.ok(EVIDENCE_ROWS[5].includes('merge keeps proposals'))
  assert.ok(EVIDENCE_ROWS[13].includes('executable filter'))
})
