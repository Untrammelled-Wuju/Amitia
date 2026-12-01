import assert from 'node:assert/strict'
import { mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXISTING_SERVICE_IDS,
  EXIT_CONTRACT,
  EXPECTED_FAILURE,
  EXPECTED_GRAPH_ISSUE,
  SOURCE_GUARDS,
  parseRowFields,
  parseRows,
  probeNetworkTokens,
  runGoProbe,
  scanDomainSpec,
  scriptNetworkTokens,
  validateSource
} from '../b27-s02-contract.mjs'
import { cardById, renderEvidence } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B27S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
})

test('B27S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('B27S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B27S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b27-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B27S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b27-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('core_descriptors_builtin.go')))
})

test('B27S02 契约目录无该域 spec 与 descriptor', () => {
  const scan = scanDomainSpec(repoRoot)
  assert.deepEqual(scan.hits, [])
  assert.equal(scan.specFunctions, 1)
  assert.equal(scan.specLiterals, 2)
})

test('B27S02 无内置失败语义为 UNAVAILABLE', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const catalog = parseRowFields(probe.rows.find((row) => row.startsWith('catalog ')))
  const failure = parseRowFields(probe.rows.find((row) => row.startsWith('failure ')))
  const distinct = parseRowFields(probe.rows.find((row) => row.startsWith('distinct ')))
  const graph = parseRowFields(probe.rows.find((row) => row.startsWith('graph ')))
  assert.equal(catalog.count, String(EXISTING_SERVICE_IDS.length))
  assert.equal(catalog.services, EXISTING_SERVICE_IDS.join(','))
  assert.equal(catalog.hasDomainSpec, 'false')
  assert.equal(catalog.hasDomainDescriptor, 'false')
  assert.equal(failure.reason, EXPECTED_FAILURE.reason)
  assert.equal(failure.code, EXPECTED_FAILURE.code)
  assert.equal(failure.category, EXPECTED_FAILURE.category)
  assert.equal(failure.family, EXPECTED_FAILURE.family)
  assert.equal(failure.retryable, EXPECTED_FAILURE.retryable)
  assert.equal(failure.invokerCalls, '0')
  assert.equal(failure.nextCalls, '0')
  assert.equal(distinct.noBuiltinFamily, 'unavailable')
  assert.equal(distinct.unavailableFamily, 'unavailable')
  assert.equal(distinct.sameReason, 'false')
  assert.equal(graph.issue, EXPECTED_GRAPH_ISSUE)
})

test('B27S02 探针行前缀可解析且不混入其他卡', () => {
  const sample = '=== RUN TestX\nb27-s02 catalog count=1\nb27-s03 gate=placement\nPASS'
  const rows = parseRows(sample)
  assert.equal(rows.length, 1)
  assert.ok(rows[0].startsWith('catalog '))
})

test('B27S02 探针与脚本均不含网络调用符号', () => {
  assert.deepEqual(probeNetworkTokens(), [])
  assert.deepEqual(scriptNetworkTokens(), [])
})
