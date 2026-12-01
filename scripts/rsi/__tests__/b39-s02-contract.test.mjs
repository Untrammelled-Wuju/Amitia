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
  EXPECTED_TOKEN_KEYS,
  PASS_THROUGH_SCALARS,
  SOURCE_GUARDS,
  STYLE_CAPABILITIES,
  countCoreServiceIds,
  runStyleContractProbe,
  validateSource
} from '../b39-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B39S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
  assert.equal(card.form, 'b')
})

test('B39S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B39S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B39S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 13, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b39-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B39S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b39-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('styleRuntime.ts')))
})

test('B39S02 空 patch 不产出 token，满 patch 逐段映射', () => {
  const probe = runStyleContractProbe(repoRoot)
  assert.equal(Object.keys(probe.empty.tokens).length, 0)
  assert.equal(Object.keys(probe.empty.componentVariants).length, 0)
  const keys = Object.keys(probe.full.tokens)
  for (const key of EXPECTED_TOKEN_KEYS) assert.ok(keys.includes(key), key)
  for (const key of keys) assert.ok([...EXPECTED_TOKEN_KEYS, ...PASS_THROUGH_SCALARS].includes(key), key)
  assert.equal(probe.full.tokens.colors.primary, '#112233')
  assert.equal(probe.full.tokens.spacing.md, 12)
  assert.equal(probe.full.tokens.radius.card, 8)
  assert.equal(probe.full.tokens.buttonHeight, 28)
  assert.equal(probe.full.tokens.density, 'compact')
  assert.equal(keys.includes('shadow'), false)
  assert.equal(Object.keys(probe.full.componentVariants).length, 1)
})

test('B39S02 token 先于规则注入', () => {
  const probe = runStyleContractProbe(repoRoot)
  assert.equal(probe.patchBeforeRules, true)
})

test('B39S02 内建提供者优先且只有 profile 能选中无选择器插件', () => {
  const probe = runStyleContractProbe(repoRoot)
  assert.equal(probe.results['builtin-only'], 'builtin.b39/theme')
  assert.equal(probe.results['plugin-no-profile'], 'builtin.b39/theme')
  assert.equal(probe.results['plugin-disabled'], 'builtin.b39/theme')
  assert.equal(probe.results['plugin-offline'], 'builtin.b39/theme')
  assert.equal(probe.results['plugin-version'], 'builtin.b39/theme')
  assert.equal(probe.results['plugin-routed'], 'com.example.b39/plugin/tokens')
  assert.equal(probe.results['plugin-routed-other'], 'builtin.b39/theme')
  assert.equal(probe.results['profile-selected'], 'com.example.b39/plugin/tokens')
})

test('B39S02 NoBuiltin 判定与样式能力白名单', () => {
  const core = countCoreServiceIds(repoRoot)
  assert.equal(core.declared, 1)
  assert.equal(core.uiServiceIds, 0)
  const probe = runStyleContractProbe(repoRoot)
  for (const capability of STYLE_CAPABILITIES) assert.ok(probe.capabilities.includes(capability), capability)
  assert.ok(probe.rows.some((row) => row.startsWith('case=capability ') && row.includes('ui.tokens=true')))
})

test('B39S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B39-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.uiServiceIds, 0)
  assert.ok(report.rows.some((row) => row.includes('内建样式与内建页面仍可用')))
})
