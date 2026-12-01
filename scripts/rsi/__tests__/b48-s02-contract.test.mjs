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
  SOURCE_GUARDS,
  capabilityForSettingsRoute,
  countCoreServiceIds,
  runContractProbe,
  validateSource
} from '../b48-s02-contract.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B48S02 退出码与失败面一致', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
  assert.equal(card.negative, 'N1')
})

test('B48S02 守卫与证据数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 6)
  assert.equal(SOURCE_GUARDS.length, 7)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.deepEqual(EXPECTED_CAPABILITIES, ['settings.shell', 'settings.section'])
})

test('B48S02 源码守卫全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B48S02 缺失锚点必须失败', () => {
  const root = mkdtempSync(tmpdir())
  assert.ok(validateSource(root).some((item) => item.includes('缺少锚点文件')))
})

test('B48S02 Core 目录没有设置能力', () => {
  assert.deepEqual(countCoreServiceIds(repoRoot), ['CoreMemorySearchServiceID'])
})

test('B48S02 设置路由能力映射稳定', () => {
  const probe = runContractProbe(repoRoot)
  assert.equal(probe.mappings.length, 27)
  assert.equal(capabilityForSettingsRoute('/settings'), 'settings.shell')
  assert.equal(capabilityForSettingsRoute('/settings/system'), 'settings.section')
  assert.equal(capabilityForSettingsRoute('/settings/ui-providers'), null)
  assert.ok(probe.mappings.every((item) => item.capability === capabilityForSettingsRoute(item.route)))
})

test('B48S02 设置能力与 Surface 契约完整', () => {
  const probe = runContractProbe(repoRoot)
  assert.ok(EXPECTED_CAPABILITIES.every((capability) => probe.capabilities.includes(capability)))
  assert.ok(probe.mappings.every((item) => item.surfaceId.startsWith('surface.settings.')))
})

test('B48S02 所有设置路由受保护', () => {
  const probe = runContractProbe(repoRoot)
  assert.ok(probe.mappings.every((item) => item.protected))
  assert.equal(probe.openSettingsBlocked, true)
})

test('B48S02 恢复页保持不可接管', () => {
  const probe = runContractProbe(repoRoot)
  const recovery = probe.mappings.find((item) => item.route === '/settings/ui-providers')
  assert.equal(recovery?.capability, null)
  assert.equal(recovery?.protected, true)
})

test('B48S02 渲染包含全部证据行', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=6 exit=241'))
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B48S02 报告通过 schema 校验', () => {
  const path = artifactPath(repoRoot, card)
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.settingsRoutes, 27)
})
