import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CANDIDATE_SERVICES,
  CARD_ID,
  DISPATCH_SERVICE,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_CATALOG_ENTRIES,
  EXPECTED_EMPTY_CHANNEL,
  EXPECTED_NO_BUILTIN,
  EXPECTED_PROVIDER_UNAVAILABLE,
  NETWORK_TOKENS,
  SOURCE_GUARDS,
  parseFlatRow,
  parseRows,
  probeNetworkProblems,
  runGoProbe,
  selfSourceProblems,
  validateSource
} from '../b26-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B26S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
})

test('B26S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(CANDIDATE_SERVICES.length, 5)
  assert.equal(EXPECTED_CATALOG_ENTRIES, 2)
  assert.equal(DISPATCH_SERVICE, 'channel.provider')
})

test('B26S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B26S02 脚本与探针源码都不含网络调用', () => {
  assert.deepEqual(selfSourceProblems(), [])
  assert.deepEqual(probeNetworkProblems(), [])
  const text = readFileSync(resolve(repoRoot, 'scripts/rsi/b26-s02-contract.mjs'), 'utf8')
  for (const token of NETWORK_TOKENS) assert.equal(text.includes(token), false)
})

test('B26S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b26-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B26S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b26-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('core_descriptors_builtin.go')))
  assert.ok(problems.some((item) => item.includes('channel_registry.go')))
})

test('B26S02 内置目录只有一条且本域零 spec 零命中', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftover, false)
  const catalog = parseFlatRow(probe.rows.find((row) => row.startsWith('catalog ')))
  const lookups = parseFlatRow(probe.rows.find((row) => row.startsWith('lookups ')))
  assert.equal(catalog.entries, String(EXPECTED_CATALOG_ENTRIES))
  assert.equal(catalog.domainSpecs, '0')
  assert.equal(lookups.attempted, String(CANDIDATE_SERVICES.length))
  assert.equal(lookups.found, '0')
})

test('B26S02 空图派发 channel.provider 返回 no_builtin 且零调用', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const dispatch = parseFlatRow(probe.rows.find((row) => row.startsWith('dispatch ')))
  assert.equal(dispatch.service, DISPATCH_SERVICE)
  assert.equal(dispatch.reason, EXPECTED_NO_BUILTIN)
  assert.equal(dispatch.sentinel, 'true')
  assert.equal(dispatch.invokerCalls, '0')
})

test('B26S02 无内置时是 UNAVAILABLE 而不是误发', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const provider = parseFlatRow(probe.rows.find((row) => row.startsWith('provider ')))
  const providerFirst = parseFlatRow(probe.rows.find((row) => row.startsWith('provider-first ')))
  const providerEmpty = parseFlatRow(probe.rows.find((row) => row.startsWith('provider-empty ')))
  const providerHas = parseFlatRow(probe.rows.find((row) => row.startsWith('provider-has ')))
  const resolved = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve ')))
  const resolveWeb = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve-web ')))
  assert.equal(provider.unavailable, '2')
  assert.equal(providerFirst.err, EXPECTED_PROVIDER_UNAVAILABLE)
  assert.equal(providerEmpty.err, EXPECTED_EMPTY_CHANNEL)
  assert.equal(providerHas.web, 'false')
  assert.equal(providerHas.im, 'false')
  assert.equal(resolved.channels, 'web')
  assert.equal(resolved.web, 'true')
  assert.equal(resolved.unknown, 'false')
  assert.equal(resolved.fallbackSame, 'true')
  assert.equal(resolveWeb.name, 'web')
  assert.equal(resolveWeb.providerInstance, 'builtin.channel.web')
})

test('B26S02 行解析保留中文与错误尾串', () => {
  const fields = parseFlatRow('provider-first err=channel provider registry unavailable')
  assert.equal(fields.err, EXPECTED_PROVIDER_UNAVAILABLE)
  const rows = parseRows('noise\nb26-s02 catalog entries=1 domainSpecs=0\n')
  assert.deepEqual(rows, ['catalog entries=1 domainSpecs=0'])
})

test('B26S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B26-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.catalogEntries, 2)
  assert.equal(report.coverage.unavailableProbes, 2)
  assert.equal(report.coverage.networkRequests, 0)
})
