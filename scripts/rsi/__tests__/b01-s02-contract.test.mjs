import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  ADAPTER_FILE,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_CONTRACT_HASH,
  EXPECTED_SERVICE_ID,
  SOURCE_GUARDS,
  listGoFiles,
  parseRowFields,
  parseRows,
  readConst,
  runGoProbe,
  validateSource
} from '../b01-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B01S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
})

test('B01S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 4)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B01S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B01S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b01-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B01S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b01-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('core_descriptors_builtin.go')))
})

test('B01S02 契约三元组可解析且与登记基线一致', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const service = parseRowFields(probe.rows.find((row) => row.startsWith('service=')))
  const stable = parseRowFields(probe.rows.find((row) => row.startsWith('stable ')))
  assert.equal(service.service, EXPECTED_SERVICE_ID)
  assert.equal(service.catalogHash, EXPECTED_CONTRACT_HASH)
  assert.equal(service.recomputed, EXPECTED_CONTRACT_HASH)
  assert.equal(stable.catalogHashEqualsRecomputed, 'true')
  assert.equal(stable.scopeOrderIndependent, 'true')
  assert.equal(service.scopes, 'conversation+device')
  assert.equal(service.placement, 'device')
  assert.equal(service.permissions, 'memory.read:low')
})

test('B01S02 适配器 ServiceID 与 spec 一致且默认构建不编译', () => {
  const spec = readConst(repoRoot, 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go', /CoreMemorySearchServiceID = "([^"]+)"/)
  const adapter = readConst(repoRoot, ADAPTER_FILE, /MemorySearchServiceID\s+= "([^"]+)"/)
  assert.equal(spec, EXPECTED_SERVICE_ID)
  assert.equal(adapter, spec)
  const head = readFileSync(resolve(repoRoot, ADAPTER_FILE), 'utf8').split('\n')[0].trim()
  assert.equal(head, '//go:build rsi_coreadapter')
  const plain = listGoFiles(repoRoot, '')
  const tagged = listGoFiles(repoRoot, 'rsi_coreadapter')
  assert.equal(plain.status, 0, plain.log)
  assert.equal(tagged.status, 0, tagged.log)
  assert.ok(!plain.files.includes('memory_search_adapter.go'))
  assert.ok(tagged.files.includes('memory_search_adapter.go'))
})

test('B01S02 探针输出行前缀可解析且不混入其他卡', () => {
  const sample = '=== RUN TestX\nb01-s02 service=memory.search\nb01-s03 gate=placement\nPASS'
  const rows = parseRows(sample)
  assert.equal(rows.length, 1)
  assert.ok(rows[0].startsWith('service='))
})

test('B01S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w1/B01-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'Builtin')
})
