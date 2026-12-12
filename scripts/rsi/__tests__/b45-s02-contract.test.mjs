import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_CATALOG_COUNT,
  EXPECTED_CATALOG_SERVICES,
  EXPECTED_DOMAIN_PROVIDER_ID,
  EXPECTED_NOBUILTIN_REASON,
  SOURCE_GUARDS,
  adapterFiles,
  parseRowFields,
  parseRows,
  runGoProbe,
  specSource,
  validateSource
} from '../b45-s02-contract.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B45S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
})

test('B45S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B45S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B45S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b45-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B45S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b45-s02-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
})

test('B45S02 目录含 memory.search 与 chat.import 且个人数据域仍缺席', () => {
  const spec = specSource(repoRoot)
  assert.equal(spec.specFunctions, 2)
  assert.ok(spec.builtinTokens > 0)
  assert.equal(spec.meshTokens, 0)
  assert.equal(spec.catalogWiring, true)
  const adapters = adapterFiles(repoRoot)
  assert.deepEqual(adapters.files, ['memory_search_adapter.go'])
})

test('B45S02 无内置时以错误值返回且不调用 invoker', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const catalog = parseRowFields(probe.rows.find((row) => row.startsWith('catalog ')))
  assert.equal(catalog.count, EXPECTED_CATALOG_COUNT)
  assert.equal(catalog.services, EXPECTED_CATALOG_SERVICES)
  assert.equal(catalog.domainSpecPresent, 'true')
  assert.equal(catalog.domainProviderId, EXPECTED_DOMAIN_PROVIDER_ID)
  assert.equal(catalog.meshSpecPresent, 'false')
  const nobuiltin = parseRowFields(probe.rows.find((row) => row.startsWith('nobuiltin ')))
  assert.equal(nobuiltin.reason, EXPECTED_NOBUILTIN_REASON)
  assert.equal(nobuiltin.meshReason, EXPECTED_NOBUILTIN_REASON)
  assert.equal(nobuiltin.sentinel, 'true')
  assert.equal(nobuiltin.meshSentinel, 'true')
  assert.equal(nobuiltin.invokerCalls, '0')
  assert.equal(nobuiltin.panicked, 'false')
})

test('B45S02 无内置翻译为不可用语义而不是成功', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const dispatch = parseRowFields(probe.rows.find((row) => row.startsWith('dispatch ')))
  assert.equal(dispatch.status, 'failed')
  assert.equal(dispatch.code, 'not_available')
  assert.equal(dispatch.category, 'availability')
  assert.equal(dispatch.messageHasReason, 'true')
  assert.equal(dispatch.invokerCalls, '0')
})

test('B45S02 路由可用性严格区分 NO_BUILTIN 与 UNAVAILABLE', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const coreMissing = parseRowFields(probe.rows.find((row) => row.startsWith('route coreMissing ')))
  assert.equal(coreMissing.class, 'NO_BUILTIN')
  assert.equal(coreMissing.fallbackBlocked, 'true')
  assert.equal(coreMissing.sentinel, 'true')
  const healthDown = parseRowFields(probe.rows.find((row) => row.startsWith('route healthDown ')))
  assert.equal(healthDown.class, 'UNAVAILABLE')
  assert.equal(healthDown.sentinel, 'true')
})

test('B45S02 探针输出行前缀可解析且不混入其他卡', () => {
  const rows = parseRows('noise\nb45-s02 catalog count=1\nb30-s02 catalog count=1')
  assert.deepEqual(rows, ['catalog count=1'])
})

test('B45S02 已落盘报告通过 schema 校验', () => {
  const reportPath = artifactPath(repoRoot, card)
  if (!existsSync(reportPath)) return
  const report = JSON.parse(readFileSync(reportPath, 'utf8'))
  assert.equal(report.cardId, CARD_ID)
  assert.equal(report.status, 'PASSED')
  assert.deepEqual(verifyReport(report), [])
})
