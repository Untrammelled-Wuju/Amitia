import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CANDIDATE,
  EXPECTED_ERRORS,
  SOURCE_GUARDS,
  parseFlatRow,
  parseKeyedRow,
  parseRows,
  runGoProbe,
  validateSource
} from '../b22-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B22S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
})

test('B22S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(Object.keys(EXPECTED_ERRORS).length, 9)
})

test('B22S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B22S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=242'))
  assert.equal((text.match(/b22-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B22S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b22-s03-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('event_subscription.go')))
})

test('B22S03 订阅者校验九条拒绝原文逐字命中', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftover, false)
  const keyed = {}
  for (const row of probe.rows) {
    const { key, value } = parseKeyedRow(row)
    if (!Object.prototype.hasOwnProperty.call(EXPECTED_ERRORS, key)) continue
    keyed[key] = value
  }
  for (const [key, expected] of Object.entries(EXPECTED_ERRORS)) {
    assert.equal(keyed[key], expected, key)
  }
  assert.equal(keyed['register-version'], 'event: unsupported version: subscription expects ^2, type is v1')
  assert.equal(keyed['register-thirdparty'], 'event: permission denied: third party not allowed for extension.strict.thing')
})

test('B22S03 未授权候选不可投递且容量上限生效', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const registry = parseFlatRow(probe.rows.find((row) => row.startsWith('registry ')))
  assert.equal(registry.accepted, '1')
  assert.equal(registry.installedIntoProduction, 'false')
  const denied = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve denied=')))
  assert.equal(denied.denied, '0')
  assert.equal(denied.registered, '1')
  assert.equal(denied.denyReason, 'permission_denied')
  const capacity = parseFlatRow(probe.rows.find((row) => row.startsWith('capacity ')))
  assert.equal(capacity.registered, '2')
  assert.equal(capacity.resolved, '1')
  const resolved = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve active=')))
  assert.equal(resolved.active, '1')
  assert.equal(resolved.filtered, '0')
})

test('B22S03 错误解析保留空格与冒号', () => {
  const { key, value } = parseKeyedRow('register-projection=event: invalid projection: field secret not in schema')
  assert.equal(key, 'register-projection')
  assert.equal(value, 'event: invalid projection: field secret not in schema')
  const sample = '=== RUN TestX\nb22-s03 registry accepted=1\nb22-s02 catalog entries=1\nPASS'
  const rows = parseRows(sample)
  assert.equal(rows.length, 1)
  assert.ok(rows[0].startsWith('registry '))
})

test('B22S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B22-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.installed, 0)
  assert.equal(report.coverage.candidates, 1)
  assert.equal(report.coverage.resolved, 1)
})
