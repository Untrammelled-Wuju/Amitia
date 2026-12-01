import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, writeFileSync } from 'node:fs'
import { createHash } from 'node:crypto'
import { join } from 'node:path'
import { tmpdir } from 'node:os'
import {
  CHECK_COUNT,
  EVIDENCE_ROWS,
  EXIT_EVOLUTION_CONTROLLER,
  SOURCE_GUARDS,
  buildChecks,
  renderEvidence,
  sha256File,
  validateSource,
  verifyAdmission
} from '../m15-s08-controller.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

function summary(overrides = {}) {
  const steps = [
    { tick: 'tick-1', state: 'running', revision: 1, reason: 'started', advanced: true },
    { tick: 'tick-1', state: 'running', revision: 1, reason: 'duplicate_tick', advanced: false },
    { tick: 'tick-2', state: 'running', revision: 2, reason: 'progress', advanced: true },
    { tick: 'tick-3', state: 'needs_recovery', revision: 3, reason: 'lease_expired', advanced: true },
    { tick: 'tick-4', state: 'running', revision: 4, reason: 'recovered', advanced: true }
  ]
  return {
    ticks: 5,
    advances: 4,
    duplicates: 1,
    recoveries: 2,
    revisionMonotonic: true,
    idempotent: true,
    leaseExpiryDetected: true,
    resumedFromNeedsRecovery: true,
    restartRecovered: true,
    liveLeaseKept: true,
    progressRenewed: true,
    finalState: 'running',
    finalRevision: 4,
    steps,
    ...overrides
  }
}

const healthyTests = { exit: 0, passed: 7, summaryError: null }

test('S08 退出码独占', () => assert.equal(EXIT_EVOLUTION_CONTROLLER, 176))
test('S08 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 7))
test('S08 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 7)
})
test('S08 健康 tick 序列判定全部通过', () => {
  const checks = buildChecks(summary(), healthyTests, [])
  assert.equal(checks.length, CHECK_COUNT)
  assert.deepEqual(checks.filter((check) => !check.ok).map((check) => check.name), [])
})
test('S08 重复推进与租约失效判定失败', () => {
  const damaged = buildChecks(
    summary({ ticks: 4, advances: 5, duplicates: 0, idempotent: false, leaseExpiryDetected: false, recoveries: 0, steps: [] }),
    healthyTests,
    []
  )
  const failed = damaged.filter((check) => !check.ok).map((check) => check.name)
  assert.ok(failed.includes('tick-sequence-length'))
  assert.ok(failed.includes('advance-count'))
  assert.ok(failed.includes('duplicate-tick-observed'))
  assert.ok(failed.includes('duplicate-tick-idempotent'))
  assert.ok(failed.includes('lease-expiry-detected'))
})
test('S08 恢复链路缺失判定失败', () => {
  const damaged = buildChecks(
    summary({ restartRecovered: false, resumedFromNeedsRecovery: false, liveLeaseKept: false, progressRenewed: false, finalState: 'needs_recovery', finalRevision: 3, revisionMonotonic: false }),
    healthyTests,
    ['控制器不得包含 go func(']
  )
  const failed = damaged.filter((check) => !check.ok).map((check) => check.name)
  assert.ok(failed.includes('restart-recovered'))
  assert.ok(failed.includes('resumed-from-needs-recovery'))
  assert.ok(failed.includes('live-lease-kept'))
  assert.ok(failed.includes('progress-renewed-lease'))
  assert.ok(failed.includes('final-state-running'))
  assert.ok(failed.includes('revision-monotonic'))
  assert.ok(failed.includes('services-source-clean'))
})
test('S08 渲染包含判定与接入包路径', () => {
  const text = renderEvidence({ exit: 0, passed: 7, summary: summary() }, { verdict: 'READY_FOR_APPROVAL' })
  assert.ok(text.includes('rows=7 guards=7 goPassed=7 ticks=5'))
  assert.ok(text.includes('verdict=READY_FOR_APPROVAL admission=artifacts/rsi/m15-s08/ADMISSION.json'))
  assert.equal((text.match(/m15-s08 /g) ?? []).length, 7)
})
test('S08 --verify 依据文件哈希判定', () => {
  const root = mkdtempSync(join(tmpdir(), 'm15-s08-'))
  const payload = 'controller evidence'
  const path = join(root, 'evidence.log')
  writeFileSync(path, payload)
  const digest = createHash('sha256').update(payload).digest('hex')
  const admission = {
    schemaVersion: 1,
    stepId: 'M15-S08',
    verdict: 'READY_FOR_APPROVAL',
    checks: buildChecks(summary(), healthyTests, []),
    files: [{ path: 'evidence.log', bytes: payload.length, sha256: digest }]
  }
  assert.equal(sha256File(path), digest)
  assert.deepEqual(verifyAdmission(root, admission).problems, [])
  assert.equal(verifyAdmission(root, { ...admission, files: [{ path: 'evidence.log', bytes: payload.length + 1, sha256: digest }] }).ok, false)
  assert.equal(verifyAdmission(root, { ...admission, verdict: 'BLOCKED' }).ok, false)
  assert.equal(verifyAdmission(root, { ...admission, checks: [] }).ok, false)
})
