import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CANDIDATE_SERVICES,
  CARD_ID,
  CONTRACT_DIR,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_CATALOG_ENTRIES,
  EXPECTED_RESOLVABLE,
  EXPECTED_UNAVAILABLE,
  SOURCE_GUARDS,
  contractDirImports,
  parseFlatRow,
  parseRows,
  runGoProbe,
  validateSource
} from '../b20-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B20S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
})

test('B20S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 4)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.deepEqual(EXPECTED_UNAVAILABLE, {
    availability: 'unavailable',
    exposure: 'hidden',
    execution: 'inexecutable',
    visible: 'false',
    executable: 'false',
    reason: 'not_installed/blocking'
  })
})

test('B20S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B20S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b20-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B20S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b20-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('core_descriptors_builtin.go')))
})

test('B20S02 内置目录确认无该域 spec 且候选 ServiceID 零命中', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftover, false)
  const catalog = parseFlatRow(probe.rows.find((row) => row.startsWith('catalog ')))
  const lookups = parseFlatRow(probe.rows.find((row) => row.startsWith('lookups ')))
  assert.equal(catalog.entries, String(EXPECTED_CATALOG_ENTRIES))
  assert.equal(catalog.lifecycleSpecs, '0')
  assert.equal(catalog.eventSpecs, '0')
  assert.equal(lookups.attempted, String(CANDIDATE_SERVICES.length))
  assert.equal(lookups.found, '0')
})

test('B20S02 无内置失败语义为 UNAVAILABLE 且非恒返回', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const unavailable = parseFlatRow(probe.rows.find((row) => row.startsWith('unavailable ')))
  const resolvable = parseFlatRow(probe.rows.find((row) => row.startsWith('resolvable ')))
  const disabled = parseFlatRow(probe.rows.find((row) => row.startsWith('disabled ')))
  for (const [key, value] of Object.entries(EXPECTED_UNAVAILABLE)) assert.equal(unavailable[key], value, key)
  for (const [key, value] of Object.entries(EXPECTED_RESOLVABLE)) assert.equal(resolvable[key], value, key)
  assert.equal(disabled.availability, 'unavailable')
  assert.equal(disabled.visible, 'false')
  assert.ok(disabled.reason.startsWith('extension_disabled/'))
})

test('B20S02 契约目录不得反向依赖实现包', () => {
  const result = contractDirImports(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.deepEqual(result.hits, [])
  assert.ok(existsSync(resolve(repoRoot, CONTRACT_DIR)))
})

test('B20S02 探针输出行前缀可解析且不混入其他卡', () => {
  const sample = '=== RUN TestX\nb20-s02 catalog entries=1\nb20-s01 entries=187\nPASS'
  const rows = parseRows(sample)
  assert.equal(rows.length, 1)
  assert.ok(rows[0].startsWith('catalog '))
})

test('B20S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B20-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.services, 0)
  assert.equal(report.coverage.catalogEntries, EXPECTED_CATALOG_ENTRIES)
})
