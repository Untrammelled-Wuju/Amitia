import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_HOST_ISOLATION_ATTACK,
  GO_TEST_TAG,
  REQUIRED_GO_TESTS,
  SOURCE_GUARDS,
  missingGoTests,
  validateSource
} from '../t03-s02-host-isolation-attack.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T03S02 退出码独占登记值', () => {
  assert.equal(EXIT_HOST_ISOLATION_ATTACK, 221)
  assert.equal(cardById('T03-S02').exitCode, EXIT_HOST_ISOLATION_ATTACK)
})

test('T03S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 2)
  assert.equal(REQUIRED_GO_TESTS.length, 6)
  assert.equal(GO_TEST_TAG, 'rsi_trust')
})

test('T03S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T03S02 未执行的对抗用例必须被点名而不是静默通过', () => {
  assert.deepEqual(missingGoTests(''), REQUIRED_GO_TESTS)
  const partial = `--- PASS: ${REQUIRED_GO_TESTS[0]}\n`
  assert.deepEqual(missingGoTests(partial), REQUIRED_GO_TESTS.slice(1))
  const allPass = REQUIRED_GO_TESTS.map((name) => `--- PASS: ${name}`).join('\n')
  assert.deepEqual(missingGoTests(allPass), [])
})

test('T03S02 渲染包含全部证据行与退出码', () => {
  const card = cardById('T03-S02')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7 })
  assert.ok(text.includes('rows=10 exit=221 checks=7'))
  assert.equal((text.match(/t03-s02 /g) ?? []).length, 11)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T03S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t03s02-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/trusted_service'), { recursive: true })
  writeFileSync(
    resolve(root, 'backend/internal/extension/kernel/trusted_service/t03_s02_host_isolation_attack_rsi_trust_test.go'),
    'package trusted_service\n',
    'utf8'
  )
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('TestRSITrustQuarantineBlocksRecovery')))
  assert.ok(problems.some((item) => item.includes('t03_s02_host_isolation_attack_rsi_trust_test.go')))
})

test('T03S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w2/T03-S02.json')
  assert.ok(existsSync(path))
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 221)
  assert.equal(report.checks.length, 7)
})
