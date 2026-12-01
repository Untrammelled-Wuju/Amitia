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
  SOURCE_GUARDS,
  checkSnippets,
  runCandidateProbe,
  validateSource
} from '../b43-s03-candidate.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B43S03 退出码等于失败面 CANDIDATE 登记值且负向为 N2', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
  assert.equal(card.negative, 'N2')
})

test('B43S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 5)
  assert.equal(SOURCE_GUARDS.length, 3)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(GATES.length, 10)
})

test('B43S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B43S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 5, status: 'PASSED' })
  assert.ok(text.includes('rows=5 exit=242'))
  assert.equal((text.match(/b43-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B43S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b43-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('ui_page_provider_registry.dart')))
})

test('B43S03 十道候选隔离闸源码片段逐字命中', () => {
  assert.deepEqual(checkSnippets(repoRoot), [])
})

test('B43S03 混合路由只放行合法开放扩展子路径而拦截越权与非规范路径', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.equal(probe.hostileRoutes.routes.length, 1)
  assert.equal(probe.hostileRoutes.routes[0].path, '/extensions/valid-page')
})

test('B43S03 安全路径与越权路径双向验证成立', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.equal(probe.safeCheck, true)
  assert.equal(probe.blockedCheck, true)
})

test('B43S03 四类兼容性拒绝给出原文文案', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.equal(probe.reasons.disabled, 'provider-disabled')
  assert.equal(probe.reasons.noEntry, 'entry-unavailable:android')
  assert.equal(probe.reasons.offline, 'device-offline')
  assert.equal(probe.reasons.appVer, 'app-version-required:9.9.9')
})

test('B43S03 已落盘报告通过 schema 校验', () => {
  const reportFile = artifactPath(repoRoot, card)
  if (!existsSync(reportFile)) return
  const report = JSON.parse(readFileSync(reportFile, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
})
