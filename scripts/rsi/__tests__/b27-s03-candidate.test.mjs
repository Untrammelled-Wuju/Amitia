import assert from 'node:assert/strict'
import { mkdtempSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CANDIDATE,
  EXPECTED_ADAPTER_ERRORS,
  EXPECTED_GATES,
  EXPECTED_HASH_ERRORS,
  SOURCE_GUARDS,
  parseGateRows,
  parsePrefixedRows,
  probeNetworkTokens,
  runGoProbe,
  scriptNetworkTokens,
  validateSource
} from '../b27-s03-candidate.mjs'
import { cardById, renderEvidence } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B27S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
})

test('B27S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_GATES.length, 5)
})

test('B27S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B27S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 11, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b27-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B27S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b27-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('binding_filter.go')))
})

test('B27S03 五道闸拒绝原因逐字保留', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const gates = parseGateRows(probe.rows)
  for (const expected of EXPECTED_GATES) {
    assert.ok(gates[expected.gate], `缺少 ${expected.gate} 闸`)
    assert.equal(gates[expected.gate].detail, expected.detail)
  }
  const hashRows = parsePrefixedRows(probe.rows, 'hash')
  assert.equal(hashRows.empty, EXPECTED_HASH_ERRORS.empty)
  assert.equal(hashRows.malformed, EXPECTED_HASH_ERRORS.malformed)
  const adapterRows = parsePrefixedRows(probe.rows, 'adapter')
  for (const [key, value] of Object.entries(EXPECTED_ADAPTER_ERRORS)) assert.equal(adapterRows[key], value)
  assert.ok(probe.rows.some((row) => row.includes('installedIntoProduction=false')))
})

test('B27S03 拒绝原因解析不截断空白与逗号', () => {
  const rows = [
    'gate=permissionMulti provider=candidate.permission-multi/chat/x detail=missing required permissions: chat.emit,chat.write',
    'hash malformed=plugincontract: contract hash "abc" must be 64 hex characters',
    'adapter external=plugincontract: external adapter registration disabled: com.example.dsh/candidate/chat-gateway/external'
  ]
  const gates = parseGateRows(rows)
  assert.equal(gates.permissionMulti.detail, 'missing required permissions: chat.emit,chat.write')
  const hashes = parsePrefixedRows(rows, 'hash')
  assert.equal(hashes.malformed, 'plugincontract: contract hash "abc" must be 64 hex characters')
  const adapters = parsePrefixedRows(rows, 'adapter')
  assert.equal(adapters.external, 'plugincontract: external adapter registration disabled: com.example.dsh/candidate/chat-gateway/external')
})

test('B27S03 探针与脚本均不含网络调用符号', () => {
  assert.deepEqual(probeNetworkTokens(), [])
  assert.deepEqual(scriptNetworkTokens(), [])
})
