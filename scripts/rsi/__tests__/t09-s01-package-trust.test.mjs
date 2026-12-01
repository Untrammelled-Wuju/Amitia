import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_PACKAGE_TRUST,
  SOURCE_GUARDS,
  countPackageVerifiers,
  revocationPrecedesSignature,
  validateSource
} from '../t09-s01-package-trust.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T09S01 退出码独占登记值', () => {
  assert.equal(EXIT_PACKAGE_TRUST, 232)
  assert.equal(cardById('T09-S01').exitCode, EXIT_PACKAGE_TRUST)
})

test('T09S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('T09S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T09S01 完整性与信任裁决点唯一', () => {
  assert.equal(countPackageVerifiers(repoRoot), 1)
  const ordering = revocationPrecedesSignature(repoRoot)
  assert.equal(ordering.ordered, true)
  assert.ok(ordering.revocationIndex < ordering.signatureIndex)
})

test('T09S01 渲染包含全部证据行与退出码', () => {
  const card = cardById('T09-S01')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7 })
  assert.ok(text.includes('rows=10 exit=232 checks=7'))
  assert.equal((text.match(/t09-s01 /g) ?? []).length, 11)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T09S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t09s01-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/package_security'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/extension/kernel/package_security/integrity.go'), 'package package_security\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('integrity.go')))
  assert.ok(problems.some((item) => item.includes('BuildIntegrity')))
})

test('T09S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w3/T09-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 232)
})
