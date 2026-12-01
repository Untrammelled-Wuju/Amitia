import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  ADAPTER_GATE_COUNT,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CANDIDATE,
  EXPECTED_ADAPTER_ERRORS,
  EXPECTED_APPROVAL,
  EXPECTED_CONTROL_CODE,
  EXPECTED_CONTROL_MESSAGE,
  EXPECTED_GATES,
  SOURCE_GUARDS,
  parseFlatRow,
  parseGateRows,
  parsePrefixedRows,
  validateSource
} from '../b16-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B16S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
  assert.equal(card.worker, 'w3')
})

test('B16S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 9)
  assert.equal(ABSENT_GUARDS.length, 4)
  assert.equal(EXPECTED_GATES.length, 4)
  assert.equal(ADAPTER_GATE_COUNT, 3)
  assert.equal(EXPECTED_APPROVAL, 'approval required but approval gate not configured')
})

test('B16S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B16S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 11, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b16-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B16S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b16-s03-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('execution/pipeline.go')))
})

test('B16S03 闸行解析保留逐字原因与附加字段', () => {
  const rows = [
    'gate=invocation detail=invocation_id is required',
    'gate=availability detail=tool not executable gateExecutable=false code=not_available',
    'gate=permission detail=permission denied: subject=/ code=permission_denied'
  ]
  const gates = parseGateRows(rows)
  assert.equal(gates.invocation.detail, EXPECTED_GATES[0].detail)
  assert.equal(gates.availability.detail, 'tool not executable')
  assert.equal(gates.availability.extra, 'false')
  assert.equal(gates.availability.code, 'not_available')
  assert.equal(gates.permission.detail, EXPECTED_GATES[3].detail)
  assert.equal(gates.permission.code, 'permission_denied')
})

test('B16S03 Adapter 与内置行解析可靠', () => {
  const rows = ['adapter trust=a: b', 'adapter verifiedAccepted=true generation=3 adapters=1', 'builtin adapters=14 toolAdapters=1 toolTrust=system installedIntoProduction=false']
  const adapter = parsePrefixedRows(rows, 'adapter')
  assert.equal(adapter.trust, 'a: b')
  assert.equal(adapter.verifiedAccepted, 'true generation=3 adapters=1')
  const builtin = parseFlatRow(rows[2])
  assert.equal(builtin.toolAdapters, '1')
  assert.equal(builtin.toolTrust, 'system')
  assert.equal(builtin.installedIntoProduction, 'false')
})

test('B16S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B16-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.gates, EXPECTED_GATES.length + 1)
  assert.equal(report.coverage.adapterGates, ADAPTER_GATE_COUNT)
  assert.equal(report.coverage.installed, 0)
  for (const gate of EXPECTED_GATES) assert.ok(report.rows.some((row) => row.includes(`gate=${gate.gate} detail=${gate.detail}`)))
  assert.ok(report.rows.some((row) => row.includes(EXPECTED_CONTROL_MESSAGE)))
  assert.ok(report.rows.some((row) => row.includes(EXPECTED_ADAPTER_ERRORS.external)))
  assert.ok(report.rows.some((row) => row.includes(EXPECTED_ADAPTER_ERRORS.builtinTrust)))
})
