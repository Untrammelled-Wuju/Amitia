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
  EXPECTED_NOBUILTIN_REASON,
  SOURCE_GUARDS,
  adapterFiles,
  parseRowFields,
  parseRows,
  runGoProbe,
  specSource,
  validateSource
} from '../b37-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B37S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
})

test('B37S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B37S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B37S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b37-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B37S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b37-s02-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
})

test('B37S02 目录里确实没有 UI Agent spec 且只有 memory.search', () => {
  const spec = specSource(repoRoot)
  assert.equal(spec.specFunctions, 1)
  assert.equal(spec.domainTokens, 0)
  assert.equal(spec.catalogWiring, true)
  const adapters = adapterFiles(repoRoot)
  assert.deepEqual(adapters.files, ['memory_search_adapter.go'])
})

test('B37S02 无内置时以错误值返回且不调用 invoker', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const catalog = parseRowFields(probe.rows.find((row) => row.startsWith('catalog ')))
  assert.equal(catalog.count, EXPECTED_CATALOG_COUNT)
  assert.equal(catalog.services, EXPECTED_CATALOG_SERVICES)
  assert.equal(catalog.domainSpecPresent, 'false')
  assert.equal(catalog.planSpecPresent, 'false')
  const nobuiltin = parseRowFields(probe.rows.find((row) => row.startsWith('nobuiltin ')))
  assert.equal(nobuiltin.reason, EXPECTED_NOBUILTIN_REASON)
  assert.equal(nobuiltin.planReason, EXPECTED_NOBUILTIN_REASON)
  assert.equal(nobuiltin.sentinel, 'true')
  assert.equal(nobuiltin.planSentinel, 'true')
  assert.equal(nobuiltin.invokerCalls, '0')
  assert.equal(nobuiltin.panicked, 'false')
})

test('B37S02 无内置翻译为不可用语义而不是成功', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const dispatch = parseRowFields(probe.rows.find((row) => row.startsWith('dispatch ')))
  assert.equal(dispatch.status, 'failed')
  assert.equal(dispatch.code, 'not_available')
  assert.equal(dispatch.category, 'availability')
  assert.equal(dispatch.messageHasReason, 'true')
  assert.equal(dispatch.invokerCalls, '0')
})

test('B37S02 路由可用性把无内置与不可用分档', () => {
  const probe = runGoProbe(repoRoot)
  const core = parseRowFields(probe.rows.find((row) => row.startsWith('route coreMissing ')))
  const down = parseRowFields(probe.rows.find((row) => row.startsWith('route healthDown ')))
  assert.equal(core.class, 'NO_BUILTIN')
  assert.equal(core.fallbackBlocked, 'true')
  assert.equal(core.sentinel, 'true')
  assert.equal(down.class, 'UNAVAILABLE')
  assert.equal(down.sentinel, 'true')
})

test('B37S02 探针输出行前缀可解析且不混入其他卡', () => {
  const rows = parseRows('unrelated line\nb37-s02 catalog count=1\nb32-s02 catalog count=1\nb37-s02 nobuiltin reason=no_builtin')
  assert.deepEqual(rows, ['catalog count=1', 'nobuiltin reason=no_builtin'])
})

test('B37S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B37-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
})
