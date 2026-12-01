import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS, EXIT_RUNTIME_LOCK, EXPECTED_TESTS, SOURCE_GUARDS,
  parseFlutterOutput, parseLock, renderEvidence, validateInventory, validateSource
} from '../m11-s12-runtime-lock.mjs'

const SOURCE = "MobileRuntimeBuildInputs MobileRuntimeBuildVerdict expectedApplicationId supportedAbis = <String>['arm64-v8a'] minimumSdk = 24 expectedApplicationId = 'com.amitia.amitia_app' runtime commit is unsigned mismatches runtime_commit_mismatch assertSameOrigin"
const INVENTORY = { singleAbi: true, minSdk: true, appId: true, commit: true, signature: true, mismatches: true }

test('S12 退出码独占', () => assert.equal(EXIT_RUNTIME_LOCK, 134))
test('S12 用例数固定', () => assert.equal(EXPECTED_TESTS, 12))
test('S12 清单解析', () => assert.deepEqual(parseLock(SOURCE), INVENTORY))
test('S12 清单缺失即报', () => {
  assert.deepEqual(validateInventory(INVENTORY), [])
  assert.ok(validateInventory({ ...INVENTORY, singleAbi: false }).some((p) => p.includes('singleAbi')))
  assert.ok(validateInventory({ ...INVENTORY, commit: false }).some((p) => p.includes('commit')))
})
test('S12 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 6)
})
test('S12 Flutter 输出解析', () => {
  assert.deepEqual(parseFlutterOutput('00:01 +12: All tests passed!'), { passed: 12, failed: 0 })
  assert.deepEqual(parseFlutterOutput('00:01 +10 -2: Some tests failed.'), { passed: 10, failed: 2 })
})
test('S12 渲染包含 12 行与隔离', () => {
  const text = renderEvidence({ tests: { passed: 12, failed: 0 }, analyzeExit: 0 }, INVENTORY)
  assert.ok(text.includes('guards=18'))
  assert.ok(text.includes('isolation: single_abi=true min_sdk=true app_id=true commit=true'))
  assert.equal((text.match(/m11-s12 /g) ?? []).length, 12)
})
test('S12 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 12)
  assert.ok(EVIDENCE_ROWS[0].includes('same origin'))
  assert.ok(EVIDENCE_ROWS[11].includes('multiple mismatches'))
})
