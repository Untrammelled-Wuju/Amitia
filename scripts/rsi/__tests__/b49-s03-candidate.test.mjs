import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CANDIDATE,
  GATES,
  SOURCE_GUARDS,
  checkSnippets,
  runCandidateProbe,
  validateSource
} from '../b49-s03-candidate.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B49S03 退出码与失败面一致', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
  assert.equal(card.negative, 'N2')
})

test('B49S03 守卫、证据与闸数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 6)
  assert.equal(SOURCE_GUARDS.length, 4)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(GATES.length, 9)
})

test('B49S03 源码守卫与闸片段全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.deepEqual(checkSnippets(repoRoot), [])
})

test('B49S03 缺失锚点必须失败', () => {
  const root = mkdtempSync(tmpdir())
  assert.ok(validateSource(root).some((item) => item.includes('缺少锚点文件')))
})

test('B49S03 设置插件路由全部被保护拦截', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.deepEqual(probe.hostileRoutes, [])
  assert.equal(probe.protectedRoutes, true)
  assert.equal(probe.safeSyntax, true)
})

test('B49S03 设置能力白名单完整', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.equal(probe.model.capabilities.includes('settings.shell'), true)
  assert.equal(probe.model.capabilities.includes('settings.section'), true)
})

test('B49S03 禁用、缺入口、离线与版本不足返回原文拒因', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.equal(probe.reasons.disabled, 'provider-disabled')
  assert.equal(probe.reasons.noEntry, 'entry-unavailable:android')
  assert.equal(probe.reasons.offline, 'device-offline')
  assert.equal(probe.reasons.appVersion, 'app-version-required:99.0.0')
})

test('B49S03 渲染包含全部证据行', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 6, status: 'PASSED' })
  assert.ok(text.includes('rows=6 exit=242'))
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B49S03 报告通过 schema 校验', () => {
  const path = artifactPath(repoRoot, card)
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.coverage.gates, GATES.length)
  assert.equal(report.coverage.keptRoutes, 0)
})
