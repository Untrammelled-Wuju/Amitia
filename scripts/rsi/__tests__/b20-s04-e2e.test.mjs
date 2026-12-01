import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  EXPECTED_BUSY,
  EXPECTED_CANCEL,
  EXPECTED_NO_BUILTIN,
  EXPECTED_STAGES,
  SOURCE_GUARDS,
  caseRows,
  parseCaseRow,
  runGoProbe,
  validateSource
} from '../b20-s04-e2e.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B20S04 退出码等于失败面 E2E 登记值', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
})

test('B20S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_STAGES, 'installed>enabled>activated')
})

test('B20S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B20S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b20-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B20S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b20-s04-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('install.go')))
})

test('B20S04 无内置 provider 时 providerrouter 返回 no_builtin 且零调用', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftover, false)
  const cases = caseRows(probe.rows)
  assert.equal(cases.router.reason, EXPECTED_NO_BUILTIN)
  assert.equal(cases.router.sentinel, 'true')
  assert.equal(cases.router.invokerCalls, '0')
})

test('B20S04 启停端到端三段推进且执行只发生一次', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.lifecycle.installed, 'installed')
  assert.equal(cases.lifecycle.enabled, 'enabled')
  assert.equal(cases.lifecycle.activated, 'activated')
  assert.equal(cases.lifecycle.processes, '1')
  assert.equal(cases.lifecycle.spawns, '1')
  assert.equal(cases.lifecycle.workers, '2')
  assert.equal(cases.execute.stages, EXPECTED_STAGES)
  assert.equal(cases.execute.invokerCalls, '1')
  assert.equal(cases.execute.reused, 'false')
  assert.equal(cases['execute-reuse'].reused, 'true')
  assert.equal(cases['execute-reuse'].invokerCalls, '1')
  assert.equal(cases['execute-reuse'].sameOutput, 'true')
})

test('B20S04 在途停用拒绝与取消回滚原文保留', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.busy.err, EXPECTED_BUSY)
  assert.equal(cases.busy.invokerCalls, '1')
  assert.equal(cases['busy-idle'].state, 'enabled')
  assert.equal(cases.cancel.err, EXPECTED_CANCEL)
  assert.equal(cases.cancel.state, 'enabled')
  assert.equal(cases.cancel.processes, '0')
  assert.equal(cases.teardown.deactivated, 'enabled')
  assert.equal(cases.teardown.uninstalled, 'missing')
  assert.equal(cases.teardown.plugins, '0')
})

test('B20S04 错误解析保留空格与中文', () => {
  const fields = parseCaseRow('invokerCalls=2 state=enabled err=plugin lifecycle: active requests in flight: ext.busy has 1 active requests')
  assert.equal(fields.invokerCalls, '2')
  assert.equal(fields.state, 'enabled')
  assert.equal(fields.err, 'plugin lifecycle: active requests in flight: ext.busy has 1 active requests')
})

test('B20S04 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B20-S04.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 243)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.noBuiltinProbes, 1)
  assert.equal(report.coverage.invokerCalls, 1)
})
