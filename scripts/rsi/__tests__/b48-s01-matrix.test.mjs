import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  SOURCE_GUARDS,
  buildCoverage,
  validateSource
} from '../b48-s01-matrix.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B48S01 退出码与失败面一致', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
  assert.equal(card.negative, 'N1')
})

test('B48S01 守卫与证据数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 8)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('B48S01 源码守卫全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B48S01 缺失锚点必须失败', () => {
  const root = mkdtempSync(tmpdir())
  assert.ok(validateSource(root).some((item) => item.includes('缺少锚点文件')))
})

test('B48S01 设置路由与导航外链全部有组件', () => {
  const result = buildCoverage(repoRoot)
  assert.equal(result.data.routes.length, 27)
  assert.equal(result.data.externalRoutes.length, 4)
  assert.ok(result.data.routes.every((route) => route.exists))
  assert.ok(result.data.externalRoutes.every((route) => route.exists))
})

test('B48S01 API、事件、模型与生命周期全部进入矩阵', () => {
  const { coverage } = buildCoverage(repoRoot)
  assert.equal(coverage.entries, coverage.routes + coverage.apiCalls + coverage.events + coverage.models + coverage.lifecycle)
  assert.equal(coverage.apiFixed + coverage.apiDynamic, coverage.apiCalls)
  assert.ok(coverage.apiMapped > 0)
  assert.ok(coverage.events > 0)
  assert.ok(coverage.models > 0)
  assert.ok(coverage.lifecycle > 0)
})

test('B48S01 每个 UNMAPPED 都有具体原因', () => {
  const { coverage } = buildCoverage(repoRoot)
  assert.equal(coverage.unmapped, coverage.unmappedReasons.length)
  assert.ok(coverage.unmappedReasons.every((reason) => reason.length > 0))
  assert.ok(coverage.unmappedReasons.some((reason) => reason.includes('动态 API URL')))
  assert.ok(coverage.unmappedReasons.some((reason) => reason.includes('v-model')))
})

test('B48S01 本地引用无缺失，源码外依赖单独记账', () => {
  const { coverage } = buildCoverage(repoRoot)
  assert.equal(coverage.missingReferences, 0)
  assert.ok(coverage.externalReferences > 0)
})

test('B48S01 入口扫描确定', () => {
  const first = buildCoverage(repoRoot)
  const second = buildCoverage(repoRoot)
  assert.equal(JSON.stringify(first.entries), JSON.stringify(second.entries))
})

test('B48S01 渲染包含全部证据行', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=8 exit=240'))
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B48S01 报告通过 schema 校验', () => {
  const path = artifactPath(repoRoot, card)
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
})
