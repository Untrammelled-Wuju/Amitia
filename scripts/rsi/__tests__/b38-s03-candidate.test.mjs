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
  EXPECTED_BOOLEAN_GATES,
  EXPECTED_TEXT_GATES,
  SOURCE_GUARDS,
  parseGateRow,
  parseGateRows,
  runCandidateProbe,
  validateSource
} from '../b38-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B38S03 退出码等于失败面 CANDIDATE 登记值且负向为 N1_B38', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
  assert.equal(card.negative, 'N1_B38')
})

test('B38S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_TEXT_GATES.length + EXPECTED_BOOLEAN_GATES.length, 10)
})

test('B38S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B38S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 14, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b38-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B38S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b38-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('providerRuntime.ts')))
})

test('B38S03 文本闸逐字保留拒绝原因', () => {
  const probe = runCandidateProbe(repoRoot)
  const gates = parseGateRows(probe.rows)
  for (const expected of EXPECTED_TEXT_GATES) {
    assert.equal(gates[expected.gate]?.reason, expected.detail, expected.gate)
  }
})

test('B38S03 谓词闸按源码语义拒绝', () => {
  const probe = runCandidateProbe(repoRoot)
  const gates = parseGateRows(probe.rows)
  for (const expected of EXPECTED_BOOLEAN_GATES) {
    assert.equal(gates[expected.gate]?.[expected.field], expected.value, expected.gate)
  }
  assert.equal(gates['illegal-route-syntax']?.kept, '0')
  assert.equal(gates['privileged-namespace']?.kept, '0')
})

test('B38S03 N1_B38 旧页面仍可用且不伪报 VERIFIED', () => {
  const probe = runCandidateProbe(repoRoot)
  const gates = parseGateRows(probe.rows)
  assert.ok(probe.resolvedAfterReject.every((row) => row.endsWith('builtin-render')))
  assert.equal(probe.titleKept, '记忆')
  assert.equal(gates['no-false-verified']?.claims, '0')
  assert.equal(gates['no-false-verified']?.pluginTakeover, 'false')
  assert.equal(probe.rows.filter((row) => row.includes('pluginTakeover=true')).length, 0)
  assert.ok(probe.rows.some((row) => row.startsWith('old-page ') && row.includes('builtin-render')))
})

test('B38S03 拒绝原因解析保留冒号与引号', () => {
  const item = parseGateRow('gate=entry reason=entry-unavailable:web declared=page.provider target=/chat')
  assert.equal(item.gate, 'entry')
  assert.equal(item.fields.reason, 'entry-unavailable:web')
  assert.equal(item.fields.target, '/chat')
  assert.equal(parseGateRow('not a gate row'), null)
})

test('B38S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B38-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.installed, 0)
  assert.equal(report.coverage.pluginTakeover, false)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
})
