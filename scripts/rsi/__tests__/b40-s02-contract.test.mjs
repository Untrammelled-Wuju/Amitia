import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  DOMAIN_PAGE_ROUTE,
  DOMAIN_PAGE_URL,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  SOURCE_GUARDS,
  countCoreServiceIds,
  runBuiltinContractProbe,
  validateSource
} from '../b40-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B40S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
  assert.equal(card.negative, 'N1')
})

test('B40S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 7)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B40S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B40S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 12, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b40-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B40S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b40-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('builtinRoutes.ts')))
})

test('B40S02 内建扩展页宿主是内建路由表里的普通路由', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  assert.ok(probe.domainRoute, DOMAIN_PAGE_ROUTE)
  assert.ok(String(probe.domainRoute.component).includes('ExtensionPageHost'))
  assert.ok(probe.table.paths.has('/extensions'))
  assert.ok(probe.table.routes.length > 80)
})

test('B40S02 本域 Surface 与导航目标全部可解析', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  assert.equal(probe.surface, 'surface.extension')
  assert.equal(probe.containerSurface, 'surface.extension')
  assert.equal(probe.titleMatches, true)
  assert.ok(probe.nav.items.length >= 6)
  assert.ok(probe.capabilities.includes('page.provider'))
  assert.ok(probe.capabilities.includes('extension.page'))
})

test('B40S02 插件无法无授权顶掉内建入口', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  assert.deepEqual(probe.keptHostile, [])
  assert.ok(probe.resolution.every((row) => row.endsWith('builtin-render')))
  assert.ok(probe.unauthorizedResolution.every((row) => row.endsWith('builtin-render')))
  assert.equal(probe.openShadowed, false)
  assert.ok(probe.protectedRows.every((row) => row.endsWith('=true')))
})

test('B40S02 插槽归属闸原文一致', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  assert.equal(probe.undeclared, 'client slot character.detail.action is not declared')
  assert.equal(probe.crossOwner, 'child slot chat.header.action belongs to chat.sidebar.panel, not extension.page.main')
  assert.equal(probe.escape, 'child slot com.example.b40.child cannot escape parent scope session')
})

test('B40S02 Core 侧没有插件 UI 宿主能力声明', () => {
  const core = countCoreServiceIds(repoRoot)
  assert.equal(core.declared, 1)
  assert.equal(core.uiServiceIds, 0)
  assert.equal(core.hostServiceIds, 0)
})

test('B40S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B40-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.uiServiceIds, 0)
  assert.equal(report.coverage.acceptedPluginRoutes, 0)
  assert.ok(report.coverage.rejectedPluginRoutes > 0)
})
