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
  EXPECTED_BATCH,
  EXPECTED_GATES,
  EXPECTED_IDLE,
  EXPECTED_PROFILE_ERRORS,
  EXPECTED_REPLAN,
  EXPECTED_TERMINAL,
  SOURCE_GUARDS,
  parseGateRows,
  planningRows,
  runGoProbe,
  validateSource
} from '../b12-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B12S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
})

test('B12S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 4)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_GATES.length, 4)
  assert.equal(Object.keys(EXPECTED_ADAPTER_ERRORS).length, 3)
})

test('B12S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B12S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 13, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b12-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B12S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b12-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
})

test('B12S03 四道闸与 Adapter 三闸逐字拒绝', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const gates = parseGateRows(probe.rows)
  for (const expected of EXPECTED_GATES) {
    assert.ok(gates[expected.gate], `${expected.gate} 闸必须有拒绝记录`)
    assert.equal(gates[expected.gate].detail, expected.detail)
  }
  const adapterRows = {}
  for (const row of probe.rows) {
    const match = /^adapter (\S+)=(.*)$/.exec(row)
    if (match) adapterRows[match[1]] = match[2]
  }
  for (const [key, expected] of Object.entries(EXPECTED_ADAPTER_ERRORS)) assert.equal(adapterRows[key], expected)
  const profileRows = {}
  for (const row of probe.rows) {
    const match = /^profile (\S+)=(.*)$/.exec(row)
    if (match) profileRows[match[1]] = match[2]
  }
  for (const [key, expected] of Object.entries(EXPECTED_PROFILE_ERRORS)) assert.equal(profileRows[key], expected)
})

test('B12S03 已完成子目标不可回退也不被静默丢弃', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const planning = planningRows(probe.rows)
  for (const [key, value] of Object.entries(EXPECTED_TERMINAL)) assert.equal(planning.terminal[key], value)
  for (const [key, value] of Object.entries(EXPECTED_BATCH)) assert.equal(planning.batch[key], value)
})

test('B12S03 重规划保留目标上下文且不伪造计划', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const planning = planningRows(probe.rows)
  for (const [key, value] of Object.entries(EXPECTED_REPLAN)) assert.equal(planning.replan[key], value)
  for (const [key, value] of Object.entries(EXPECTED_IDLE)) assert.equal(planning.idle[key], value)
  assert.equal(planning.replan.current, 'goal:interaction:interaction-1')
})

test('B12S03 候选未安装到生产', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const filterRow = probe.rows.find((row) => row.startsWith('filter '))
  assert.ok(filterRow.includes('candidates=1'))
  assert.ok(filterRow.includes('rejected=4'))
  assert.ok(filterRow.includes('candidateIds=[candidate.clean]'))
  const registryRow = probe.rows.find((row) => row.startsWith('registry '))
  assert.ok(registryRow.includes('installedIntoProduction=false'))
  assert.ok(registryRow.includes('generation=1'))
})

test('B12S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w2/B12-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.candidates, 1)
  assert.equal(report.coverage.rejected, 4)
  assert.equal(report.coverage.installed, 0)
  assert.equal(report.coverage.terminalGoalsProtected, 1)
})
