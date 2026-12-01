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
} from '../b42-s03-candidate.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B42S03 退出码等于失败面 CANDIDATE 登记值且负向为 N2', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
  assert.equal(card.negative, 'N2')
})

test('B42S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 5)
  assert.equal(SOURCE_GUARDS.length, 4)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(GATES.length, 12)
})

test('B42S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B42S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 5, status: 'PASSED' })
  assert.ok(text.includes('rows=5 exit=242'))
  assert.equal((text.match(/b42-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B42S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b42-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('ui_boundary_policy.dart')))
})

test('B42S03 十二道异常与准入闸源码片段逐字命中', () => {
  assert.deepEqual(checkSnippets(repoRoot), [])
})

test('B42S03 声明式宿主条件六种操作符完备', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.equal(probe.operatorHits, true)
})

test('B42S03 样式作用域与页面白名单边界声明存在', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.equal(probe.scopeGuard, true)
})

test('B42S03 候选用例覆盖冲突/未实现布局与兼容性拒绝', () => {
  const probe = runCandidateProbe(repoRoot)
  assert.equal(probe.rows.filter((r) => r.startsWith('gate=')).length, GATES.length)
  assert.ok(probe.rows.every((r) => !r.includes('verified=false')))
})

test('B42S03 已落盘报告通过 schema 校验', () => {
  const reportFile = artifactPath(repoRoot, card)
  if (!existsSync(reportFile)) return
  const report = JSON.parse(readFileSync(reportFile, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
})
