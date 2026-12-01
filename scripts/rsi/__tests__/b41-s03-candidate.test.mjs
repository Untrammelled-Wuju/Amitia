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
  GATES,
  HOSTILE_NAV_ROWS,
  ILLEGAL_PATHS,
  SOURCE_GUARDS,
  TARGET_ROUTE,
  TARGET_SURFACE,
  checkSnippets,
  parseGateRows,
  runCandidateProbe,
  validateSource
} from '../b41-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B41S03 退出码等于失败面 CANDIDATE 登记值且负向为 N2', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
  assert.equal(card.negative, 'N2')
})

test('B41S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(GATES.length, 11)
})

test('B41S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B41S03 每条闸原文片段在 Dart 源文件中逐字存在', () => {
  assert.deepEqual(checkSnippets(repoRoot), [])
})

test('B41S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 12, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b41-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B41S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b41-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('ui_route_registry.dart')))
})

test('B41S03 四类闸判定逐条符合期望', () => {
  const probe = runCandidateProbe(repoRoot)
  for (const gate of GATES) {
    assert.equal(probe.reasons[gate.gate], gate.reason, gate.gate)
  }
  const gates = parseGateRows(probe.rows)
  assert.equal(gates['schema-route']?.kept, '0')
  assert.equal(gates['slot-protected']?.kept, '0')
  assert.equal(gates['slot-occupied']?.contributed, '0')
})

test('B41S03 错误 Surface 与越权插槽判定成立', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.equal(probe.reasons['surface-capability'], 'capability-filtered')
  assert.equal(probe.reasons['surface-slot'], 'slot-unsupported')
  assert.equal(probe.reasons['surface-provider-capability'], 'capability-unsupported')
  assert.equal(probe.slotOwn, true)
  assert.equal(probe.capabilityOwn, true)
  assert.equal(probe.slotSupported, false)
  assert.equal(probe.capabilitySupported, false)
})

test('B41S03 非法 Schema 全部被拒', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.equal(probe.reasons['schema-navigation'], 'navigation-schema-invalid')
  assert.equal(probe.schemaReasons.length, 3)
  assert.equal(probe.reasons['schema-route'], 'route-syntax-invalid')
  assert.equal(probe.illegalSafe.length, ILLEGAL_PATHS.length)
  assert.ok(probe.illegalSafe.every((safe) => safe === false))
  assert.ok(HOSTILE_NAV_ROWS.some((row) => row.route === TARGET_ROUTE))
})

test('B41S03 版本不兼容给出原文原因', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.equal(probe.reasons['version-app'], 'app-version-required:9.9.9')
  assert.equal(probe.reasons['version-entry'], 'entry-unavailable:android')
  assert.equal(probe.reasons['version-disabled'], 'provider-disabled')
})

test('B41S03 被拒后旧入口仍可用', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.deepEqual(probe.builtinIds, ['core.memory', 'core.tasks', 'core.characters'])
  assert.equal(probe.rejectedOnly.contributed, 0)
  const spec = probe.model.surfaces.specs.find((entry) => entry.id === TARGET_SURFACE)
  assert.ok(spec.slotIds.includes('tasks.page.section'))
})

test('B41S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w6/B41-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.installed, 0)
  assert.equal(report.coverage.verifiedClaims, 0)
  assert.equal(report.coverage.pluginTakeover, false)
  assert.equal(report.coverage.gates, GATES.length)
})
