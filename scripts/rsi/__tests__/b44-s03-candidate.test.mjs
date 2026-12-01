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
  hasBlockingConflictsModel,
  isValidHexColorModel,
  runCandidateProbe,
  validateSource
} from '../b44-s03-candidate.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B44S03 退出码与失败面一致', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
  assert.equal(card.negative, 'N2')
})

test('B44S03 守卫、证据与闸数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 5)
  assert.ok(SOURCE_GUARDS.length >= 3)
  assert.ok(ABSENT_GUARDS.length >= 3)
  assert.equal(GATES.length, 8)
})

test('B44S03 源码守卫与闸片段全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.deepEqual(checkSnippets(repoRoot), [])
})

test('B44S03 缺失锚点必须失败', () => {
  const root = mkdtempSync(tmpdir())
  assert.ok(validateSource(root).some((item) => item.includes('缺少锚点文件')))
})

test('B44S03 未解决阻断冲突拒绝推进', () => {
  assert.equal(hasBlockingConflictsModel({ conflicts: [{ severity: 'critical', resolved: false }] }), true)
  assert.equal(hasBlockingConflictsModel({ conflicts: [{ severity: 'critical', resolved: true }] }), false)
})

test('B44S03 标题栏颜色只接受六位十六进制', () => {
  assert.equal(isValidHexColorModel('#1b1b1c'), true)
  assert.equal(isValidHexColorModel('#fff'), false)
  assert.equal(isValidHexColorModel('#fff;background:url(evil)'), false)
})

test('B44S03 候选模型全部符合预期', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.deepEqual(probe.missingSnippets, [])
  assert.equal(probe.conflictRejected, true)
  assert.equal(probe.resolvedAllowed, true)
  assert.equal(probe.colorRejectsInjection, true)
})

test('B44S03 渲染包含全部证据行', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 4, status: 'PASSED' })
  assert.ok(text.includes('rows=5 exit=242'))
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B44S03 报告通过 schema 校验', () => {
  const path = artifactPath(repoRoot, card)
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.coverage.gates, GATES.length)
})
