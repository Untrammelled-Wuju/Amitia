import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, writeFileSync } from 'node:fs'
import { createHash } from 'node:crypto'
import { join } from 'node:path'
import { tmpdir } from 'node:os'
import {
  EVIDENCE_ROWS,
  EXIT_CAMPAIGN_ACCEPTANCE,
  SOURCE_GUARDS,
  buildChecks,
  renderEvidence,
  sha256File,
  validateSource,
  verifyAdmission
} from '../m14-s08-campaign-acceptance.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

function summary(overrides = {}) {
  const stageRuns = [0, 1, 2].map((stage) => ({
    stage,
    runId: `tr-cmp-${stage}`,
    cursors: [1, 2],
    checkpoints: 2,
    resumed: stage === 1,
    terminal: 'succeeded',
    applied: 2
  }))
  return {
    stages: 3,
    crashStage: 1,
    resumes: 1,
    creates: 3,
    enqueues: 3,
    taskRuns: 3,
    checkpoints: 6,
    terminal: 'succeeded',
    dedupeReuse: true,
    repeatedApply: false,
    resumeDecision: 'resume',
    resumeReason: 'checkpoint_resumed: 从检查点 v1 继续',
    stageRuns,
    ...overrides
  }
}

test('S08 退出码独占', () => assert.equal(EXIT_CAMPAIGN_ACCEPTANCE, 165))
test('S08 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 5))
test('S08 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 8)
})
test('S08 完整仿真判定全部通过', () => {
  const checks = buildChecks(summary(), { exit: 0, passed: 5, summaryError: null })
  assert.equal(checks.length, 13)
  assert.deepEqual(checks.filter((check) => !check.ok).map((check) => check.name), [])
})
test('S08 阶段缺失或重放判定失败', () => {
  const damaged = summary({ stages: 2, resumes: 0, repeatedApply: true, terminal: 'running' })
  const checks = buildChecks(damaged, { exit: 0, passed: 4, summaryError: null })
  const failed = checks.filter((check) => !check.ok).map((check) => check.name)
  assert.ok(failed.includes('campaign-has-three-stages'))
  assert.ok(failed.includes('no-repeated-checkpoint-apply'))
  assert.ok(failed.includes('every-stage-succeeded'))
  assert.ok(failed.includes('go-test-passed-rows'))
})
test('S08 渲染包含判定与接入包路径', () => {
  const text = renderEvidence({ exit: 0, passed: 5, summary: summary() }, { verdict: 'READY_FOR_APPROVAL' })
  assert.ok(text.includes('rows=5 guards=12 goPassed=5 stages=3 resumes=1'))
  assert.ok(text.includes('verdict=READY_FOR_APPROVAL admission=artifacts/rsi/m14-s08/ADMISSION.json'))
  assert.equal((text.match(/m14-s08 /g) ?? []).length, 5)
})
test('S08 --verify 依据文件哈希判定', () => {
  const root = mkdtempSync(join(tmpdir(), 'm14-s08-'))
  const payload = 'evidence'
  const path = join(root, 'evidence.log')
  writeFileSync(path, payload)
  const digest = createHash('sha256').update(payload).digest('hex')
  const checks = buildChecks(summary(), { exit: 0, passed: 5, summaryError: null })
  const admission = {
    schemaVersion: 1,
    stepId: 'M14-S08',
    verdict: 'READY_FOR_APPROVAL',
    checks,
    files: [{ path: 'evidence.log', bytes: payload.length, sha256: digest }]
  }
  assert.equal(sha256File(path), digest)
  assert.deepEqual(verifyAdmission(root, admission).problems, [])
  const tampered = { ...admission, files: [{ path: 'evidence.log', bytes: payload.length, sha256: 'f'.repeat(64) }] }
  assert.equal(verifyAdmission(root, tampered).ok, false)
  assert.equal(verifyAdmission(root, { ...admission, verdict: 'BLOCKED' }).ok, false)
  assert.equal(verifyAdmission(root, { ...admission, files: [] }).ok, false)
})
