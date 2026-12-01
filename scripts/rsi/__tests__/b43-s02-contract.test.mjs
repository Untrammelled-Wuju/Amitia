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
  EXPECTED_ROUTE_CAPABILITIES,
  SOURCE_GUARDS,
  countCoreServiceIds,
  resolveBuiltinCapabilityContract,
  runContractProbe,
  validateSource
} from '../b43-s02-contract.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B43S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
  assert.equal(card.negative, 'N1')
})

test('B43S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 5)
  assert.equal(SOURCE_GUARDS.length, 4)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_ROUTE_CAPABILITIES.length, 12)
})

test('B43S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B43S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 5, status: 'PASSED' })
  assert.ok(text.includes('rows=5 exit=241'))
  assert.equal((text.match(/b43-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B43S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b43-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('route_surface_provider_host.dart')))
})

test('B43S02 Core 目录仅含 memory.search 且无插件页能力', () => {
  assert.deepEqual(countCoreServiceIds(repoRoot), ['CoreMemorySearchServiceID'])
})

test('B43S02 /chat 与 /settings/ui-providers 永久返回 null 免接管', () => {
  assert.equal(resolveBuiltinCapabilityContract('/chat'), null)
  assert.equal(resolveBuiltinCapabilityContract('/settings/ui-providers'), null)
})

test('B43S02 十二类业务路由能力映射完全精确', () => {
  const probe = runContractProbe(repoRoot)
  for (const item of probe.mappings) {
    assert.equal(item.actual, item.capability, item.route)
  }
})

test('B43S02 开放扩展子路径允许而根路径与安全恢复页受保护', () => {
  const probe = runContractProbe(repoRoot)
  assert.equal(probe.openExtensionAllowed, true)
  assert.equal(probe.rootExtensionProtected, true)
  assert.equal(probe.uiProvidersProtected, true)
})

test('B43S02 已落盘报告通过 schema 校验', () => {
  const reportFile = artifactPath(repoRoot, card)
  if (!existsSync(reportFile)) return
  const report = JSON.parse(readFileSync(reportFile, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
})
