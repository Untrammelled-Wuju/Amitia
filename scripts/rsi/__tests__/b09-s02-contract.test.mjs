import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  DOMAIN_SERVICE_ID,
  DOMAIN_TOKENS,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_ALL_REJECTED,
  EXPECTED_ZERO_PROVIDER,
  SOURCE_GUARDS,
  directoryLeakScan,
  parseRowFields,
  parseRows,
  runGoProbe,
  validateSource
} from '../b09-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B09S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
})

test('B09S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 4)
  assert.deepEqual(DOMAIN_TOKENS, ['reflection.run', 'CoreReflectionSpec'])
})

test('B09S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B09S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b09-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B09S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b09-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('backend/internal/interaction/reflection.go')))
})

test('B09S02 静态层：契约目录零命中本域 token 且 spec 构造器唯一', () => {
  const leak = directoryLeakScan(repoRoot)
  assert.deepEqual(leak.problems, [])
  assert.equal(leak.hits, 0)
  assert.equal(leak.specs, 1)
  assert.deepEqual(leak.specFiles, ['backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'])
  assert.ok(leak.files > 10)
})

test('B09S02 运行层与语义层：无内置实现落在 UNAVAILABLE 家族', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const catalog = parseRowFields(probe.rows.find((row) => row.startsWith('catalog ')))
  const zero = parseRowFields(probe.rows.find((row) => row.startsWith('failure zeroProviders')))
  const rejected = parseRowFields(probe.rows.find((row) => row.startsWith('failure allRejected')))
  const classes = parseRowFields(probe.rows.find((row) => row.startsWith('classes ')))
  assert.equal(catalog.entries, '1')
  assert.equal(catalog.services, 'memory.search')
  assert.equal(catalog.domainPresent, 'false')
  for (const [key, value] of Object.entries(EXPECTED_ZERO_PROVIDER)) assert.equal(zero[key], value)
  for (const [key, value] of Object.entries(EXPECTED_ALL_REJECTED)) assert.equal(rejected[key], value)
  assert.equal(rejected.receiptWritten, 'false')
  assert.equal(classes.routeNoBuiltin, 'true')
  assert.equal(classes.routeUnavailable, 'false')
  assert.ok(classes.reasons.includes('no_builtin'))
  assert.ok(classes.reasons.includes('unavailable'))
  assert.ok(classes.reasons.includes('NO_BUILTIN'))
  assert.ok(classes.reasons.includes('UNAVAILABLE'))
})

test('B09S02 探针输出行前缀可解析且不混入其他卡', () => {
  const sample = '=== RUN TestX\nb09-s02 catalog entries=1\nb09-s03 gate=placement\nPASS'
  const rows = parseRows(sample)
  assert.equal(rows.length, 1)
  assert.ok(rows[0].startsWith('catalog '))
})

test('B09S02 服务号未被伪造进内置目录', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.ok(!probe.log.includes(`${DOMAIN_SERVICE_ID} provider=builtin.core`))
  assert.ok(!probe.log.includes(`services=${DOMAIN_SERVICE_ID}`))
})

test('B09S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w2/B09-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.domainSpecs, 0)
  assert.equal(report.coverage.domainAdapters, 0)
})
