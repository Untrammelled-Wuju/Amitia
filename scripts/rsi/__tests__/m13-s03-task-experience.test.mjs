import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_TASK_EXPERIENCE, SOURCE_GUARDS, renderEvidence, validateSource } from '../m13-s03-task-experience.mjs'

test('S03 退出码独占', () => assert.equal(EXIT_TASK_EXPERIENCE, 150))
test('S03 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 11))
test('S03 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('S03 渲染包含 11 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 11 })
  assert.ok(text.includes('rows=11 guards=16 goPassed=11'))
  assert.equal((text.match(/m13-s03 /g) ?? []).length, 11)
})
test('S03 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('succeeded experience'))
  assert.ok(EVIDENCE_ROWS[2].includes('non terminal record yields nothing'))
  assert.ok(EVIDENCE_ROWS[6].includes('keeps original ref'))
  assert.ok(EVIDENCE_ROWS[10].includes('wrapped with cause'))
})
