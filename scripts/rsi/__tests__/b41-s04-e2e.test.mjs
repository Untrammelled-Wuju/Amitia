import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  B41_NAV_TARGETS,
  CARD_ID,
  CONTROL_SERVICE_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  SOURCE_GUARDS,
  UI_SERVICE_IDS,
  caseRows,
  parseCaseFields,
  runBuiltinNavigationProbe,
  runGoProbe,
  serviceRows,
  validateSource
} from '../b41-s04-e2e.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B41S04 退出码等于失败面 E2E 登记值且负向为 N3', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
  assert.equal(card.negative, 'N3')
})

test('B41S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 7)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(UI_SERVICE_IDS.length, 2)
})

test('B41S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B41S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 12, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b41-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B41S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b41-s04-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('router.go')))
})

test('B41S04 导航服务在 ProviderRouter 返回 no_builtin 且不驱动 invoker', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.catalog.coreServices, '1')
  assert.equal(cases.catalog.uiServices, '0')
  assert.equal(cases.catalog.navigationFound, 'false')
  assert.equal(cases.catalog.registryFound, 'false')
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

test('B41S04 无插件时内建导航仍可解析', () => {
  const nav = runBuiltinNavigationProbe(repoRoot)
  const cases = caseRows(nav.rows)
  assert.deepEqual(nav.ids, B41_NAV_TARGETS.map((target) => target.id))
  assert.equal(cases.builtin.items, '3')
  assert.equal(cases.primary.items, '2')
  assert.equal(cases.mobile.items, '2')
  for (const target of B41_NAV_TARGETS) {
    const item = nav.model.builtinItems.find((entry) => entry.id === target.id)
    assert.equal(item.route, target.route)
    assert.equal(item.label, target.label)
  }
  assert.ok(nav.matches.every((row) => !row.includes('=false')))
  assert.ok(nav.surfaces.every((row, index) => row.startsWith(`${B41_NAV_TARGETS[index].route}=${B41_NAV_TARGETS[index].surface}`)))
  assert.ok(nav.protectedRows.every((row) => row.endsWith('=true')))
  assert.ok(String(cases.protected.openChannel).includes('false'))
})

test('B41S04 行解析保留尾字段与逗号', () => {
  const fields = parseCaseFields('items=3 ids=core.memory,core.tasks,core.characters')
  assert.equal(fields.items, '3')
  assert.equal(fields.ids, 'core.memory,core.tasks,core.characters')
  const labels = parseCaseFields('labels=core.tasks:任务,core.memory:记忆')
  assert.equal(labels.labels, 'core.tasks:任务,core.memory:记忆')
})

test('B41S04 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B41-S04.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 243)
  assert.equal(report.coverage.noBuiltin, 2)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.builtinItems, B41_NAV_TARGETS.length)
})
