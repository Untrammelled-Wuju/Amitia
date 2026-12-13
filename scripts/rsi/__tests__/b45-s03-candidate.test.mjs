import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  CANDIDATE_FORBIDDEN_TOKENS,
  CANDIDATE_ROOTS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CANDIDATE,
  candidateHits,
  evaluate,
  validateSource
} from '../b45-s03-candidate.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B45S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
})

test('B45S03 候选禁用标识与扫描根固定', () => {
  assert.deepEqual(CANDIDATE_ROOTS, ['plugins-builtin', 'plugins-code'])
  assert.ok(CANDIDATE_FORBIDDEN_TOKENS.includes('chat.import'))
  assert.ok(CANDIDATE_FORBIDDEN_TOKENS.includes('host.import.execute'))
})

test('B45S03 真实仓库候选源码与 Manifest 无导入能力', () => {
  assert.deepEqual(candidateHits(repoRoot), [])
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B45S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 3, status: 'PASSED' })
  assert.ok(text.includes('rows=3 exit=242'))
  assert.equal((text.match(/b45-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B45S03 命中禁用标识必须被报告而不是被忽略', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b45-s03-'))
  mkdirSync(resolve(root, 'plugins-builtin', 'sample'), { recursive: true })
  writeFileSync(resolve(root, 'plugins-builtin', 'sample', 'amitia-extension.json'), JSON.stringify({
    plugin: { id: 'com.example/sample' },
    capabilities: ['chat.import']
  }), 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('chat.import')))
})

test('B45S03 evaluate 结果无问题且检查全绿', () => {
  const result = evaluate({ root: repoRoot })
  assert.deepEqual(result.problems, [])
  assert.ok(result.checks.every((item) => item.ok === true))
  assert.equal(result.coverage.candidateHits, 0)
})

test('B45S03 已落盘报告通过 schema 校验', () => {
  const reportPath = artifactPath(repoRoot, card)
  if (!existsSync(reportPath)) return
  const report = JSON.parse(readFileSync(reportPath, 'utf8'))
  assert.equal(report.cardId, CARD_ID)
  assert.equal(report.status, 'PASSED')
  assert.deepEqual(verifyReport(report), [])
})
