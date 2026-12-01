import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_PACKAGE_TRUST_ATTACK,
  SOURCE_GUARDS,
  countRSITestCases,
  errorPreservationAnchors,
  validateSource
} from '../t09-s02-package-trust-attack.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T09S02 退出码独占登记值', () => {
  assert.equal(EXIT_PACKAGE_TRUST_ATTACK, 233)
  assert.equal(cardById('T09-S02').exitCode, EXIT_PACKAGE_TRUST_ATTACK)
})

test('T09S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('T09S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T09S02 对抗用例齐全且原错留存锚点存在', () => {
  assert.equal(countRSITestCases(repoRoot), 7)
  const anchors = errorPreservationAnchors(repoRoot)
  assert.equal(anchors.revocationReason, true)
  assert.equal(anchors.pathSentinel, true)
})

test('T09S02 渲染包含全部证据行与退出码', () => {
  const card = cardById('T09-S02')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7 })
  assert.ok(text.includes('rows=10 exit=233 checks=7'))
  assert.equal((text.match(/t09-s02 /g) ?? []).length, 11)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T09S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t09s02-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/package_security'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/extension/kernel/package_security/safe_path.go'), 'package package_security\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('rsi_package_trust_test.go')))
  assert.ok(problems.some((item) => item.includes('ResolveWithinRoot')))
})

test('T09S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w3/T09-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 233)
})
