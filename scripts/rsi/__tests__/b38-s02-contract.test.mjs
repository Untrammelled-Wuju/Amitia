import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  B38_PAGE_ROUTES,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_TITLES,
  HOSTILE_PROTECTED_PATHS,
  ILLEGAL_PLUGIN_PATHS,
  OPEN_PLUGIN_PATH,
  SOURCE_GUARDS,
  countCoreServiceIds,
  runBuiltinContractProbe,
  validateSource
} from '../b38-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B38S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
  assert.equal(card.form, 'b')
})

test('B38S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B38S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B38S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 13, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b38-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B38S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b38-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('builtinRoutes.ts')))
})

test('B38S02 域路由全部登记且导航可解析', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  assert.deepEqual(probe.missingRoutes, [])
  assert.equal(probe.titleMatches, true)
  assert.ok(probe.nav.items.length >= 6)
  for (const entry of EXPECTED_TITLES) {
    assert.ok(probe.rows.some((row) => row.includes(`${entry.path}=${entry.title}`)), entry.path)
  }
})

test('B38S02 插件无法顶掉内建路由命名空间', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  for (const path of HOSTILE_PROTECTED_PATHS) {
    assert.ok(probe.rows.some((row) => row.includes(`${path}=true`)), path)
  }
  assert.equal(probe.openShadowed, false)
  assert.deepEqual(probe.kept, [OPEN_PLUGIN_PATH])
  assert.deepEqual(probe.effective, probe.kept)
  assert.equal(probe.declaredRoutes, 5)
})

test('B38S02 跨扩展绑定与非法语法与未知能力全部被拒', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  assert.equal(probe.crossAccepted, 0)
  assert.equal(probe.illegalSafe.length, ILLEGAL_PLUGIN_PATHS.length)
  assert.ok(probe.illegalSafe.every((value) => value === false))
  assert.equal(probe.capabilityKept, 0)
  assert.ok(probe.rows.some((row) => row.includes('kept=0')))
})

test('B38S02 无插件时域路由仍由内建视图渲染', () => {
  const probe = runBuiltinContractProbe(repoRoot)
  assert.equal(probe.resolution.length, B38_PAGE_ROUTES.length)
  assert.ok(probe.resolution.every((row) => row.endsWith('builtin-render')))
})

test('B38S02 NoBuiltin 判定以 Core 能力声明为零 UI 服务为依据', () => {
  const core = countCoreServiceIds(repoRoot)
  assert.equal(core.declared, 1)
  assert.equal(core.uiServiceIds, 0)
})

test('B38S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B38-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.rows.some((row) => row.includes('内建页面仍可用')))
})
