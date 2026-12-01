import { test } from 'node:test'
import assert from 'node:assert/strict'
import { repoRoot } from '../toolchain-preflight.mjs'
import { EVIDENCE_ROWS, EXIT_PROMOTION_ENTRY, GO_PASSED, MODE_WORDS, SOURCE_GUARDS, renderEvidence, validateSource } from '../m17-s06-entry.mjs'

test('M17S06 退出码独占', () => assert.equal(EXIT_PROMOTION_ENTRY, 198))

test('M17S06 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 7))

test('M17S06 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 12)
})

test('M17S06 闭集模式词固定', () => {
  assert.deepEqual(MODE_WORDS, ['core', 'plugin', '插件', 'auto', '自动'])
})

test('M17S06 渲染包含七行证据', () => {
  const text = renderEvidence({ exit: 0, passed: GO_PASSED })
  assert.ok(text.includes(`rows=7 guards=12 goPassed=${GO_PASSED}`))
  assert.ok(text.includes('-run TestM17C06 exit=0 passed=7'))
  assert.equal((text.match(/m17-s06 /g) ?? []).length, 7)
})
