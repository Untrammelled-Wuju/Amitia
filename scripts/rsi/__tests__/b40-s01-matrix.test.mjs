import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  DOMAIN_SLOTS,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  SOURCE_GUARDS,
  crossCheckInventory,
  scanDomainEntries,
  validateSource
} from '../b40-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { UI_SURFACES } from '../lib/entry-scan-ui.mjs'
import { CLIENT_RUNTIME_FILE, EXTENSION_PAGE_HOST_FILE, parseHostSlotInventory } from '../lib/ui-slot-model.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B40S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
  assert.equal(card.negative, 'N1')
})

test('B40S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 4)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(DOMAIN_SLOTS.length, 2)
})

test('B40S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B40S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=240'))
  assert.equal((text.match(/b40-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B40S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b40-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('clientPluginRuntime.ts')))
  assert.ok(problems.some((item) => item.includes('ExtensionPageHost.vue')))
})

test('B40S01 两个锚点各自解析出入口且分类完整', () => {
  const scan = scanDomainEntries(repoRoot, card)
  assert.ok(scan.coverage.entries > 0)
  assert.ok(scan.tsEntries > 0)
  assert.ok(scan.vueEntries > 0)
  assert.equal(scan.coverage.unmapped, scan.coverage.unmappedReasons.length)
  assert.equal(scan.scannedFiles.length, card.anchors.length)
  assert.deepEqual(scan.scannedFiles, [CLIENT_RUNTIME_FILE, EXTENSION_PAGE_HOST_FILE].sort())
  for (const entry of scan.entries) {
    assert.ok(entry.symbol.length > 0)
    assert.ok(UI_SURFACES.includes(entry.surface))
    assert.ok(entry.sideEffects.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(Array.isArray(entry.permissions))
    assert.ok(entry.fallback.length > 0)
    assert.ok(Array.isArray(entry.callers))
  }
  assert.ok(scan.coverage.unmappedReasons.every((reason) => reason.length > 0))
  assert.ok(scan.coverage.unmappedReasons.some((reason) => reason.includes('是类型/接口声明')))
})

test('B40S01 入口扫描可重复且排序稳定', () => {
  const forward = scanDomainEntries(repoRoot, card)
  const backward = scanDomainEntries(repoRoot, card)
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(backward.entries))
  const keys = forward.entries.map((entry) => `${entry.file}:${String(entry.line).padStart(6, '0')}:${entry.symbol}`)
  assert.deepEqual(keys, [...keys].sort())
})

test('B40S01 宿主声明的插件页面插槽全部入表', () => {
  const inventory = parseHostSlotInventory(repoRoot)
  for (const slot of DOMAIN_SLOTS) assert.ok(inventory.slots.includes(slot), slot)
  assert.ok(inventory.surfaces.includes('plugin.page.main'))
  assert.ok(inventory.containers.includes('provider.page.provider'))
  assert.deepEqual(inventory.prefixes, ['chat.', 'provider.conversation.'])
})

test('B40S01 uiHosts 交叉校验给出 web 侧调用数与 linked 数', () => {
  const inventory = crossCheckInventory(repoRoot)
  assert.deepEqual(inventory.problems, [])
  assert.ok(inventory.web.calls > 0)
  assert.ok(inventory.web.linked > 0)
  assert.equal(inventory.web.linked + inventory.web.prefixes + inventory.web.unlinked, inventory.web.calls)
  assert.equal(inventory.web.unlinkedPaths.length, inventory.web.unlinked)
  assert.ok(inventory.flutter)
  assert.ok(inventory.rows.some((row) => row.includes('uiHosts web：') && row.includes('calls=') && row.includes('linked=')))
})

test('B40S01 uiHosts 计数不自洽必须报错', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b40-s01-inv-'))
  const source = JSON.parse(readFileSync(resolve(repoRoot, 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'), 'utf8'))
  source.uiHosts[0] = { ...source.uiHosts[0], calls: source.uiHosts[0].calls + 7 }
  const dir = resolve(root, 'backend/internal/extension/kernel/plugincontract/testdata')
  mkdirSync(dir, { recursive: true })
  writeFileSync(resolve(dir, 'core-call-inventory.json'), `${JSON.stringify(source)}\n`, 'utf8')
  const inventory = crossCheckInventory(root)
  assert.ok(inventory.problems.some((item) => item.includes('不等于 calls')))
})

test('B40S01 flutter 对照口径缺口只作记录不阻塞', () => {
  const inventory = crossCheckInventory(repoRoot)
  const flutter = inventory.flutter
  if (flutter.unlinkedPaths.length === flutter.unlinked) {
    assert.equal(inventory.notes.length, 0)
    return
  }
  assert.equal(inventory.notes.length, 1)
  assert.ok(inventory.notes[0].includes('记账缺口'))
  assert.ok(inventory.problems.every((item) => !item.includes('flutter')))
})

test('B40S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B40-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.ok(report.coverage.vueEntries > 0)
  assert.ok(report.coverage.webCalls > 0)
})
