import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_MATRIX,
  EXTRA_CALLER_ROOTS,
  GRAPH_MUTATION_MARKERS,
  POLICY_WIRING_MARKERS,
  SOURCE_GUARDS,
  TEMPORAL_MARKERS,
  TRAVERSAL_MARKERS,
  crossCheckInventory,
  crossRootCallers,
  enrichUnmappedReasons,
  graphWriteAudit,
  sameBasenameAudit,
  temporalAudit,
  validateSource
} from '../b05-s01-matrix.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { coverageOf, scanEntries } from '../lib/entry-scan.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B05S01 退出码等于失败面 MATRIX 登记值', () => {
  assert.equal(EXIT_MATRIX, 240)
  assert.equal(card.exitCode, EXIT_MATRIX)
  assert.equal(card.face, 'MATRIX')
})

test('B05S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 11)
  assert.equal(SOURCE_GUARDS.length, 11)
  assert.equal(ABSENT_GUARDS.length, 4)
  assert.equal(GRAPH_MUTATION_MARKERS.length, 3)
  assert.equal(TRAVERSAL_MARKERS.length, 3)
  assert.equal(TEMPORAL_MARKERS.length, 5)
  assert.equal(POLICY_WIRING_MARKERS.length, 3)
})

test('B05S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B05S01 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 12, status: 'PASSED' })
  assert.ok(text.includes('rows=11 exit=240'))
  assert.equal((text.match(/b05-s01 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B05S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b05-s01-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('memory_relations.go')))
  assert.ok(problems.some((item) => item.includes('memory_temporal.go')))
})

test('B05S01 入口清单非空且 UNMAPPED 逐条给原因', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const coverage = coverageOf(scan)
  const reasons = enrichUnmappedReasons(repoRoot, scan, coverage)
  assert.ok(coverage.entries > 0)
  assert.equal(reasons.length, coverage.unmapped)
  for (const reason of reasons) assert.ok(reason.length > 0)
  assert.equal(scan.scannedFiles.length, card.anchors.length)
  for (const entry of scan.entries) {
    assert.ok(entry.file.startsWith('backend/internal/devicemesh/business/memory_'))
    assert.ok(['method', 'function', 'type'].includes(entry.kind))
    assert.ok(entry.sideEffects.length > 0)
    assert.ok(entry.stateOwner.includes('@'))
    assert.ok(Array.isArray(entry.permissions))
    assert.ok(Array.isArray(entry.routeRegistrations))
  }
})

test('B05S01 图谱入口调用方在装配层，时间线重排在扫描根内', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const rerank = scan.entries.find((entry) => entry.symbol === 'RerankMemoryScores')
  assert.ok(rerank.callers.some((caller) => caller.file === 'backend/internal/devicemesh/business/memory_provider.go'))
  const management = readFileSync(resolve(repoRoot, 'backend/internal/devicemesh/business/memory_management.go'), 'utf8')
  assert.ok(management.includes('e.rerankOwnedMemoryScores(ctx, scope, input.Query, candidates, metadata, now)'))
  const provider = readFileSync(resolve(repoRoot, 'backend/internal/devicemesh/business/memory_provider.go'), 'utf8')
  assert.ok(provider.includes('return RerankMemoryScores(ctx, query, candidates, metadata, now)'))
  const link = scan.entries.find((entry) => entry.symbol === '(*Engine).LinkOwnedMemories')
  assert.equal(link.callers.length, 0)
  const external = crossRootCallers(repoRoot, 'LinkOwnedMemories')
  assert.ok(external.some((hit) => hit.file === 'backend/cmd/server/canonical_chat_memory.go'))
  const reasons = enrichUnmappedReasons(repoRoot, scan, coverageOf(scan))
  const linkReason = reasons.find((reason) => reason.startsWith('(*Engine).LinkOwnedMemories'))
  assert.ok(linkReason.includes(EXTRA_CALLER_ROOTS[0]))
  assert.ok(linkReason.includes('backend/cmd/server/canonical_chat_memory.go'))
})

test('B05S01 parseMemoryReferenceTime 是真实未接管入口，必须逐条点名', () => {
  const scan = scanEntries(repoRoot, card.anchors)
  const entry = scan.entries.find((item) => item.symbol === 'parseMemoryReferenceTime')
  assert.ok(entry)
  assert.equal(entry.callers.length, 0)
  assert.deepEqual(crossRootCallers(repoRoot, 'parseMemoryReferenceTime'), [])
  const reasons = enrichUnmappedReasons(repoRoot, scan, coverageOf(scan))
  const reason = reasons.find((item) => item.startsWith('parseMemoryReferenceTime'))
  assert.ok(reason.includes('真实未接管入口'))
})

test('B05S01 同名基名审计：两个锚点在 backend 内各只有一处', () => {
  const audit = sameBasenameAudit(repoRoot, card.anchors)
  assert.deepEqual(audit.problems, [])
  assert.equal(audit.groups.length, 2)
  assert.equal(audit.ambiguous, 0)
  for (const group of audit.groups) {
    assert.equal(group.files.length, 1)
    assert.equal(group.files[0], group.anchors[0])
  }
})

test('B05S01 图谱写入与遍历审计自洽', () => {
  const audit = graphWriteAudit(repoRoot)
  assert.deepEqual(audit.problems, [])
  assert.equal(audit.mutationCount, 1)
  assert.equal(audit.graphMarkers, GRAPH_MUTATION_MARKERS.length)
  assert.equal(audit.traversalMarkers, TRAVERSAL_MARKERS.length)
  assert.ok(audit.rows.some((row) => row.includes('Kind=graph')))
})

test('B05S01 时间线审计：零 time.Now 且开关接线完整', () => {
  const audit = temporalAudit(repoRoot)
  assert.deepEqual(audit.problems, [])
  assert.equal(audit.nowCalls, 0)
  assert.equal(audit.temporalMarkers, TEMPORAL_MARKERS.length)
  assert.equal(audit.policyWiring, POLICY_WIRING_MARKERS.length)
})

test('B05S01 入口扫描可重复且排序稳定', () => {
  const forward = scanEntries(repoRoot, card.anchors)
  const reversed = scanEntries(repoRoot, [...card.anchors].reverse())
  assert.equal(JSON.stringify(forward.entries), JSON.stringify(reversed.entries))
  const key = (file, line) => `${file}:${String(line).padStart(6, '0')}`
  const keys = forward.entries.map((entry) => key(entry.file, entry.line))
  assert.deepEqual(keys, [...keys].sort())
})

test('B05S01 路由级盘点交叉校验自洽并写清 temporal 前缀域口径', () => {
  const result = crossCheckInventory(repoRoot)
  assert.deepEqual(result.problems, [])
  assert.equal(result.found, true)
  assert.ok(result.rows.some((row) => row.includes('temporal')))
  assert.ok(result.rows.some((row) => row.includes('聚合口径为 URL 前缀')))
})

test('B05S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w1/B05-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 240)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.ok(report.coverage.entries > 0)
  assert.equal(report.coverage.routeRegistrations, 0)
  assert.equal(report.coverage.graphMutations, 1)
  assert.equal(report.coverage.temporalNowCalls, 0)
})
