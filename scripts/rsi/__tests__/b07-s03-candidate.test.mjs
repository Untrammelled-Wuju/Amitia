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
  EXPECTED_PROFILE_ERRORS,
  SOURCE_GUARDS,
  parseFlatRow,
  parseGateRows,
  parsePrefixedRows,
  parseRows,
  runGoProbe,
  validateSource
} from '../b07-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B07S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
})

test('B07S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B07S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B07S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b07-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B07S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b07-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('binding_filter.go')))
})

test('B07S03 四道闸逐字拒绝且原样保留原因', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const gates = parseGateRows(probe.rows)
  assert.deepEqual(Object.keys(gates).sort(), EXPECTED_GATES.map((item) => item.gate).sort())
  for (const expected of EXPECTED_GATES) {
    assert.equal(gates[expected.gate].detail, expected.detail)
    assert.ok(gates[expected.gate].provider.includes('candidate.'))
  }
  assert.ok(gates.permission.detail.includes('prompt.budget.write'))
})

test('B07S03 非法目标画像与契约哈希文案逐字命中', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const profile = parsePrefixedRows(probe.rows, 'profile')
  const hash = parsePrefixedRows(probe.rows, 'hash')
  for (const [key, value] of Object.entries(EXPECTED_PROFILE_ERRORS)) assert.equal(profile[key], value)
  for (const [key, value] of Object.entries(EXPECTED_HASH_ERRORS)) assert.equal(hash[key], value)
})

test('B07S03 Adapter 注册面四闸逐字命中且只有 1 条合法候选', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const adapters = parsePrefixedRows(probe.rows, 'adapter')
  for (const [key, value] of Object.entries(EXPECTED_ADAPTER_ERRORS)) assert.equal(adapters[key], value)
  const filter = parseFlatRow(probe.rows.find((row) => row.startsWith('filter ')))
  assert.equal(filter.candidates, '1')
  assert.equal(filter.rejected, '4')
  assert.equal(filter.candidateIds, '[candidate.clean]')
  const registry = parseFlatRow(probe.rows.find((row) => row.startsWith('registry ')))
  assert.equal(registry.installedIntoProduction, 'false')
  assert.equal(registry.generation, '1')
  assert.equal(registry.adapters, '1')
})

test('B07S03 探针输出行前缀可解析且不混入其他卡', () => {
  const sample = '=== RUN TestX\nb07-s03 gate=placement provider=x detail=y\nb07-s02 catalog entries=1\nPASS'
  const rows = parseRows(sample)
  assert.equal(rows.length, 1)
  assert.ok(rows[0].startsWith('gate=placement'))
})

test('B07S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w2/B07-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.candidates, 1)
  assert.equal(report.coverage.rejected, 4)
  assert.equal(report.coverage.gates, 4)
  assert.equal(report.coverage.installed, 0)
})
