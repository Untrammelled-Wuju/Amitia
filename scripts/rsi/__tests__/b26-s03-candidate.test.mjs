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
  EXPECTED_ADAPTER_GATES,
  EXPECTED_CANDIDATE_PROVIDER,
  EXPECTED_CANDIDATE_STATUS,
  EXPECTED_GATES,
  SOURCE_GUARDS,
  parseFlatRow,
  parseGateRows,
  parseTailRow,
  probeNetworkProblems,
  runGoProbe,
  selfSourceProblems,
  validateSource
} from '../b26-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B26S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
})

test('B26S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_GATES.length, 4)
  assert.equal(Object.keys(EXPECTED_ADAPTER_GATES).length, 4)
})

test('B26S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B26S03 脚本与探针源码都不含网络调用', () => {
  assert.deepEqual(selfSourceProblems(), [])
  assert.deepEqual(probeNetworkProblems(), [])
})

test('B26S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 12, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b26-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B26S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b26-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('channel_adapters.go')))
  assert.ok(problems.some((item) => item.includes('store_sqlite.go')))
})

test('B26S03 四道闸逐字拒绝且只放行一条合规候选', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftover, false)
  const gates = parseGateRows(probe.rows)
  assert.equal(Object.keys(gates).length, EXPECTED_GATES.length)
  for (const expected of EXPECTED_GATES) assert.equal(gates[expected.gate].detail, expected.detail)
  const filter = parseFlatRow(probe.rows.find((row) => row.startsWith('filter ')))
  assert.equal(filter.candidates, '1')
  assert.equal(filter.rejected, '4')
  assert.equal(filter.installedIntoProduction, 'false')
})

test('B26S03 适配器闸逐字拒绝且未误发', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const gates = {}
  for (const row of probe.rows) {
    if (row.startsWith('gate=') || row.startsWith('filter ')) continue
    const { key, rest } = parseTailRow(row)
    if (!Object.prototype.hasOwnProperty.call(EXPECTED_ADAPTER_GATES, key)) continue
    gates[key] = parseFlatRow(rest)
  }
  for (const [key, expected] of Object.entries(EXPECTED_ADAPTER_GATES)) {
    assert.equal(gates[key].err, expected)
    assert.notEqual(gates[key].status, 'sent')
  }
  assert.equal(gates['no-adapter'].adapterCalls, '0')
  assert.equal(gates['provider-unavailable'].adapterCalls, '0')
  assert.equal(gates['no-adapter'].status, 'retry')
  assert.equal(gates['provider-unavailable'].status, 'retry')
})

test('B26S03 候选适配器隔离投递成功且只调用一次', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const candidate = parseFlatRow(probe.rows.find((row) => row.startsWith('candidate ')))
  const fallback = parseFlatRow(probe.rows.find((row) => row.startsWith('fallback ')))
  const noCross = parseFlatRow(probe.rows.find((row) => row.startsWith('no-cross-send ')))
  assert.equal(candidate.status, EXPECTED_CANDIDATE_STATUS)
  assert.equal(candidate.adapterCalls, '1')
  assert.equal(candidate.providerInstance, EXPECTED_CANDIDATE_PROVIDER)
  assert.equal(fallback.resolved, 'true')
  assert.equal(fallback.unknown, 'false')
  assert.ok(fallback.channels.includes('candidate.channel'))
  assert.equal(noCross.calls, '1')
  assert.equal(noCross.lastPeer, 'peer-b26')
})

test('B26S03 行解析保留含空格与冒号的拒绝原文', () => {
  const { key, rest } = parseTailRow('content-unsupported status=leased err=web delivery: unsupported content type voice')
  assert.equal(key, 'content-unsupported')
  const fields = parseFlatRow(rest)
  assert.equal(fields.status, 'leased')
  assert.equal(fields.err, EXPECTED_ADAPTER_GATES['content-unsupported'])
})

test('B26S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B26-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.adapterGates, 4)
  assert.equal(report.coverage.adapterCalls, 1)
  assert.equal(report.coverage.networkRequests, 0)
})
