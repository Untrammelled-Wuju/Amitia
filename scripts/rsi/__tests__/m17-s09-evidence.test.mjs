import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { EVIDENCE_ROWS, EXIT_PROMOTION_EVIDENCE, GO_PASSED, SOURCE_GUARDS, renderEvidence, validateSource } from '../m17-s09-evidence.mjs'

test('M17S09 退出码独占', () => assert.equal(EXIT_PROMOTION_EVIDENCE, 201))

test('M17S09 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 7))

test('M17S09 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 14)
})

test('M17S09 渲染包含七行证据', () => {
  const text = renderEvidence({ exit: 0, passed: GO_PASSED })
  assert.ok(text.includes(`rows=7 guards=14 goPassed=${GO_PASSED}`))
  assert.ok(text.includes('-run TestM17C09 exit=0 passed=7'))
  assert.equal((text.match(/m17-s09 /g) ?? []).length, 7)
})
