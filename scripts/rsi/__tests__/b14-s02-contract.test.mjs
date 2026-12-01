import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CANDIDATE_SERVICES,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_NOBUILTIN_SENTINEL,
  EXPECTED_REASON,
  EXPECTED_SPECS,
  SOURCE_GUARDS,
  parseRowFields,
  parseRows,
  runGoProbe,
  scanSpecDeclarations,
  tailValue,
  validateSource
} from '../b14-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B14S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
})

test('B14S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 3)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B14S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B14S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b14-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B14S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b14-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('core_descriptors_builtin.go')))
})

test('B14S02 内置 spec 只有 memory.search 且无 agent 域 serviceId', () => {
  const specScan = scanSpecDeclarations(repoRoot)
  assert.deepEqual(specScan.specs, EXPECTED_SPECS)
  assert.deepEqual(specScan.domainHits, [])
  assert.ok(specScan.files > 0)
})

test('B14S02 目录缺席与无内置失败语义逐条可证', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const catalog = parseRowFields(probe.rows.find((row) => row.startsWith('catalog ')))
  assert.equal(catalog.entries, '1')
  assert.equal(catalog.services, 'memory.search')
  const absence = probe.rows.filter((row) => row.startsWith('absence ')).map((row) => parseRowFields(row))
  assert.equal(absence.length, CANDIDATE_SERVICES.length)
  for (const item of absence) assert.equal(item.found, 'false')
  const unavailable = probe.rows.filter((row) => row.startsWith('unavailable ')).map((row) => parseRowFields(row))
  assert.equal(unavailable.length, CANDIDATE_SERVICES.length)
  for (const item of unavailable) {
    assert.equal(item.reason, EXPECTED_REASON)
    assert.equal(item.sentinel, 'true')
    assert.equal(item.retrySafe, 'true')
    assert.equal(item.invokerCalls, '0')
  }
  assert.equal(tailValue(probe.rows.find((row) => row.startsWith('sentinel nobuiltin=')), 'nobuiltin'), EXPECTED_NOBUILTIN_SENTINEL)
})

test('B14S02 行前缀解析不混入其他卡且保留冒号后缀', () => {
  const sample = '=== RUN TestX\nb14-s02 catalog entries=1 services=memory.search\nb15-s02 catalog entries=1\nPASS'
  const rows = parseRows(sample)
  assert.equal(rows.length, 1)
  assert.equal(tailValue('sentinel nobuiltin=providerrouter: 该服务没有任何内置实现', 'nobuiltin'), EXPECTED_NOBUILTIN_SENTINEL)
})

test('B14S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B14-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.catalogServices, 1)
})
