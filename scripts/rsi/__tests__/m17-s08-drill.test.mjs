import { test } from 'node:test'
import assert from 'node:assert/strict'
import { statSync } from 'node:fs'
import { resolve } from 'node:path'
import { repoRoot } from '../toolchain-preflight.mjs'
import {
  CHECK_COUNT,
  EVIDENCE_ROWS,
  EXIT_PROMOTION_DRILL,
  GO_PASSED,
  SOURCE_FILES,
  SOURCE_GUARDS,
  STAGES,
  buildChecks,
  renderEvidence,
  sha256File,
  validateSource,
  verifyBundle
} from '../m17-s08-drill.mjs'

function fakeBundle() {
  const path = SOURCE_FILES[0]
  return {
    schemaVersion: 1,
    stepId: 'M17-S08',
    verdict: 'READY_FOR_APPROVAL',
    checks: Array.from({ length: CHECK_COUNT }, (_, index) => ({ name: `check-${index}`, ok: true, detail: null })),
    files: [{ path, bytes: statSync(resolve(repoRoot, path)).size, sha256: sha256File(resolve(repoRoot, path)) }]
  }
}

test('M17S08 退出码独占', () => assert.equal(EXIT_PROMOTION_DRILL, 200))

test('M17S08 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 6))

test('M17S08 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 7)
})

test('M17S08 十阶段序列固定', () => {
  assert.deepEqual(STAGES, ['decision', 'shadow', 'canary-10', 'canary-50', 'full', 'observe', 'regress', 'demote', 'rollback', 'verify'])
})

test('M17S08 接入包校验可判定篡改', () => {
  const bundle = fakeBundle()
  assert.deepEqual(verifyBundle(repoRoot, bundle).problems, [])
  const tampered = fakeBundle()
  tampered.files[0].sha256 = 'deadbeef'
  const result = verifyBundle(repoRoot, tampered)
  assert.equal(result.ok, false)
  assert.ok(result.problems.some((problem) => problem.includes('sha256')))
  const blocked = fakeBundle()
  blocked.checks[0].ok = false
  blocked.verdict = 'READY_FOR_APPROVAL'
  assert.equal(verifyBundle(repoRoot, blocked).ok, false)
  assert.equal(verifyBundle(repoRoot, { ...fakeBundle(), stepId: 'X' }).ok, false)
})

test('M17S08 渲染包含六行证据', () => {
  const text = renderEvidence({ exit: 0, passed: GO_PASSED }, { verdict: 'READY_FOR_APPROVAL' })
  assert.ok(text.includes(`rows=6 guards=7 goPassed=${GO_PASSED}`))
  assert.ok(text.includes('verdict=READY_FOR_APPROVAL bundle=artifacts/rsi/m17-s08/DRILL.json'))
  assert.equal((text.match(/m17-s08 /g) ?? []).length, 6)
})

test('M17S08 checks 结构固定', () => {
  const checks = buildChecks({ exit: 1, passed: 0, summaries: {} }, ['services 不洁'])
  assert.equal(checks.length, CHECK_COUNT)
  assert.equal(checks.filter((check) => check.ok).length, 0)
  assert.ok(checks.some((check) => check.name === 'services-source-clean'))
})
