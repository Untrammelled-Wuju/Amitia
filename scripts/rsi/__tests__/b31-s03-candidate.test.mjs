import assert from 'node:assert/strict'
import { mkdtempSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  DOMAIN_SERVICE_ID,
  EVIDENCE_ROWS,
  EXIT_CANDIDATE,
  EXPECTED_ADAPTER_ERRORS,
  EXPECTED_GATES,
  EXPECTED_HASH_ERRORS,
  SOURCE_GUARDS,
  parseFlatRow,
  parseGateRows,
  parsePrefixedRows,
  parseRows,
  probeNetworkTokens,
  runGoProbe,
  scriptNetworkTokens,
  validateSource
} from '../b31-s03-candidate.mjs'
import { cardById, renderEvidence } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B31S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
})

test('B31S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 4)
  assert.equal(EXPECTED_GATES.length, 5)
  assert.equal(DOMAIN_SERVICE_ID, 'image.generate')
})

test('B31S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B31S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 12, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b31-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B31S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b31-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('binding_filter.go')))
})

test('B31S03 四道闸与 Adapter 三闸逐字拒绝', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftBehind, false)
  const gates = parseGateRows(probe.rows)
  for (const expected of EXPECTED_GATES) {
    assert.equal(gates[expected.gate]?.detail, expected.detail, `闸 ${expected.gate} 文案不符`)
  }
  const hashRows = parsePrefixedRows(probe.rows, 'hash')
  for (const [key, value] of Object.entries(EXPECTED_HASH_ERRORS)) assert.equal(hashRows[key], value)
  const adapterRows = parsePrefixedRows(probe.rows, 'adapter')
  for (const [key, value] of Object.entries(EXPECTED_ADAPTER_ERRORS)) assert.equal(adapterRows[key], value)
  const filter = parseFlatRow(probe.rows.find((row) => row.startsWith('filter ')))
  assert.equal(filter.candidates, '1')
  assert.equal(filter.rejected, String(EXPECTED_GATES.length))
  const registry = parseFlatRow(probe.rows.find((row) => row.startsWith('registry ')))
  assert.equal(registry.installedIntoProduction, 'false')
  assert.equal(registry.generation, '1')
  assert.equal(registry.adapters, '1')
})

test('B31S03 解析器忽略无前缀与无等号行', () => {
  assert.deepEqual(parseGateRows(['gate=a provider=b detail=c d']), { a: { provider: 'b', detail: 'c d' } })
  assert.deepEqual(parsePrefixedRows(['hash empty=x', 'hashrow broken'], 'hash'), { empty: 'x' })
  assert.deepEqual(parseFlatRow('noequals'), {})
  const rows = parseRows('b31-s03 gate=placement provider=p detail=d\nb31-s01 x\n')
  assert.equal(rows.length, 1)
})

test('B31S03 探针与脚本均不含网络调用符号', () => {
  assert.deepEqual(probeNetworkTokens(), [])
  assert.deepEqual(scriptNetworkTokens(), [])
})
