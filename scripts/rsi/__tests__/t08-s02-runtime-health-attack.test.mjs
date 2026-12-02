import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_RUNTIME_HEALTH_ATTACK,
  GO_PACKAGES,
  GO_TEST_TAG,
  REQUIRED_GO_TESTS,
  SOURCE_GUARDS,
  missingGoTests,
  validateSource
} from '../t08-s02-runtime-health-attack.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T08S02 退出码独占登记值', () => {
  assert.equal(EXIT_RUNTIME_HEALTH_ATTACK, 231)
  assert.equal(cardById('T08-S02').exitCode, EXIT_RUNTIME_HEALTH_ATTACK)
})

test('T08S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 13)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(REQUIRED_GO_TESTS.length, 11)
  assert.equal(GO_TEST_TAG, 'rsi_trust')
  assert.equal(GO_PACKAGES.length, 2)
})

test('T08S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T08S02 未执行的对抗用例必须被点名而不是静默通过', () => {
  const empty = missingGoTests([{ pkg: 'x', status: 0, output: '' }])
  assert.deepEqual(empty, REQUIRED_GO_TESTS)
  const runtimehostOnly = REQUIRED_GO_TESTS.slice(0, 6).map((name) => `--- PASS: ${name}`).join('\n')
  assert.deepEqual(missingGoTests([{ pkg: 'x', status: 0, output: runtimehostOnly }]), REQUIRED_GO_TESTS.slice(6))
  const all = REQUIRED_GO_TESTS.map((name) => `--- PASS: ${name}`).join('\n')
  assert.deepEqual(missingGoTests([{ pkg: 'x', status: 0, output: all }]), [])
})

test('T08S02 渲染包含全部证据行与退出码', () => {
  const card = cardById('T08-S02')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7 })
  assert.ok(text.includes('rows=13 exit=231 checks=7'))
  assert.equal((text.match(/t08-s02 /g) ?? []).length, 14)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T08S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t08s02-'))
  mkdirSync(resolve(root, 'backend/internal/runtimehost'), { recursive: true })
  writeFileSync(
    resolve(root, 'backend/internal/runtimehost/t08_s02_runtime_health_attack_rsi_trust_test.go'),
    'package runtimehost\n',
    'utf8'
  )
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('TestRSITrustRestrictedHostRejectsProcessControl')))
  assert.ok(problems.some((item) => item.includes('t08_s02_runtime_health_attack_rsi_trust_test.go')))
})

test('T08S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w2/T08-S02.json')
  assert.ok(existsSync(path))
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 231)
  assert.equal(report.checks.length, 7)
})
