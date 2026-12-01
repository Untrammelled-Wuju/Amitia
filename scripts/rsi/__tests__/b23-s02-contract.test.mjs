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
  EXPECTED_CATALOG_ENTRIES,
  EXPECTED_ENTRY_BASE,
  EXPECTED_ESCAPE,
  EXPECTED_MISMATCH,
  EXPECTED_NO_BUILTIN,
  SOURCE_GUARDS,
  parseFlatRow,
  parseRows,
  runGoProbe,
  validateSource
} from '../b23-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B23S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
})

test('B23S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 4)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(CANDIDATE_SERVICES.length, 5)
  assert.equal(EXPECTED_CATALOG_ENTRIES, 1)
})

test('B23S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B23S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 6, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b23-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B23S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b23-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('core_descriptors_builtin.go')))
  assert.ok(problems.some((item) => item.includes('entry.go')))
})

test('B23S02 内置目录只有一条且本域零 spec 零命中', () => {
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

test('B23S02 空服务图派发返回 no_builtin 且零调用', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const dispatch = parseFlatRow(probe.rows.find((row) => row.startsWith('dispatch ')))
  assert.equal(dispatch.service, 'task.run')
  assert.equal(dispatch.reason, EXPECTED_NO_BUILTIN)
  assert.equal(dispatch.sentinel, 'true')
  assert.equal(dispatch.invokerCalls, '0')
})

test('B23S02 无内置不等于全不可用：真实入口可解析且拒绝原文保留', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const resolved = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve ')))
  const mismatch = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve-mismatch ')))
  const escape = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve-escape ')))
  assert.equal(resolved.ok, 'true')
  assert.equal(resolved.base, EXPECTED_ENTRY_BASE)
  assert.equal(mismatch.err, EXPECTED_MISMATCH)
  assert.equal(escape.err, EXPECTED_ESCAPE)
})

test('B23S02 行解析保留中文与错误尾串', () => {
  const fields = parseFlatRow('resolve ok=true base=main.js')
  assert.equal(fields.ok, 'true')
  assert.equal(fields.base, 'main.js')
  const withErr = parseFlatRow('resolve-mismatch err=任务入口源码已变化，请重新安装或确认插件版本')
  assert.equal(withErr.err, EXPECTED_MISMATCH)
  const rows = parseRows('noise\nb23-s02 catalog entries=1 domainSpecs=0\n')
  assert.deepEqual(rows, ['catalog entries=1 domainSpecs=0'])
})

test('B23S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B23-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.catalogEntries, 1)
  assert.equal(report.coverage.unavailableProbes, 2)
})
