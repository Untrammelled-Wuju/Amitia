import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, writeFileSync } from 'node:fs'
import { createHash } from 'node:crypto'
import { join } from 'node:path'
import { tmpdir } from 'node:os'
import {
  CHECK_COUNT,
  EVIDENCE_ROWS,
  EXIT_EVOLUTION_E2E,
  SOURCE_GUARDS,
  buildChecks,
  renderEvidence,
  sha256File,
  validateSource,
  verifyAdmission
} from '../m15-s07-e2e.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

function summary(overrides = {}) {
  return {
    stages: 4,
    opportunityId: 'evo-opp-1111111111111111',
    goalId: 'evo-goal-2222222222222222',
    proposalId: 'evo-prop-3333333333333333',
    candidateId: 'evo-cand-4444444444444444',
    evaluationRequestId: 'evo-eval-5555555555555555',
    snapshotHash: 'evo-snap-6666666666666666',
    evidenceRefs: ['evi-trace-1', 'evi-trace-2'],
    storeWrites: 5,
    storeReads: 5,
    builderBuilds: 1,
    networkCalls: 0,
    productionWrites: 0,
    productionSees: false,
    verdict: 'accepted',
    ...overrides
  }
}

const healthyTests = { exit: 0, passed: 7, summaryError: null }

test('S07 退出码独占', () => assert.equal(EXIT_EVOLUTION_E2E, 175))
test('S07 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 7))
test('S07 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 12)
})
test('S07 健康链路判定全部通过', () => {
  const checks = buildChecks(summary(), healthyTests, [])
  assert.equal(checks.length, CHECK_COUNT)
  assert.deepEqual(checks.filter((check) => !check.ok).map((check) => check.name), [])
})
test('S07 生产触达或网络调用判定失败', () => {
  const damaged = buildChecks(summary({ productionSees: true, productionWrites: 1, networkCalls: 2, storeWrites: 3 }), healthyTests, [])
  const failed = damaged.filter((check) => !check.ok).map((check) => check.name)
  assert.ok(failed.includes('production-never-touched'))
  assert.ok(failed.includes('network-never-called'))
  assert.ok(failed.includes('store-chain-complete'))
})
test('S07 编号契约与摘要缺失判定失败', () => {
  const damaged = buildChecks(summary({ candidateId: 'cand-1', evaluationRequestId: 'eval-1', evidenceRefs: ['evi-trace-2', 'evi-trace-1'] }), { exit: 0, passed: 6, summaryError: 'bad' }, ['生产装配不得包含 RunEvolutionLoop'])
  const failed = damaged.filter((check) => !check.ok).map((check) => check.name)
  assert.ok(failed.includes('candidate-id-contract'))
  assert.ok(failed.includes('evaluation-request-contract'))
  assert.ok(failed.includes('evidence-refs-deduped-sorted'))
  assert.ok(failed.includes('services-source-clean'))
  assert.ok(failed.includes('go-test-passed-rows'))
  assert.ok(failed.includes('e2e-summary-parsed'))
})
test('S07 渲染包含判定与接入包路径', () => {
  const text = renderEvidence({ exit: 0, passed: 7, summary: summary() }, { verdict: 'READY_FOR_APPROVAL' })
  assert.ok(text.includes('rows=7 guards=12 goPassed=7 stages=4'))
  assert.ok(text.includes('verdict=READY_FOR_APPROVAL admission=artifacts/rsi/m15-s07/ADMISSION.json'))
  assert.equal((text.match(/m15-s07 /g) ?? []).length, 7)
})
test('S07 --verify 依据文件哈希判定', () => {
  const root = mkdtempSync(join(tmpdir(), 'm15-s07-'))
  const payload = 'e2e evidence'
  const path = join(root, 'evidence.log')
  writeFileSync(path, payload)
  const digest = createHash('sha256').update(payload).digest('hex')
  const admission = {
    schemaVersion: 1,
    stepId: 'M15-S07',
    verdict: 'READY_FOR_APPROVAL',
    checks: buildChecks(summary(), healthyTests, []),
    files: [{ path: 'evidence.log', bytes: payload.length, sha256: digest }]
  }
  assert.equal(sha256File(path), digest)
  assert.deepEqual(verifyAdmission(root, admission).problems, [])
  assert.equal(verifyAdmission(root, { ...admission, files: [{ path: 'evidence.log', bytes: payload.length, sha256: 'f'.repeat(64) }] }).ok, false)
  assert.equal(verifyAdmission(root, { ...admission, verdict: 'BLOCKED' }).ok, false)
  assert.equal(verifyAdmission(root, { ...admission, files: [] }).ok, false)
  assert.equal(verifyAdmission(root, { ...admission, stepId: 'M14-S08' }).ok, false)
})
