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
  EXPECTED_SCHEMA_PROBLEMS,
  EXPECTED_TEXT_GATES,
  SOURCE_GUARDS,
  parseGateRow,
  parseGateRows,
  runCandidateProbe,
  validateSource
} from '../b39-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B39S03 退出码等于失败面 CANDIDATE 登记值且负向为 N2', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
  assert.equal(card.negative, 'N2')
})

test('B39S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B39S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B39S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 13, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b39-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B39S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b39-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('stylePreview.ts')))
})

test('B39S03 非法 Schema 七类问题逐字保留', () => {
  const probe = runCandidateProbe(repoRoot)
  for (const [gate, expected] of Object.entries(EXPECTED_SCHEMA_PROBLEMS)) {
    assert.ok((probe.problemsByGate[gate] ?? []).includes(expected), gate)
  }
  const gates = parseGateRows(probe.rows)
  for (const [gate, expected] of Object.entries(EXPECTED_SCHEMA_PROBLEMS)) {
    assert.equal(gates[gate]?.reason, expected, gate)
  }
})

test('B39S03 版本闸与重复请求与非法输入文案逐字命中', () => {
  const probe = runCandidateProbe(repoRoot)
  const gates = parseGateRows(probe.rows)
  for (const [gate, expected] of Object.entries(EXPECTED_TEXT_GATES)) {
    assert.equal(gates[gate]?.reason, expected, gate)
  }
})

test('B39S03 错误 Surface 与越权插槽被拒', () => {
  const probe = runCandidateProbe(repoRoot)
  const gates = parseGateRows(probe.rows)
  assert.equal(gates['surface-mismatch']?.matched, 'false')
  assert.equal(gates['privileged-capability']?.accepted, '0')
  assert.equal(probe.privilegedKept, false)
})

test('B39S03 旧样式仍可用且不伪报 VERIFIED', () => {
  const probe = runCandidateProbe(repoRoot)
  const gates = parseGateRows(probe.rows)
  assert.equal(gates['old-style']?.kept, 'builtin.b39/theme')
  assert.equal(gates['old-style']?.tokens, '0')
  assert.equal(gates['old-style']?.routes, String(probe.table.routes.length))
  assert.equal(gates['no-false-verified']?.claims, '0')
  assert.equal(gates['no-false-verified']?.pluginTakeover, 'false')
})

test('B39S03 闸行解析保留多词原因', () => {
  const item = parseGateRow('gate=duplicate-revision reason=style revision conflict: expected 3, current 7')
  assert.equal(item.fields.reason, 'style revision conflict: expected 3, current 7')
  const spaced = parseGateRow('gate=old-style kept=builtin.b39/theme tokens=0 navItems=6 routes=91')
  assert.equal(spaced.fields.kept, 'builtin.b39/theme')
  assert.equal(spaced.fields.routes, '91')
  assert.equal(spaced.fields.reason, undefined)
  assert.equal(parseGateRow('not a gate row'), null)
})

test('B39S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B39-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.installed, 0)
  assert.equal(report.coverage.pluginTakeover, false)
})
