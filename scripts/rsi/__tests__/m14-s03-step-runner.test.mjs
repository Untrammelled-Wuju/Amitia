import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_STEP_RUNNER, SOURCE_CHECKS, SOURCE_GUARDS, renderEvidence, validateSource } from '../m14-s03-step-runner.mjs'

test('M14S03 退出码独占', () => assert.equal(EXIT_STEP_RUNNER, 160))
test('M14S03 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 13))
test('M14S03 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
  assert.equal(SOURCE_CHECKS.length, 6)
})
test('M14S03 渲染包含 13 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 13 })
  assert.ok(text.includes('rows=13 guards=16 goPassed=13'))
  assert.ok(text.includes('go test -tags rsi_experiment exit=0'))
  assert.equal((text.match(/m14-s03 /g) ?? []).length, 13)
})
test('M14S03 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('same stage attempt'))
  assert.ok(EVIDENCE_ROWS[6].includes('live mode without port'))
  assert.ok(EVIDENCE_ROWS[8].includes('duplicate deterministic id'))
  assert.ok(EVIDENCE_ROWS[12].includes('operation id deterministic'))
})
test('M14S03 守卫点名确定性入队与 dry-run', () => {
  assert.ok(SOURCE_GUARDS.includes('DefaultCampaignStageTaskRunID'))
  assert.ok(SOURCE_GUARDS.includes('StepRunnerPort'))
  assert.ok(SOURCE_CHECKS.some((check) => check.label.includes('dry-run')))
})
