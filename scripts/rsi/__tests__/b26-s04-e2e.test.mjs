import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  DISPATCH_SERVICES,
  EVIDENCE_ROWS,
  EXIT_E2E,
  EXPECTED_NO_ADAPTER,
  EXPECTED_NO_BUILTIN,
  EXPECTED_PROVIDER_DOWN,
  SOURCE_GUARDS,
  caseRows,
  parseCaseRow,
  probeNetworkProblems,
  runGoProbe,
  selfSourceProblems,
  validateSource
} from '../b26-s04-e2e.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B26S04 退出码等于失败面 E2E 登记值', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
})

test('B26S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.deepEqual(DISPATCH_SERVICES, ['channel.provider', 'channel.send'])
})

test('B26S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B26S04 脚本与探针源码都不含网络调用', () => {
  assert.deepEqual(selfSourceProblems(), [])
  assert.deepEqual(probeNetworkProblems(), [])
})

test('B26S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b26-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B26S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b26-s04-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('channel_registry.go')))
  assert.ok(problems.some((item) => item.includes('worker.go')))
})

test('B26S04 两次空图派发都是 no_builtin 且零调用', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftover, false)
  const cases = caseRows(probe.rows)
  assert.equal(cases.router.length, DISPATCH_SERVICES.length)
  const expected = DISPATCH_SERVICES
  cases.router.forEach((row, index) => {
    assert.equal(row.service, expected[index])
    assert.equal(row.reason, EXPECTED_NO_BUILTIN)
    assert.equal(row.sentinel, 'true')
    assert.equal(row.invokerCalls, '0')
  })
})

test('B26S04 真实投递链路只发一次且重复提交被拒', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.submit[0].inserted, 'true')
  assert.equal(cases.submit[0].duplicateInserted, 'false')
  assert.equal(cases.pipeline[0].status, 'sent')
  assert.equal(cases.pipeline[0].sentAt, 'true')
  assert.equal(cases.pipeline[0].retryCount, '0')
  assert.equal(cases.pipeline[0].leaseTokenCleared, 'true')
})

test('B26S04 无适配器与 provider 不可用都不得误发', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases['unknown-channel'][0].status, 'retry')
  assert.equal(cases['unknown-channel'][0].sentAt, 'false')
  assert.equal(cases['unknown-channel'][0].adapterCalls, '0')
  assert.equal(cases['unknown-channel'][0].retryCount, '1')
  assert.equal(cases['unknown-channel'][0].err, EXPECTED_NO_ADAPTER)
  assert.equal(cases['provider-down'][0].status, 'retry')
  assert.equal(cases['provider-down'][0].sentAt, 'false')
  assert.equal(cases['provider-down'][0].adapterCalls, '0')
  assert.equal(cases['provider-down'][0].retryCount, '1')
  assert.equal(cases['provider-down'][0].err, EXPECTED_PROVIDER_DOWN)
})

test('B26S04 回退解析与清理均到位', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.fallback[0].resolved, 'true')
  assert.equal(cases.fallback[0].providerInstance, 'builtin.channel.web')
  assert.ok(cases.fallback[0].channels.includes('web'))
  assert.equal(cases.teardown[0].adapterCalls, '0')
  assert.equal(cases.teardown[0].dbsClosed, '3')
})

test('B26S04 行解析保留含空格与冒号的拒绝原文', () => {
  const fields = parseCaseRow('status=retry retryCount=1 err=channel provider unavailable: builtin.channel.web')
  assert.equal(fields.status, 'retry')
  assert.equal(fields.retryCount, '1')
  assert.equal(fields.err, EXPECTED_PROVIDER_DOWN)
  const cases = caseRows(['teardown adapterCalls=0 dbsClosed=3'])
  assert.equal(cases.teardown[0].dbsClosed, '3')
})

test('B26S04 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B26-S04.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 243)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.noBuiltinProbes, DISPATCH_SERVICES.length)
  assert.equal(report.coverage.sent, 1)
  assert.equal(report.coverage.networkRequests, 0)
})
