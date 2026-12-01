import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS, EXIT_IOS_BACKGROUND, EXPECTED_TESTS, SOURCE_GUARDS,
  parseFlutterOutput, parsePolicy, renderEvidence, validateInventory, validateSource
} from '../m11-s11-ios-background.mjs'

const SOURCE = 'IosBackgroundMode.none IosBackgroundMode.audio IosBackgroundMode.location IosBackgroundMode.fetch IosBackgroundMode.processing IosBackgroundTaskKind IosBackgroundVerdict refreshWindowSeconds = 30 processingWindowSeconds = 300 earliestBeginSeconds remoteRecommended decideAgentTask'
const INVENTORY = { modes: 5, windows: true, scheduler: true, remote: true, agent: true }

test('S11 退出码独占', () => assert.equal(EXIT_IOS_BACKGROUND, 133))
test('S11 用例数固定', () => assert.equal(EXPECTED_TESTS, 12))
test('S11 清单解析', () => assert.deepEqual(parsePolicy(SOURCE), INVENTORY))
test('S11 清单缺失即报', () => {
  assert.deepEqual(validateInventory(INVENTORY), [])
  assert.ok(validateInventory({ ...INVENTORY, modes: 4 }).some((p) => p.includes('modes=4')))
  assert.ok(validateInventory({ ...INVENTORY, windows: false }).some((p) => p.includes('windows')))
  assert.ok(validateInventory({ ...INVENTORY, remote: false }).some((p) => p.includes('remote')))
})
test('S11 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 6)
})
test('S11 Flutter 输出解析', () => {
  assert.deepEqual(parseFlutterOutput('00:01 +12: All tests passed!'), { passed: 12, failed: 0 })
  assert.deepEqual(parseFlutterOutput('00:01 +11 -1: Some tests failed.'), { passed: 11, failed: 1 })
})
test('S11 渲染包含 iOS 阻塞与 12 行', () => {
  const text = renderEvidence({ tests: { passed: 12, failed: 0 }, analyzeExit: 0 }, INVENTORY)
  assert.ok(text.includes('guards=18'))
  assert.ok(text.includes('ios device=absent real_ios_blocked=true'))
  assert.equal((text.match(/m11-s11 /g) ?? []).length, 12)
})
test('S11 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 12)
  assert.ok(EVIDENCE_ROWS[1].includes('continuous'))
  assert.ok(EVIDENCE_ROWS[11].includes('silently'))
})
