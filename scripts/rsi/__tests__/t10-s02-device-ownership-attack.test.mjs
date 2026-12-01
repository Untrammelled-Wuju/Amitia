import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_DEVICE_ATTACK,
  SOURCE_GUARDS,
  TEST_FILE,
  casGuard,
  fenceGuard,
  sentinelErrors,
  temporaryDatabaseOnly,
  validateSource
} from '../t10-s02-device-ownership-attack.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T10S02 退出码独占登记值', () => {
  assert.equal(EXIT_DEVICE_ATTACK, 235)
  assert.equal(cardById('T10-S02').exitCode, EXIT_DEVICE_ATTACK)
})

test('T10S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 12)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('T10S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T10S02 拒绝原文与 CAS 围栏真实存在', () => {
  const sentinels = sentinelErrors(repoRoot)
  assert.equal(sentinels.resourceVersion, true)
  assert.equal(sentinels.wrongOwner, true)
  assert.equal(sentinels.requestConflict, true)
  assert.equal(sentinels.pendingLimit, true)
  const cas = casGuard(repoRoot)
  assert.equal(cas.comparesExpected, true)
  assert.equal(cas.reportsActual, true)
  assert.equal(cas.rejectsOwnerMismatch, true)
  const fence = fenceGuard(repoRoot)
  assert.equal(fence.rejectsNonPositive, true)
  assert.equal(fence.monotonic, true)
  assert.equal(fence.rejectsStale, true)
})

test('T10S02 对抗测试带 rsi_trust 标签且不自行开库', () => {
  const text = readFileSync(resolve(repoRoot, TEST_FILE), 'utf8')
  assert.ok(text.startsWith('//go:build rsi_trust'))
  const database = temporaryDatabaseOnly(repoRoot)
  assert.equal(database.harness, true)
  assert.equal(database.production, false)
  assert.equal(database.ownOpen, false)
})

test('T10S02 渲染包含全部证据行与退出码', () => {
  const card = cardById('T10-S02')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8 })
  assert.ok(text.includes('rows=12 exit=235 checks=8'))
  assert.equal((text.match(/t10-s02 /g) ?? []).length, 13)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T10S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t10s02-'))
  mkdirSync(resolve(root, 'backend/internal/devicemesh/coordination'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/devicemesh/coordination/remote_authority.go'), 'package coordination\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('ownership.go')))
})

test('T10S02 已落盘报告通过 schema 校验', async () => {
  const { existsSync } = await import('node:fs')
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w4/T10-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 235)
})
