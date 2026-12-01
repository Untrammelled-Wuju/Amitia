import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  EXPECTED_CAPABILITIES,
  SOURCE_GUARDS,
  crossCheckInventory,
  validateSource
} from '../b39-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { UI_SURFACES, clearUITextCache, coverageOfUI, scanUIEntries } from '../lib/entry-scan-ui.mjs'
import { clearSourceCache, parseStyleCommandFields, parseUICapabilities, parseUISurfaceDefinitions } from '../lib/ui-gate-model.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B39S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
  assert.equal(card.negative, 'N1')
})

test('B39S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B39S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B39S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 11, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b39-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B39S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b39-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('styleRuntime.ts')))
})

test('B39S01 入口清单覆盖样式与页面两类 surface', () => {
  clearUITextCache()
  clearSourceCache()
  const scan = scanUIEntries(repoRoot, card.anchors)
  const coverage = coverageOfUI(scan)
  assert.ok(coverage.entries > 0)
  assert.equal(coverage.unmapped, coverage.unmappedReasons.length)
  assert.equal(scan.scannedFiles.length, card.anchors.length)
  for (const entry of scan.entries) {
    assert.ok(entry.symbol.length > 0)
    assert.ok(UI_SURFACES.includes(entry.surface))
    assert.ok(entry.sideEffects.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(Array.isArray(entry.permissions))
    assert.ok(entry.fallback.length > 0)
  }
  const styleEntries = scan.entries.filter((entry) => entry.surface === 'style')
  const pageEntries = scan.entries.filter((entry) => entry.surface === 'page')
  assert.ok(styleEntries.length > 0)
  assert.ok(pageEntries.length > 0)
  assert.ok(scan.entries.some((entry) => entry.symbol === 'applyStyleRuntime' && entry.exported))
})

test('B39S01 入口扫描可重复且排序稳定', () => {
  clearUITextCache()
  const forward = scanUIEntries(repoRoot, card.anchors)
  const reversed = scanUIEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(reversed.entries))
  const keys = forward.entries.map((entry) => `${entry.file}:${String(entry.line).padStart(6, '0')}:${entry.symbol}`)
  assert.deepEqual(keys, [...keys].sort())
})

test('B39S01 Surface 目录与能力白名单可解析', () => {
  clearSourceCache()
  const surfaces = parseUISurfaceDefinitions(repoRoot)
  assert.ok(surfaces.length >= 10)
  assert.ok(surfaces.some((surface) => surface.id === 'surface.page' && surface.routePrefixes.includes('/')))
  const capabilities = parseUICapabilities(repoRoot)
  for (const capability of EXPECTED_CAPABILITIES) assert.ok(capabilities.includes(capability), capability)
  const fields = parseStyleCommandFields(repoRoot)
  assert.ok(fields.actions.apply.includes('rules'))
  assert.ok(fields.ruleFields.includes('properties'))
})

test('B39S01 uiHosts 交叉校验给出 web 侧调用数与 linked 数', () => {
  const inventory = crossCheckInventory(repoRoot)
  assert.deepEqual(inventory.problems, [])
  assert.equal(inventory.web.linked + inventory.web.prefixes + inventory.web.unlinked, inventory.web.calls)
  assert.ok(inventory.rows.some((row) => row.includes('uiHosts web：')))
})

test('B39S01 uiHosts 缺 web 宿主必须报错', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b39-s01-inv-'))
  const source = JSON.parse(readFileSync(resolve(repoRoot, 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'), 'utf8'))
  source.uiHosts = source.uiHosts.filter((host) => host.host !== 'web')
  const dir = resolve(root, 'backend/internal/extension/kernel/plugincontract/testdata')
  mkdirSync(dir, { recursive: true })
  writeFileSync(resolve(dir, 'core-call-inventory.json'), `${JSON.stringify(source)}\n`, 'utf8')
  const inventory = crossCheckInventory(root)
  assert.ok(inventory.problems.some((item) => item.includes('缺少 web 宿主')))
})

test('B39S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B39-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.ok(Array.isArray(report.coverage.unmappedReasons))
})
