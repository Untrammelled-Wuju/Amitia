import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CANDIDATE,
  PREDICATE_GATES,
  SOURCE_GUARDS,
  TEXT_GATES,
  checkSnippets,
  parseGateRows,
  runCandidateProbe,
  validateSource
} from '../b40-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B40S03 退出码等于失败面 CANDIDATE 登记值且负向为 N2', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
  assert.equal(card.negative, 'N2')
})

test('B40S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(TEXT_GATES.length, 11)
  assert.equal(PREDICATE_GATES.length, 7)
})

test('B40S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B40S03 每条拒绝原文片段在源文件中逐字存在', () => {
  assert.deepEqual(checkSnippets(repoRoot), [])
})

test('B40S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 14, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b40-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B40S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b40-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('providerRuntime.ts')))
})

test('B40S03 文本拒绝原因逐字一致', () => {
  const probe = runCandidateProbe(repoRoot)
  for (const gate of TEXT_GATES) {
    assert.equal(probe.reasons[gate.gate], gate.expected, gate.gate)
  }
})

test('B40S03 谓词闸判定符合期望', () => {
  const probe = runCandidateProbe(repoRoot)
  const gates = parseGateRows(probe.rows)
  for (const gate of PREDICATE_GATES) {
    assert.equal(gates[gate.gate]?.[gate.field], gate.value, `${gate.gate}.${gate.field}`)
  }
})

test('B40S03 只给一半 Schema 来源命中的是前置守卫而不是成对校验分支', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.equal(probe.reasons['schema-source-half'], 'client package com.example.b40@1.1.0 contribution panel requires both sourceExtensionId and sourceContributionId')
  assert.ok(probe.rows.some((row) => row.startsWith('observe=schema-source-half') && row.includes('成对校验前移')))
})

test('B40S03 Surface 判定按 kind 优先', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.equal(probe.surfaceKind, 'schema')
  assert.equal(probe.matched, false)
  assert.equal(probe.canonical, 'surface.extension')
})

test('B40S03 被拒后旧入口仍可用', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.ok(probe.resolvedAfterReject.every((row) => row.endsWith('builtin-render')))
  assert.equal(probe.table.routes.length, 91)
  assert.equal(probe.nav.items.length, 6)
  assert.equal(probe.titles[0], '/chat=新对话')
  assert.equal(probe.titles[1], '/memory=记忆')
  assert.deepEqual(probe.errorStates, ['failed', 'disabled', 'not_installed', 'incompatible'])
})

test('B40S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B40-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.installed, 0)
  assert.equal(report.coverage.verifiedClaims, 0)
  assert.equal(report.coverage.pluginTakeover, false)
})
