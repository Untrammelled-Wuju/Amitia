import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_DISPATCH_KINDS,
  EXPECTED_LAYOUTS,
  EXPECTED_MUTABLE_BUCKETS,
  EXPECTED_STYLE_STATES,
  SOURCE_GUARDS,
  countCoreServiceIds,
  runDynamicSchemaContractProbe,
  validateSource
} from '../b42-s02-contract.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B42S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
  assert.equal(card.negative, 'N1')
})

test('B42S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 7)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B42S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B42S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 6, status: 'PASSED' })
  assert.ok(text.includes('rows=7 exit=241'))
  assert.equal((text.match(/b42-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B42S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b42-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('ui_boundary_policy.dart')))
})

test('B42S02 Core 目录仅含 memory.search 且无动态 Schema 服务', () => {
  const services = countCoreServiceIds(repoRoot)
  assert.deepEqual(services, ['CoreMemorySearchServiceID'])
})

test('B42S02 五种派发模式与九种安全布局精确冻结', () => {
  const probe = runDynamicSchemaContractProbe(repoRoot)
  assert.deepEqual(probe.dispatchKinds, EXPECTED_DISPATCH_KINDS)
  assert.deepEqual(probe.layouts, EXPECTED_LAYOUTS)
})

test('B42S02 样式可变桶与七种状态精确冻结', () => {
  const probe = runDynamicSchemaContractProbe(repoRoot)
  assert.deepEqual(probe.buckets, EXPECTED_MUTABLE_BUCKETS)
  assert.deepEqual(probe.states, EXPECTED_STYLE_STATES)
})

test('B42S02 动态页面白名单字段共九项', () => {
  const probe = runDynamicSchemaContractProbe(repoRoot)
  assert.equal(probe.pageFields.length, 9)
  assert.ok(probe.pageFields.includes('slotId'))
  assert.ok(probe.pageFields.includes('fallbackPolicy'))
})

test('B42S02 已落盘报告通过 schema 校验', () => {
  const reportFile = artifactPath(repoRoot, card)
  if (!existsSync(reportFile)) return
  const report = JSON.parse(readFileSync(reportFile, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
})
