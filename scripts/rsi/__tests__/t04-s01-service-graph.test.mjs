import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_SERVICE_GRAPH,
  SOURCE_GUARDS,
  countResolverDeclarations,
  prioritySortSites,
  validateSource
} from '../t04-s01-service-graph.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T04S01 退出码独占登记值', () => {
  assert.equal(EXIT_SERVICE_GRAPH, 222)
  assert.equal(cardById('T04-S01').exitCode, EXIT_SERVICE_GRAPH)
})

test('T04S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('T04S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T04S01 服务图裁决点唯一', () => {
  assert.equal(countResolverDeclarations(repoRoot), 1)
  const sortSites = prioritySortSites(repoRoot)
  assert.equal(sortSites.requirement, true)
  assert.equal(sortSites.selection, true)
})

test('T04S01 渲染包含全部证据行与退出码', () => {
  const card = cardById('T04-S01')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7 })
  assert.ok(text.includes('rows=10 exit=222 checks=7'))
  assert.equal((text.match(/t04-s01 /g) ?? []).length, 11)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T04S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t04s01-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/plugincontract'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/extension/kernel/plugincontract/service_graph.go'), 'package plugincontract\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('service_graph.go')))
  assert.ok(problems.some((item) => item.includes('Resolve(request ServiceGraphRequest) ServiceGraphResolution')))
})

test('T04S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w3/T04-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 222)
})
