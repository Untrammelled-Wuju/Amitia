import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_TASK_DEDUPE, SOURCE_GUARDS, renderEvidence, validateSource } from '../m14-s09-task-dedupe.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('S09 退出码独占', () => assert.equal(EXIT_TASK_DEDUPE, 166))
test('S09 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 5))
test('S09 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('S09 渲染包含 5 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 5 })
  assert.ok(text.includes('rows=5 guards=16 goPassed=5'))
  assert.equal((text.match(/m14-s09 /g) ?? []).length, 5)
})
test('S09 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('same stage triple'))
  assert.ok(EVIDENCE_ROWS[1].includes('new operation'))
  assert.ok(EVIDENCE_ROWS[2].includes('new fingerprint'))
  assert.ok(EVIDENCE_ROWS[3].includes('concurrent submissions'))
  assert.ok(EVIDENCE_ROWS[4].includes('without queueing'))
})
