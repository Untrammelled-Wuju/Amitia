import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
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
  runGoProbe,
  validateSource
} from '../b01-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B01S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
})

test('B01S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B01S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B01S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 9, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b01-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B01S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b01-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('binding_filter.go')))
})

test('B01S03 四道闸拒绝原因逐字保留', () => {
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

test('B01S03 拒绝原因解析不截断空白与冒号', () => {
  const rows = [
    'gate=permission provider=candidate.permission/mem/x detail=missing required permissions: memory.write',
    'hash malformed=plugincontract: contract hash "abc" must be 64 hex characters',
    'adapter external=plugincontract: external adapter registration disabled: com.example.dsh/candidate/external'
  ]
  const gates = parseGateRows(rows)
  assert.equal(gates.permission.detail, 'missing required permissions: memory.write')
  const hashes = parsePrefixedRows(rows, 'hash')
  assert.equal(hashes.malformed, 'plugincontract: contract hash "abc" must be 64 hex characters')
  const adapters = parsePrefixedRows(rows, 'adapter')
  assert.equal(adapters.external, 'plugincontract: external adapter registration disabled: com.example.dsh/candidate/external')
})

test('B01S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w1/B01-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.installed, 0)
})
