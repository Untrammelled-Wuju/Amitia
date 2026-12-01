import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS, EXIT_REMOTE_COMMAND, SOURCE_GUARDS,
  parseGoTests, renderEvidence, validateSource
} from '../m12-s02-remote-command.mjs'

test('S02 退出码独占', () => assert.equal(EXIT_REMOTE_COMMAND, 136))
test('S02 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 14))
test('S02 Go 输出解析', () => {
  assert.equal(parseGoTests('--- PASS: TestRemoteCommandValid\nok  github.com/u-ai/backend/internal/devicemesh/coordination').ok, true)
  assert.equal(parseGoTests('--- FAIL: TestRemoteCommandValid').failed, 1)
})
test('S02 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S02 渲染包含 14 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 14 })
  assert.ok(text.includes('rows=14 guards=11 goPassed=14'))
  assert.ok(text.includes('go test exit=0'))
  assert.equal((text.match(/m12-s02 /g) ?? []).length, 14)
})
test('S02 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('valid command'))
  assert.ok(EVIDENCE_ROWS[13].includes('scope authority'))
})
