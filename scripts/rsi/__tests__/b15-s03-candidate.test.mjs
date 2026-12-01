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
  EXPECTED_ADAPTER_COUNT,
  EXPECTED_ADAPTER_ERRORS,
  EXPECTED_GATES,
  EXPECTED_REGISTRY_ERRORS,
  EXPECTED_SELECTOR_ERROR,
  SOURCE_GUARDS,
  parseFlatRow,
  parseGateRows,
  parsePrefixedRows,
  runGoProbe,
  validateSource
} from '../b15-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B15S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
})

test('B15S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 7)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B15S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B15S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 11, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b15-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B15S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b15-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('capability/registry.go')))
})

test('B15S03 四道闸、注册面与选择器拒绝原因逐字保留', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const gates = parseGateRows(probe.rows)
  for (const expected of EXPECTED_GATES) {
    assert.ok(gates[expected.gate], `缺少 ${expected.gate} 闸`)
    assert.equal(gates[expected.gate].detail, expected.detail)
  }
  const registryRows = parsePrefixedRows(probe.rows, 'registry')
  for (const [key, value] of Object.entries(EXPECTED_REGISTRY_ERRORS)) assert.equal(registryRows[key], value)
  const exposureRows = parsePrefixedRows(probe.rows, 'exposure')
  assert.equal(exposureRows.noSelector, EXPECTED_SELECTOR_ERROR)
  const filter = parseFlatRow(probe.rows.find((row) => row.startsWith('filter ')))
  assert.equal(filter.candidates, '1')
  assert.equal(filter.rejected, String(EXPECTED_GATES.length))
})

test('B15S03 信任下限策略在两种注册面行为不同', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const adapterRows = parsePrefixedRows(probe.rows, 'adapter')
  for (const key of ['trust', 'version', 'external', 'builtinTrust']) assert.equal(adapterRows[key], EXPECTED_ADAPTER_ERRORS[key])
  const verifiedRow = parseFlatRow(probe.rows.find((row) => row.startsWith('adapter verifiedAccepted=')))
  assert.equal(verifiedRow.verifiedAccepted, 'true')
  assert.equal(verifiedRow.adapters, '1')
  const builtin = parseFlatRow(probe.rows.find((row) => row.startsWith('builtin ')))
  assert.equal(builtin.adapters, String(EXPECTED_ADAPTER_COUNT))
  assert.equal(builtin.toolAdapters, '1')
  assert.equal(builtin.toolTrust, 'system')
  assert.equal(builtin.installedIntoProduction, 'false')
})

test('B15S03 注册面文案解析保留斜杠与冒号', () => {
  const rows = ['registry owner=tool builtin/system/workspace_read is owned by system:core, cannot be replaced by extension:com.example.dsh']
  const parsed = parsePrefixedRows(rows, 'registry')
  assert.equal(parsed.owner, EXPECTED_REGISTRY_ERRORS.owner)
})

test('B15S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B15-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.installed, 0)
  assert.equal(report.coverage.registryGates, Object.keys(EXPECTED_REGISTRY_ERRORS).length)
})
