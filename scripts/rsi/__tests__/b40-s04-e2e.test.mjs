import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  B40_RENDER_ROUTES,
  CARD_ID,
  CONTROL_SERVICE_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  SOURCE_GUARDS,
  UI_SERVICE_IDS,
  caseRows,
  parseCaseFields,
  runBuiltinPageProbe,
  runGoProbe,
  serviceRows,
  validateSource
} from '../b40-s04-e2e.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B40S04 退出码等于失败面 E2E 登记值且负向为 N3', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
  assert.equal(card.negative, 'N3')
})

test('B40S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(UI_SERVICE_IDS.length, 2)
})

test('B40S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B40S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 12, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b40-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B40S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b40-s04-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('router.go')))
})

test('B40S04 插件 UI 宿主服务在 ProviderRouter 返回 no_builtin 且不驱动 invoker', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.catalog.coreServices, '1')
  assert.equal(cases.catalog.uiServices, '0')
  assert.equal(cases.catalog.pageFound, 'false')
  assert.equal(cases.catalog.providerFound, 'false')
  assert.equal(cases.catalog.services, CONTROL_SERVICE_ID)
  assert.equal(cases.control.provider, 'builtin.core/core/memory.search')
  assert.equal(cases.control.invokerCalls, '1')
  const byService = serviceRows(probe.rows, 'nobuiltin')
  for (const service of UI_SERVICE_IDS) {
    assert.equal(byService[service]?.reason, 'no_builtin', service)
    assert.equal(byService[service]?.sentinel, 'true', service)
    assert.equal(byService[service]?.invokerCalls, '0', service)
    assert.equal(byService[service]?.controlInvokerCalls, '1', service)
  }
})

test('B40S04 无插件时内建扩展页与容器页仍可解析', () => {
  const pages = runBuiltinPageProbe(repoRoot)
  const cases = caseRows(pages.rows)
  assert.deepEqual(pages.missing, [])
  assert.equal(pages.renderable.length, B40_RENDER_ROUTES.length)
  assert.ok(pages.renderable.every((row) => row.endsWith('=renderable')))
  assert.ok(pages.resolved.every((row) => row.endsWith('builtin-render')))
  assert.ok(pages.protectedRows.every((row) => row.endsWith('=true')))
  assert.ok(pages.surfaces.every((row) => row.endsWith('=surface.extension')))
  assert.equal(cases.navigation.items, '6')
  assert.ok(String(cases.navigation.titles).includes('/memory=记忆'))
  assert.equal(cases.host.states, '11')
  assert.ok(String(cases.host.slots).includes('extension.page.main'))
  assert.ok(pages.table.routes.length > B40_RENDER_ROUTES.length)
})

test('B40S04 行解析保留尾字段与冒号', () => {
  const fields = parseCaseFields('items=6 titles=/chat=新对话 /memory=记忆')
  assert.equal(fields.items, '6')
  assert.equal(fields.titles, '/chat=新对话 /memory=记忆')
  const host = parseCaseFields('states=11 slots=extension.page.main,provider.page.provider surfaces=plugin.page.main')
  assert.equal(host.states, '11')
  assert.equal(host.slots, 'extension.page.main,provider.page.provider')
})

test('B40S04 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B40-S04.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 243)
  assert.equal(report.coverage.noBuiltin, 2)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.hostStates, 11)
  assert.ok(report.coverage.renderableRoutes > 0)
})
