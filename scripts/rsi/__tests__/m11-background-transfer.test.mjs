import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_BACKGROUND_TRANSFER,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseFlutterOutput,
  parsePolicy,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m11-s05-background-transfer.mjs'

const SOURCE = [
  'MobileAppLifecycle DeviceBackgroundFacts RemoteCoordinatorGrant AgentTaskRequest TransferReceipt',
  'TaskPlacement.local TaskPlacement.remote TaskPlacement.suspended',
  'AgentTaskHorizon.uiBound AgentTaskHorizon.longRunning',
  'workerRunning: false workerRunning: false sha256.convert verifyTransfer retainFallbackSurface allowsLocalBackground'
].join(' ')

const INVENTORY = { placements: 3, horizons: 2, falseRunning: 2, digest: true, verify: true, surface: true, localGate: true }

test('S05 退出码独占', () => assert.equal(EXIT_BACKGROUND_TRANSFER, 127))
test('S05 用例数固定', () => assert.equal(EXPECTED_TESTS, 20))
test('S05 清单解析', () => {
  assert.deepEqual(parsePolicy(SOURCE), INVENTORY)
})
test('S05 清单缺失即报', () => {
  assert.deepEqual(validateInventory(INVENTORY), [])
  assert.ok(validateInventory({ ...INVENTORY, placements: 2 }).some((problem) => problem.includes('placements=2')))
  assert.ok(validateInventory({ ...INVENTORY, horizons: 1 }).some((problem) => problem.includes('horizons=1')))
  assert.ok(validateInventory({ ...INVENTORY, falseRunning: 1 }).some((problem) => problem.includes('want >=2')))
  assert.ok(validateInventory({ ...INVENTORY, digest: false }).some((problem) => problem.includes('digest')))
  assert.ok(validateInventory({ ...INVENTORY, verify: false }).some((problem) => problem.includes('verification')))
  assert.ok(validateInventory({ ...INVENTORY, surface: false }).some((problem) => problem.includes('surface')))
  assert.ok(validateInventory({ ...INVENTORY, localGate: false }).some((problem) => problem.includes('local background')))
})
test('S05 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('S05 Flutter 输出解析', () => {
  assert.deepEqual(parseFlutterOutput('00:01 +20: All tests passed!'), { passed: 20, failed: 0 })
  assert.deepEqual(parseFlutterOutput('00:01 +17 -3: Some tests failed.'), { passed: 17, failed: 3 })
})
test('S05 渲染包含隔离与 20 行', () => {
  const text = renderEvidence(
    { tests: { passed: 20, failed: 0 }, analyzeExit: 0 },
    { placements: 3, horizons: 2, falseRunning: 2, digest: true }
  )
  assert.ok(text.includes('isolation: placements=3 horizons=2 false_running_sites=2 digest=true'))
  assert.ok(text.includes('guards=30'))
  assert.ok(text.includes('flutter passed=20 failed=0'))
  assert.equal((text.match(/m11-s05 /g) ?? []).length, 20)
})
test('S05 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 20)
  assert.ok(EVIDENCE_ROWS[0].includes('foreground local'))
  assert.ok(EVIDENCE_ROWS[19].includes('facts mapped'))
})
