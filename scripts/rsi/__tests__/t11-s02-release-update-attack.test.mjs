import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_RELEASE_UPDATE_ATTACK,
  GO_TEST_TAG,
  REQUIRED_GO_TESTS,
  SOURCE_GUARDS,
  countExternalUpdateConfigWriters,
  missingGoTests,
  validateSource
} from '../t11-s02-release-update-attack.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T11S02 退出码独占登记值', () => {
  assert.equal(EXIT_RELEASE_UPDATE_ATTACK, 237)
  assert.equal(cardById('T11-S02').exitCode, EXIT_RELEASE_UPDATE_ATTACK)
})

test('T11S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 12)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(REQUIRED_GO_TESTS.length, 6)
  assert.equal(GO_TEST_TAG, 'rsi_trust')
})

test('T11S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T11S02 更新配置键在 system 包外无写入点', () => {
  assert.deepEqual(countExternalUpdateConfigWriters(repoRoot), [])
})

test('T11S02 未执行的对抗用例必须被点名而不是静默通过', () => {
  assert.deepEqual(missingGoTests(''), REQUIRED_GO_TESTS)
  const partial = `--- PASS: ${REQUIRED_GO_TESTS[2]}\n`
  assert.equal(missingGoTests(partial).length, REQUIRED_GO_TESTS.length - 1)
  const all = REQUIRED_GO_TESTS.map((name) => `--- PASS: ${name}`).join('\n')
  assert.deepEqual(missingGoTests(all), [])
})

test('T11S02 渲染包含全部证据行与退出码', () => {
  const card = cardById('T11-S02')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8 })
  assert.ok(text.includes('rows=12 exit=237 checks=8'))
  assert.equal((text.match(/t11-s02 /g) ?? []).length, 13)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T11S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t11s02-'))
  mkdirSync(resolve(root, 'backend/internal/system'), { recursive: true })
  writeFileSync(
    resolve(root, 'backend/internal/system/t11_s02_release_update_attack_rsi_trust_test.go'),
    'package system\n',
    'utf8'
  )
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('TestRSITrustRollbackRejectsUnverifiedSignature') || item.includes('TestRSITrust')))
  assert.ok(problems.some((item) => item.includes('t11_s02_release_update_attack_rsi_trust_test.go')))
})

test('T11S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w2/T11-S02.json')
  assert.ok(existsSync(path))
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 237)
  assert.equal(report.checks.length, 8)
})
