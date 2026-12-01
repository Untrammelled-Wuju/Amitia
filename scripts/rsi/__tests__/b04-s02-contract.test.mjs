import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  DOMAIN_SERVICE_ID,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_CATALOG_SERVICES,
  EXPECTED_DISPATCH_CODE,
  EXPECTED_NOBUILTIN_REASON,
  EXPECTED_ROUTE_CORE_CLASS,
  EXPECTED_ROUTE_DOWN_CLASS,
  EXPECTED_SPEC_COUNT,
  SOURCE_GUARDS,
  adapterFiles,
  countSpecs,
  parseRowFields,
  parseRows,
  runGoProbe,
  specSource,
  validateSource
} from '../b04-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

let cachedProbe = null

function probe() {
  if (!cachedProbe) cachedProbe = runGoProbe(repoRoot)
  return cachedProbe
}

test('B04S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
})

test('B04S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B04S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B04S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b04-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B04S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b04-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('core_descriptors_builtin.go')))
})

test('B04S02 目录里确实没有删除域 spec 且只有 memory.search', () => {
  const spec = specSource(repoRoot)
  assert.equal(spec.specFunctions, EXPECTED_SPEC_COUNT)
  assert.equal(spec.catalogWiring, true)
  assert.equal(spec.domainTokens, 0)
  const adapters = adapterFiles(repoRoot)
  assert.deepEqual(adapters.files, ['memory_search_adapter.go'])
  assert.equal(countSpecs(repoRoot), EXPECTED_SPEC_COUNT)
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const catalog = parseRowFields(result.rows.find((row) => row.startsWith('catalog ')))
  assert.equal(catalog.services, EXPECTED_CATALOG_SERVICES)
  assert.equal(catalog.count, '1')
  assert.equal(catalog.domainSpecPresent, 'false')
  assert.equal(catalog.domainProviderId, '')
})

test('B04S02 无内置时以错误值返回且不调用 invoker', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const noBuiltin = parseRowFields(result.rows.find((row) => row.startsWith('nobuiltin ')))
  assert.equal(noBuiltin.reason, EXPECTED_NOBUILTIN_REASON)
  assert.equal(noBuiltin.sentinel, 'true')
  assert.equal(noBuiltin.panicked, 'false')
  assert.equal(noBuiltin.invokerCalls, '0')
  assert.equal(noBuiltin.errPresent, 'true')
  assert.equal(noBuiltin.traceService, DOMAIN_SERVICE_ID)
})

test('B04S02 无内置翻译为不可用语义而不是成功', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const dispatch = parseRowFields(result.rows.find((row) => row.startsWith('dispatch ')))
  assert.equal(dispatch.status, 'failed')
  assert.equal(dispatch.code, EXPECTED_DISPATCH_CODE)
  assert.equal(dispatch.category, 'availability')
  assert.equal(dispatch.retryable, 'true')
  assert.equal(dispatch.messageHasReason, 'true')
  assert.equal(dispatch.invokerCalls, '0')
})

test('B04S02 路由可用性把无内置与不可用分档', () => {
  const result = probe()
  assert.equal(result.status, 0, result.log)
  const core = parseRowFields(result.rows.find((row) => row.startsWith('route coreMissing ')))
  const down = parseRowFields(result.rows.find((row) => row.startsWith('route healthDown ')))
  assert.equal(core.class, EXPECTED_ROUTE_CORE_CLASS)
  assert.equal(core.fallbackBlocked, 'true')
  assert.equal(core.sentinel, 'true')
  assert.equal(down.class, EXPECTED_ROUTE_DOWN_CLASS)
  assert.equal(down.sentinel, 'true')
})

test('B04S02 探针输出行前缀可解析且不混入其他卡', () => {
  const sample = '=== RUN TestX\nb04-s02 nobuiltin reason=no_builtin\nb04-s03 gate=placement\nb05-s02 nobuiltin reason=no_builtin\nPASS'
  const rows = parseRows(sample)
  assert.equal(rows.length, 1)
  assert.ok(rows[0].startsWith('nobuiltin '))
})

test('B04S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w1/B04-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.domainSpec, 0)
  assert.equal(report.coverage.domainTokens, 0)
  assert.equal(report.coverage.dispatchCode, EXPECTED_DISPATCH_CODE)
  assert.equal(DOMAIN_SERVICE_ID, 'memory.delete')
})
