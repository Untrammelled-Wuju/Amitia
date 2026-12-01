import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CANDIDATE_SERVICES,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_EXECUTOR_CODE,
  EXPECTED_EXECUTOR_MESSAGE,
  EXPECTED_NOBUILTIN_SENTINEL,
  EXPECTED_REASON,
  EXPECTED_SERVICES,
  EXPECTED_SPECS,
  SOURCE_GUARDS,
  parseExecutorRow,
  parseRowFields,
  scanCapabilityServiceIDs,
  scanSpecDeclarations,
  validateSource
} from '../b16-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B16S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
  assert.equal(card.worker, 'w3')
})

test('B16S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 9)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 4)
  assert.deepEqual(CANDIDATE_SERVICES, ['tool.invoke', 'tool.execute', 'tool.receipt'])
  assert.deepEqual(EXPECTED_SERVICES, ['memory.search'])
})

test('B16S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B16S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=9 exit=241'))
  assert.equal((text.match(/b16-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B16S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b16-s02-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('core_descriptors_builtin.go')))
})

test('B16S02 静态层：内置 spec 唯一且本域 token 为 0', () => {
  const specScan = scanSpecDeclarations(repoRoot)
  assert.deepEqual(specScan.specs, EXPECTED_SPECS)
  assert.deepEqual(specScan.domainHits, [])
  assert.ok(specScan.files > 0)
  const capabilityScan = scanCapabilityServiceIDs(repoRoot)
  assert.deepEqual(capabilityScan.hits, [])
  assert.ok(capabilityScan.files > 0)
})

test('B16S02 执行面拒绝行解析逐字可靠', () => {
  const row = 'status=failed code=runtime_unavailable outputEmpty=true message=no adapter registry configured'
  const fields = parseExecutorRow(row)
  assert.equal(fields.status, 'failed')
  assert.equal(fields.code, EXPECTED_EXECUTOR_CODE)
  assert.equal(fields.outputEmpty, 'true')
  assert.equal(fields.message, EXPECTED_EXECUTOR_MESSAGE)
})

test('B16S02 无内置失败行解析保留 reason 与计数', () => {
  const fields = parseRowFields('service=tool.invoke reason=no_builtin sentinel=true retrySafe=true invokerCalls=0')
  assert.equal(fields.service, 'tool.invoke')
  assert.equal(fields.reason, EXPECTED_REASON)
  assert.equal(fields.sentinel, 'true')
  assert.equal(fields.retrySafe, 'true')
  assert.equal(fields.invokerCalls, '0')
})

test('B16S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B16-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.catalogServices, EXPECTED_SERVICES.length)
  assert.equal(report.coverage.candidateServices, CANDIDATE_SERVICES.length)
  assert.equal(report.coverage.invokerCalls, 0)
  assert.equal(report.coverage.executorRefusals, 1)
  assert.ok(report.rows.some((row) => row.includes(EXPECTED_NOBUILTIN_SENTINEL)))
  assert.ok(report.rows.some((row) => row.includes(EXPECTED_EXECUTOR_MESSAGE)))
})
