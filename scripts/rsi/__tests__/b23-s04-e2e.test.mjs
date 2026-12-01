import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  DISPATCH_SERVICES,
  EVIDENCE_ROWS,
  EXIT_E2E,
  EXPECTED_ENTRY_BASE,
  EXPECTED_LADDER,
  EXPECTED_NO_BUILTIN,
  SOURCE_GUARDS,
  caseRows,
  parseCaseRow,
  runGoProbe,
  validateSource
} from '../b23-s04-e2e.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B23S04 退出码等于失败面 E2E 登记值', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
})

test('B23S04 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.deepEqual(DISPATCH_SERVICES, ['task.run', 'scheduler.task'])
  assert.equal(EXPECTED_LADDER, 'normal>warning>critical>shedding')
})

test('B23S04 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B23S04 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=243'))
  assert.equal((text.match(/b23-s04 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B23S04 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b23-s04-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('entry.go')))
})

test('B23S04 两次空图派发都是 no_builtin 且零调用', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftover, false)
  const cases = caseRows(probe.rows)
  assert.equal(cases.router.length, DISPATCH_SERVICES.length)
  const expected = DISPATCH_SERVICES
  cases.router.forEach((row, index) => {
    assert.equal(row.service, expected[index])
    assert.equal(row.reason, EXPECTED_NO_BUILTIN)
    assert.equal(row.sentinel, 'true')
    assert.equal(row.invokerCalls, '0')
  })
})

test('B23S04 真实入口可解析并钉住文件树与定义指纹', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.entry[0].ok, 'true')
  assert.equal(cases.entry[0].base, EXPECTED_ENTRY_BASE)
  assert.equal(cases.pin[0].bundleHash, 'true')
  assert.equal(cases.pin[0].definitionHash, 'true')
  assert.equal(cases.pin[0].err, 'none')
})

test('B23S04 宿主取消后不悬挂且重复取消幂等', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.host[0].state, 'cancelled')
  assert.equal(cases.host[0].exitCode, '1')
  assert.equal(cases.host[0].canceled, 'true')
  assert.equal(cases.host[0].done, 'true')
  assert.equal(cases['host-cancel-again'][0].state, 'cancelled')
  assert.equal(cases['host-cancel-again'][0].err, 'none')
})

test('B23S04 提交不重放且背压阶梯可观察', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.commit[0].status, 'committed')
  assert.equal(cases.commit[0].replay, 'duplicate')
  assert.equal(cases.commit[0].sameKey, 'true')
  assert.equal(cases['commit-audit'][0].records, '0')
  assert.equal(cases.superseded[0].conflict, 'conflict')
  assert.equal(cases.superseded[0].conflictStored, 'false')
  assert.equal(cases.ladder[0].states, EXPECTED_LADDER)
  assert.equal(cases.ladder[0].deferGraph, 'true')
  assert.equal(cases.ladder[0].deferProactiveAtWarning, 'false')
  assert.equal(cases.ladder[0].strategy, 'proactive')
})

test('B23S04 行解析保留中文与错误尾串', () => {
  const fields = parseCaseRow('status=committed replay=duplicate err=任务入口超出已安装插件目录')
  assert.equal(fields.status, 'committed')
  assert.equal(fields.replay, 'duplicate')
  assert.equal(fields.err, '任务入口超出已安装插件目录')
  const cases = caseRows(['ladder states=normal>warning'])
  assert.equal(cases.ladder[0].states, 'normal>warning')
})

test('B23S04 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B23-S04.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 243)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.noBuiltinProbes, DISPATCH_SERVICES.length)
  assert.equal(report.coverage.invokerCalls, 0)
})
