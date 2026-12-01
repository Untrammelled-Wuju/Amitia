import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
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
  EXPECTED_REQUIRED_PERMISSIONS,
  SOURCE_GUARDS,
  parseFlatRow,
  parseGateRows,
  parsePrefixedRows,
  parseRows,
  runGoProbe,
  validateSource
} from '../b05-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

let cachedProbe = null

function probe() {
  if (!cachedProbe) cachedProbe = runGoProbe(repoRoot)
  return cachedProbe
}

test('B05S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
  assert.equal(card.negative, 'N2')
})

test('B05S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 4)
  assert.equal(EXPECTED_GATES.length, 4)
})

test('B05S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B05S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b05-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B05S03 四道闸逐字拒绝且权限原文按排序拼接', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const gates = parseGateRows(result.rows)
  for (const expected of EXPECTED_GATES) {
    assert.ok(gates[expected.gate], `缺失 ${expected.gate} 闸`)
    assert.equal(gates[expected.gate].detail, expected.detail)
  }
  assert.ok(gates.permission.detail.endsWith(EXPECTED_REQUIRED_PERMISSIONS.join(',')))
  assert.ok(gates.placement.provider.startsWith('candidate.placement/graph/'))
})

test('B05S03 契约哈希闸与 Adapter 注册三闸文案逐字命中', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const hash = parsePrefixedRows(result.rows, 'hash')
  assert.equal(hash.empty, EXPECTED_HASH_ERRORS.empty)
  assert.equal(hash.malformed, EXPECTED_HASH_ERRORS.malformed)
  const adapter = parsePrefixedRows(result.rows, 'adapter')
  assert.equal(adapter.trust, EXPECTED_ADAPTER_ERRORS.trust)
  assert.equal(adapter.version, EXPECTED_ADAPTER_ERRORS.version)
  assert.equal(adapter.external, EXPECTED_ADAPTER_ERRORS.external)
})

test('B05S03 合规候选只有一条且未安装到生产', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const filter = parseFlatRow(result.rows.find((row) => row.startsWith('filter ')))
  assert.equal(filter.candidates, '1')
  assert.equal(filter.rejected, String(EXPECTED_GATES.length))
  assert.ok(filter.candidateIds.includes('candidate.clean/graph/'))
  const registry = parseFlatRow(result.rows.find((row) => row.startsWith('registry ')))
  assert.equal(registry.generation, '1')
  assert.equal(registry.adapters, '1')
  assert.equal(registry.installedIntoProduction, 'false')
})

test('B05S03 目录中没有图谱域内置描述符', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const catalog = parseFlatRow(result.rows.find((row) => row.startsWith('catalog ')))
  assert.equal(catalog.specPresent, 'false')
  assert.equal(catalog.providerId, '')
  assert.equal(DOMAIN_SERVICE_ID, 'memory.graph')
})

test('B05S03 探针输出行前缀可解析且不混入其他卡', () => {
  const sample = '=== RUN TestX\nb05-s03 gate=placement provider=p detail=d\nb04-s02 nobuiltin reason=no_builtin\nPASS'
  const rows = parseRows(sample)
  assert.equal(rows.length, 1)
  const gates = parseGateRows(rows)
  assert.equal(gates.placement.detail, 'd')
})

test('B05S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w1/B04-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.candidates, 1)
  assert.equal(report.coverage.rejected, EXPECTED_GATES.length)
  assert.equal(report.coverage.installed, 0)
})
