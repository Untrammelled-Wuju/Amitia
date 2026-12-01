import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CANDIDATE_SERVICES,
  CARD_ID,
  DOMAIN_TOKENS,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_MODEL_NAMES,
  EXPECTED_NIL_REGISTRY_SENTINEL,
  EXPECTED_NOBUILTIN_SENTINEL,
  EXPECTED_PERMISSION_IDENTIFIERS,
  EXPECTED_REASON,
  EXPECTED_SERVICES,
  EXPECTED_SPECS,
  EXPECTED_TOOL_IDS,
  SOURCE_GUARDS,
  parseRowFields,
  scanAcquisitionSurface,
  scanSpecDeclarations,
  tailValue,
  validateSource
} from '../b19-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B19S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
  assert.equal(card.worker, 'w3')
})

test('B19S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 12)
  assert.equal(SOURCE_GUARDS.length, 7)
  assert.equal(ABSENT_GUARDS.length, 4)
  assert.deepEqual(CANDIDATE_SERVICES, ['capability.find', 'capability.acquire', 'capability.search'])
  assert.equal(DOMAIN_TOKENS.length, 4)
  assert.deepEqual(EXPECTED_TOOL_IDS, ['acquisition/capability/find', 'acquisition/capability/acquire'])
  assert.deepEqual(EXPECTED_MODEL_NAMES, ['find_capability', 'acquire_capability'])
})

test('B19S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B19S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 11, status: 'PASSED' })
  assert.ok(text.includes('rows=12 exit=241'))
  assert.equal((text.match(/b19-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B19S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b19-s02-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('acquisition/wiring.go')))
})

test('B19S02 静态层：内置 spec 唯一且本域 token 为 0', () => {
  const specScan = scanSpecDeclarations(repoRoot)
  assert.deepEqual(specScan.specs, EXPECTED_SPECS)
  assert.deepEqual(specScan.domainHits, [])
  assert.ok(specScan.files > 0)
  const surface = scanAcquisitionSurface(repoRoot)
  assert.deepEqual(surface.hits, [])
  assert.equal(surface.files + surface.tagged.length, 48)
  assert.ok(surface.tagged.length > 0)
})

test('B19S02 能力声明与 serviceId 分离', () => {
  const surface = scanAcquisitionSurface(repoRoot)
  const tokens = [...new Set(surface.permissionIdentifiers.map((item) => item.token))].sort()
  assert.deepEqual(tokens, [...EXPECTED_PERMISSION_IDENTIFIERS].sort())
  for (const item of surface.permissionIdentifiers) assert.equal(item.file, 'wiring.go')
})

test('B19S02 行解析保留逐字哨兵文案', () => {
  const rows = [
    'catalog entries=1 services=memory.search',
    'sentinel nobuiltin=providerrouter: 该服务没有任何内置实现',
    'nilRegistry sentinel=acquisition: tool registry is nil',
    'unavailable service=capability.find reason=no_builtin sentinel=true retrySafe=true invokerCalls=0',
    'tools ids=acquisition/capability/find,acquisition/capability/acquire names=find_capability,acquire_capability source=acquisition'
  ]
  assert.equal(tailValue(rows[1], 'nobuiltin'), EXPECTED_NOBUILTIN_SENTINEL)
  assert.equal(tailValue(rows[2], 'sentinel'), EXPECTED_NIL_REGISTRY_SENTINEL)
  const unavailable = parseRowFields(rows[3])
  assert.equal(unavailable.reason, EXPECTED_REASON)
  assert.equal(unavailable.invokerCalls, '0')
  const tools = parseRowFields(rows[4])
  assert.equal(tools.ids, EXPECTED_TOOL_IDS.join(','))
  assert.equal(tools.names, EXPECTED_MODEL_NAMES.join(','))
  assert.equal(parseRowFields(rows[0]).services, EXPECTED_SERVICES.join(','))
})

test('B19S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B19-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.catalogServices, EXPECTED_SERVICES.length)
  assert.equal(report.coverage.candidateServices, CANDIDATE_SERVICES.length)
  assert.equal(report.coverage.toolDefinitions, EXPECTED_TOOL_IDS.length)
  assert.equal(report.coverage.invokerCalls, 0)
  const rows = report.rows.join('\n')
  assert.ok(rows.includes(EXPECTED_NOBUILTIN_SENTINEL))
  assert.ok(rows.includes(EXPECTED_NIL_REGISTRY_SENTINEL))
  assert.ok(rows.includes(EXPECTED_TOOL_IDS[0]))
})
