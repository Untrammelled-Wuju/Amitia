import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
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
  parseFlatRow,
  parseGateRows,
  parsePrefixedRows,
  parseRows,
  runGoProbe,
  validateSource
} from '../b37-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B37S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
})

test('B37S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 9)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 4)
})

test('B37S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B37S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=9 exit=242'))
  assert.equal((text.match(/b37-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B37S03 四道闸逐字拒绝且权限原文按排序拼接', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const gates = parseGateRows(probe.rows)
  for (const expected of EXPECTED_GATES) {
    assert.equal(gates[expected.gate]?.detail, expected.detail)
  }
})

test('B37S03 契约哈希闸与 Adapter 注册三闸文案逐字命中', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const hashRows = parsePrefixedRows(probe.rows, 'hash')
  assert.deepEqual(hashRows, EXPECTED_HASH_ERRORS)
  const adapterRows = parsePrefixedRows(probe.rows, 'adapter')
  assert.deepEqual(adapterRows, EXPECTED_ADAPTER_ERRORS)
})

test('B37S03 合规候选只有一条且未安装到生产', () => {
  const probe = runGoProbe(repoRoot)
  const filter = parseFlatRow(probe.rows.find((row) => row.startsWith('filter ')))
  assert.equal(filter.candidates, '1')
  assert.equal(filter.rejected, String(EXPECTED_GATES.length))
  const registry = parseFlatRow(probe.rows.find((row) => row.startsWith('registry ')))
  assert.equal(registry.adapters, '1')
  assert.equal(registry.generation, '1')
  assert.equal(registry.installedIntoProduction, 'false')
})

test('B37S03 目录中没有 UI Agent 内置描述符', () => {
  const probe = runGoProbe(repoRoot)
  const catalog = parseFlatRow(probe.rows.find((row) => row.startsWith('catalog ')))
  assert.equal(catalog.specPresent, 'false')
  assert.equal(catalog.providerId ?? '', '')
})

test('B37S03 探针输出行前缀可解析且不混入其他卡', () => {
  const rows = parseRows('noise\nb37-s03 gate=placement provider=a detail=b\nb32-s03 gate=placement provider=c detail=d')
  assert.deepEqual(rows, ['gate=placement provider=a detail=b'])
})

test('B37S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B37-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
})
