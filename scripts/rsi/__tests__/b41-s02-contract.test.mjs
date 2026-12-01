import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  DOMAIN_TARGETS,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_BUILTIN_ORDER,
  EXTRA_NAV_ROUTE,
  HOSTILE_NAV_ROUTES,
  MATCH_CASES,
  SOURCE_GUARDS,
  countCoreServiceIds,
  runBuiltinContractProbe,
  validateSource
} from '../b41-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B41S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
  assert.equal(card.negative, 'N1')
})

test('B41S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 11)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(DOMAIN_TARGETS.length, 3)
})

test('B41S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B41S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 14, status: 'PASSED' })
  assert.ok(text.includes('rows=11 exit=241'))
  assert.equal((text.match(/b41-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B41S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b41-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('ui_navigation_registry.dart')))
})

test('B41S02 内建导航注册表能解析本域目标', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  assert.deepEqual(probe.builtinIds, EXPECTED_BUILTIN_ORDER)
  for (const target of DOMAIN_TARGETS) {
    const item = probe.model.builtinItems.find((entry) => entry.id === target.id)
    assert.ok(item, target.id)
    assert.equal(item.route, target.route)
    assert.equal(item.label, target.label)
  }
  assert.deepEqual(probe.primary, ['core.memory', 'core.tasks'])
  assert.deepEqual(probe.mobile, ['core.memory', 'core.tasks'])
})

test('B41S02 本域 Surface 契约逐条命中', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  assert.equal(probe.surfaceMatches, true)
  for (const target of DOMAIN_TARGETS) {
    const spec = probe.model.surfaces.specs.find((entry) => entry.id === target.surface)
    assert.ok(spec, target.surface)
    assert.ok(spec.slotIds.includes(target.slot), target.slot)
    assert.ok(spec.providerCapabilities.includes(target.capability), target.capability)
  }
})

test('B41S02 导航命中判定按前缀生效', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  assert.equal(probe.matches.length, MATCH_CASES.length)
  assert.ok(probe.matches.every((row) => row.endsWith('/ok=true')))
})

test('B41S02 插件无法顶掉内建导航入口', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  assert.equal(probe.occupied.contributed, 0)
  assert.equal(probe.occupied.rejected.length, HOSTILE_NAV_ROUTES.length)
  assert.ok(probe.occupied.rejected.every((item) => item.reason === 'builtin-route-occupied'))
})

test('B41S02 受保护路由只拦路由注册不拦导航项追加', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  assert.equal(probe.pluginKept, 0)
  assert.equal(probe.extraNavContributed, 1)
  assert.ok(probe.protectedRows.every((row) => row.endsWith('=true')))
})

test('B41S02 能力过滤与入口过滤生效', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  assert.equal(probe.wrongCapabilityContributed, 0)
  assert.equal(probe.missingEntryContributed, 0)
  assert.equal(probe.channelWith, probe.channelWithout + 1)
})

test('B41S02 Core 侧没有 Flutter 导航能力声明', () => {
  const core = countCoreServiceIds(repoRoot)
  assert.equal(core.declared, 1)
  assert.equal(core.uiServiceIds, 0)
})

test('B41S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B41-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.acceptedPluginNav, 0)
  assert.ok(report.coverage.rejectedPluginNav > 0)
})
