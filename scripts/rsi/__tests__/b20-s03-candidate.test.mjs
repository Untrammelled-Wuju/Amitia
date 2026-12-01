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
  SOURCE_GUARDS,
  parseFlatRow,
  parseGateRows,
  parseKeyedRow,
  parseRows,
  runGoProbe,
  validateSource
} from '../b20-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B20S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
})

test('B20S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_GATES.length, 4)
  assert.deepEqual(
    EXPECTED_GATES.map((item) => item.gate),
    ['placement', 'platform', 'permission', 'contractVersion']
  )
})

test('B20S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B20S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 12, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b20-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B20S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b20-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('binding_filter.go')))
})

test('B20S03 四道闸拒绝原因逐字保留', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftover, false)
  const gates = parseGateRows(probe.rows)
  for (const expected of EXPECTED_GATES) {
    assert.ok(gates[expected.gate], `缺少 ${expected.gate} 闸`)
    assert.equal(gates[expected.gate].detail, expected.detail)
  }
  const filter = parseFlatRow(probe.rows.find((row) => row.startsWith('filter ')))
  assert.equal(filter.candidates, '1')
  assert.equal(filter.rejected, String(EXPECTED_GATES.length))
  assert.ok(probe.rows.some((row) => row.includes('installedIntoProduction=false')))
})

test('B20S03 安装与启停顺序拒绝原因原样透传', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const keyed = {}
  for (const row of probe.rows) {
    if (row.startsWith('gate=')) continue
    const { key, value } = parseKeyedRow(row)
    if (Object.prototype.hasOwnProperty.call(EXPECTED_ERRORS, key)) keyed[key] = value
  }
  for (const [key, expected] of Object.entries(EXPECTED_ERRORS)) {
    assert.equal(keyed[key], expected, key)
  }
  const spawner = parseFlatRow(probe.rows.find((row) => row.startsWith('order-activate-spawner ')))
  assert.equal(spawner.calls, '0')
  const rollback = parseFlatRow(probe.rows.find((row) => row.startsWith('execute-rollback-state ')))
  assert.equal(rollback.state, 'enabled')
  assert.equal(rollback.processes, '0')
})

test('B20S03 候选执行幂等与并发同 id 不双执行', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cold = parseFlatRow(probe.rows.find((row) => row.startsWith('execute-cold ')))
  const reuse = parseFlatRow(probe.rows.find((row) => row.startsWith('execute-reuse ')))
  const inflight = parseFlatRow(probe.rows.find((row) => row.startsWith('execute-inflight-calls ')))
  assert.equal(cold.reused, 'false')
  assert.equal(cold.invokerCalls, '1')
  assert.equal(cold.before, 'enabled')
  assert.equal(cold.after, 'activated')
  assert.equal(reuse.reused, 'true')
  assert.equal(reuse.invokerCalls, '1')
  assert.equal(inflight.invokerCalls, '1')
})

test('B20S03 错误解析保留空格与中文', () => {
  const rows = [
    'gate=permission provider=candidate.permission/ext/lifecycle.provider detail=missing required permissions: extension.lifecycle.admin',
    'execute-rollback=plugin execute: invocation failed: runtime spawn 失败'
  ]
  const gates = parseGateRows(rows)
  assert.equal(gates.permission.detail, 'missing required permissions: extension.lifecycle.admin')
  const parsed = parseKeyedRow(rows[1])
  assert.equal(parsed.key, 'execute-rollback')
  assert.equal(parsed.value, 'plugin execute: invocation failed: runtime spawn 失败')
})

test('B20S03 探针输出行前缀可解析且不混入其他卡', () => {
  const sample = '=== RUN TestX\nb20-s03 batch installed=2 skipped=0\nb20-s04 case=builtin\nPASS'
  const rows = parseRows(sample)
  assert.equal(rows.length, 1)
  assert.ok(rows[0].startsWith('batch '))
})

test('B20S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B20-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.installed, 0)
  assert.equal(report.coverage.candidates, 1)
  assert.equal(report.coverage.rejected, EXPECTED_GATES.length)
})
