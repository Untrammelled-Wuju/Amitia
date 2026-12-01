import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_CAPABILITIES,
  EXPECTED_CATEGORIES,
  SOURCE_GUARDS,
  countCoreServiceIds,
  parseSettingsCategories,
  resolveSettingsCapability,
  runContractProbe,
  validateSource
} from '../b49-s02-contract.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B49S02 退出码与失败面一致', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
  assert.equal(card.negative, 'N1')
})

test('B49S02 守卫与证据数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 6)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_CATEGORIES.length, 6)
})

test('B49S02 源码守卫全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B49S02 缺失锚点必须失败', () => {
  const root = mkdtempSync(tmpdir())
  assert.ok(validateSource(root).some((item) => item.includes('缺少锚点文件')))
})

test('B49S02 Core 目录没有 Flutter 设置能力', () => {
  assert.deepEqual(countCoreServiceIds(repoRoot), ['CoreMemorySearchServiceID'])
})

test('B49S02 设置分类顺序稳定', () => {
  assert.deepEqual(parseSettingsCategories(repoRoot), EXPECTED_CATEGORIES)
})

test('B49S02 设置能力与恢复页契约稳定', () => {
  const probe = runContractProbe(repoRoot)
  assert.ok(EXPECTED_CAPABILITIES.every((capability) => probe.capabilities.includes(capability)))
  assert.equal(resolveSettingsCapability('/settings'), 'settings.shell')
  assert.equal(resolveSettingsCapability('/settings/system'), 'settings.section')
  assert.equal(resolveSettingsCapability('/settings/ui-providers'), null)
})

test('B49S02 设置路由 Surface 与保护面完整', () => {
  const probe = runContractProbe(repoRoot)
  assert.ok(probe.mappings.every((item) => item.surfaceId.startsWith('surface.settings.')))
  assert.ok(probe.mappings.every((item) => item.protected))
})

test('B49S02 渲染包含全部证据行', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 9, status: 'PASSED' })
  assert.ok(text.includes('rows=6 exit=241'))
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B49S02 报告通过 schema 校验', () => {
  const path = artifactPath(repoRoot, card)
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.categoryCount, EXPECTED_CATEGORIES.length)
})
