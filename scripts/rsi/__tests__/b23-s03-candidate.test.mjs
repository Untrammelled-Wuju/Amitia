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
  EXPECTED_ERRORS,
  EXPECTED_GATES,
  EXPECTED_STATUS,
  SOURCE_GUARDS,
  parseFlatRow,
  parseGateRows,
  parseTailRow,
  runGoProbe,
  tailValue,
  validateSource
} from '../b23-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B23S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
})

test('B23S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_GATES.length, 4)
  assert.equal(Object.keys(EXPECTED_STATUS).length, 4)
})

test('B23S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B23S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b23-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B23S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b23-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('binding_filter.go')))
  assert.ok(problems.some((item) => item.includes('backpressure.go')))
})

test('B23S03 四道闸逐字拒绝且只放行一条合规候选', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftover, false)
  const gates = parseGateRows(probe.rows)
  assert.equal(Object.keys(gates).length, EXPECTED_GATES.length)
  for (const expected of EXPECTED_GATES) assert.equal(gates[expected.gate].detail, expected.detail)
  const filter = probe.rows.find((row) => row.startsWith('filter '))
  assert.ok(filter.includes('candidates=1'))
  assert.ok(filter.includes('rejected=4'))
  assert.ok(filter.includes('installedIntoProduction=false'))
})

test('B23S03 宿主与入口六道拒绝原文保留', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const seen = {}
  for (const row of probe.rows) {
    if (row.startsWith('gate=') || row.startsWith('filter ')) continue
    const { key, rest } = parseTailRow(row)
    if (!Object.prototype.hasOwnProperty.call(EXPECTED_ERRORS, key)) continue
    seen[key] = tailValue(rest, 'err')
  }
  for (const [key, expected] of Object.entries(EXPECTED_ERRORS)) assert.equal(seen[key], expected)
  const hostState = probe.rows.find((row) => row.startsWith('host-state '))
  assert.ok(hostState.includes('state=initialized'))
})

test('B23S03 提交四态逐条落地且冲突不写入', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const states = {}
  for (const row of probe.rows) {
    const { key, rest } = parseTailRow(row)
    if (!Object.prototype.hasOwnProperty.call(EXPECTED_STATUS, key)) continue
    for (const token of rest.split(' ')) {
      const index = token.indexOf('=')
      if (index <= 0) continue
      states[`${key}.${token.slice(0, index)}`] = token.slice(index + 1)
    }
  }
  for (const [key, status] of Object.entries(EXPECTED_STATUS)) assert.equal(states[`${key}.status`], status)
  assert.equal(states['schedule-commit.duplicate'], 'false')
  assert.equal(states['schedule-duplicate.duplicate'], 'true')
  assert.equal(states['schedule-duplicate.sameKey'], 'true')
  assert.equal(states['schedule-superseded.audit'], '1')
  assert.equal(states['schedule-conflict.lockedOp'], 'false')
})

test('B23S03 行解析保留中文错误尾串', () => {
  const { key, rest } = parseTailRow('entry-hash err=任务入口源码已变化，请重新安装或确认插件版本')
  assert.equal(key, 'entry-hash')
  assert.equal(tailValue(rest, 'err'), EXPECTED_ERRORS['entry-hash'])
  const multi = parseTailRow('host-state state=initialized extra=1')
  assert.equal(multi.key, 'host-state')
  assert.equal(parseFlatRow(multi.rest).state, 'initialized')
  assert.equal(parseFlatRow(multi.rest).extra, '1')
})

test('B23S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B23-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.gates, 4)
  assert.equal(report.coverage.installed, 0)
})
