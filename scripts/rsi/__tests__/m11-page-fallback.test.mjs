import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_PAGE_FALLBACK,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  WIRING_GUARDS,
  parseBoundary,
  parseFlutterOutput,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m11-s06-page-fallback.mjs'

const SOURCE = [
  'sha256.convert MobilePageFailureJournal',
  'this.verified = false',
  'widget.nativeBuilder(context)',
  'void _retry()',
  '_entries.removeAt(0)'
].join(' ')

const INVENTORY = { digest: true, localOnly: true, noGlobalRefresh: true, verifiedFalse: true, fallback: true, retry: true, bounded: true }

test('S06 退出码独占', () => assert.equal(EXIT_PAGE_FALLBACK, 128))
test('S06 用例数固定', () => assert.equal(EXPECTED_TESTS, 26))
test('S06 清单解析', () => assert.deepEqual(parseBoundary(SOURCE), INVENTORY))
test('S06 清单缺失即报', () => {
  assert.deepEqual(validateInventory(INVENTORY), [])
  assert.ok(validateInventory({ ...INVENTORY, digest: false }).some((problem) => problem.includes('digest')))
  assert.ok(validateInventory({ ...INVENTORY, localOnly: false }).some((problem) => problem.includes('not local')))
  assert.ok(validateInventory({ ...INVENTORY, noGlobalRefresh: false }).some((problem) => problem.includes('global runtime')))
  assert.ok(validateInventory({ ...INVENTORY, verifiedFalse: false }).some((problem) => problem.includes('verified')))
  assert.ok(validateInventory({ ...INVENTORY, fallback: false }).some((problem) => problem.includes('fallback')))
  assert.ok(validateInventory({ ...INVENTORY, retry: false }).some((problem) => problem.includes('retry')))
  assert.ok(validateInventory({ ...INVENTORY, bounded: false }).some((problem) => problem.includes('unbounded')))
})
test('S06 源码与接线守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(WIRING_GUARDS.length, 4)
})
test('S06 Flutter 输出解析', () => {
  assert.deepEqual(parseFlutterOutput('00:01 +26: All tests passed!'), { passed: 26, failed: 0 })
  assert.deepEqual(parseFlutterOutput('00:01 +21 -5: Some tests failed.'), { passed: 21, failed: 5 })
})
test('S06 渲染包含隔离与 12 行', () => {
  const text = renderEvidence(
    { tests: { passed: 26, failed: 0 }, analyzeExit: 0 },
    { digest: true, localOnly: true, noGlobalRefresh: true, bounded: true }
  )
  assert.ok(text.includes('isolation: digest=true local_only=true global_refresh=false bounded=true'))
  assert.ok(text.includes('guards=15'))
  assert.ok(text.includes('flutter passed=26 failed=0'))
  assert.ok(text.includes('production-surface routes=unchanged'))
  assert.equal((text.match(/m11-s06 /g) ?? []).length, 12)
})
test('S06 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 12)
  assert.ok(EVIDENCE_ROWS[0].includes('native'))
  assert.ok(EVIDENCE_ROWS[11].includes('slot schema'))
})
