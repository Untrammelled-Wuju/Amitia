import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { repoRoot } from '../toolchain-preflight.mjs'
import {
  EVIDENCE_ROWS,
  EXIT_PROMOTION_STATUS,
  FRONT_TEST_COUNT,
  GO_PASSED,
  ROUTE_BASELINE_PATH,
  SOURCE_GUARDS,
  readOnlyViolations,
  renderEvidence,
  routeBaselineProblems,
  validateSource
} from '../m17-s05-status.mjs'

test('M17S05 退出码独占', () => assert.equal(EXIT_PROMOTION_STATUS, 197))

test('M17S05 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 6))

test('M17S05 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 7)
})

test('M17S05 只读面板拒绝变更能力', () => {
  const violations = readOnlyViolations('apiClient.post("/x")')
  assert.ok(violations.includes('apiClient'))
  assert.ok(violations.includes('.post('))
  assert.deepEqual(readOnlyViolations('const view = projectPromotionStatus()'), [])
})

test('M17S05 路由基线锁定', () => {
  const baseline = JSON.parse(readFileSync(resolve(repoRoot, ROUTE_BASELINE_PATH), 'utf8'))
  assert.deepEqual(routeBaselineProblems(baseline), [])
  const tampered = routeBaselineProblems({ schemaVersion: 1, routeCount: 99, digest: baseline.digest })
  assert.equal(tampered.length, 1)
  assert.equal(routeBaselineProblems({ ...baseline, digest: 'deadbeef' }).length, 1)
})

test('M17S05 渲染包含六行证据', () => {
  const text = renderEvidence({ exit: 0, passed: GO_PASSED }, { exit: 0, passed: FRONT_TEST_COUNT })
  assert.ok(text.includes(`rows=6 guards=7 frontPassed=${FRONT_TEST_COUNT} goPassed=${GO_PASSED}`))
  assert.ok(text.includes('vitest run src/__tests__/promotionStatus.test.ts exit=0 passed=9'))
  assert.equal((text.match(/m17-s05 /g) ?? []).length, 6)
})
