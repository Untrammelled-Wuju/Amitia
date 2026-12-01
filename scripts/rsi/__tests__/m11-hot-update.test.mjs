import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS, EXIT_HOT_UPDATE, EXPECTED_TESTS, SOURCE_GUARDS,
  parseBoundary, parseFlutterOutput, renderEvidence, validateInventory, validateSource
} from '../m11-s09-hot-update.mjs'

const SOURCE = 'compiledWidget schemaDocument webRuntime declarativeBridge layout style content compileRequired 只能通过编译新版本改变 declarativeBridge requiresRestart'
const INVENTORY = { origins: true, intents: true, compile: true, message: true, alternatives: true, restart: true }

test('S09 退出码独占', () => assert.equal(EXIT_HOT_UPDATE, 131))
test('S09 用例数固定', () => assert.equal(EXPECTED_TESTS, 12))
test('S09 清单解析', () => assert.deepEqual(parseBoundary(SOURCE), INVENTORY))
test('S09 清单缺失即报', () => {
  assert.deepEqual(validateInventory(INVENTORY), [])
  assert.ok(validateInventory({ ...INVENTORY, message: false }).some((p) => p.includes('message')))
  assert.ok(validateInventory({ ...INVENTORY, compile: false }).some((p) => p.includes('compile')))
})
test('S09 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 6)
})
test('S09 Flutter 输出解析', () => {
  assert.deepEqual(parseFlutterOutput('00:01 +12: All tests passed!'), { passed: 12, failed: 0 })
  assert.deepEqual(parseFlutterOutput('00:01 +11 -1: Some tests failed.'), { passed: 11, failed: 1 })
})
test('S09 渲染包含 12 行与隔离', () => {
  const text = renderEvidence({ tests: { passed: 12, failed: 0 }, analyzeExit: 0 }, INVENTORY)
  assert.ok(text.includes('guards=18'))
  assert.ok(text.includes('isolation: origins=true intents=true compile=true restart=true'))
  assert.equal((text.match(/m11-s09 /g) ?? []).length, 12)
})
test('S09 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 12)
  assert.ok(EVIDENCE_ROWS[0].includes('compiled layout'))
  assert.ok(EVIDENCE_ROWS[11].includes('restart only'))
})
