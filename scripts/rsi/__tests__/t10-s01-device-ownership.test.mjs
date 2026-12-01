import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_DEVICE_OWNERSHIP,
  SOURCE_GUARDS,
  authorityFenceShape,
  ownedResourceWriters,
  revisionCasShape,
  uniqueApplyDeclarations,
  validateSource
} from '../t10-s01-device-ownership.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T10S01 退出码独占登记值', () => {
  assert.equal(EXIT_DEVICE_OWNERSHIP, 234)
  assert.equal(cardById('T10-S01').exitCode, EXIT_DEVICE_OWNERSHIP)
})

test('T10S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 12)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('T10S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T10S01 归属写入面与 CAS 形状符合登记', () => {
  assert.equal(uniqueApplyDeclarations(repoRoot), 1)
  const writers = ownedResourceWriters(repoRoot)
  assert.deepEqual(writers, [
    'internal/chat/backup_contributor.go',
    'internal/devicemesh/business/runtime_state_backup.go',
    'internal/devicemesh/coordination/ownership.go',
    'internal/worldbook/backup_contributor.go'
  ])
  assert.equal(writers.filter((file) => file.startsWith('internal/devicemesh/coordination/')).length, 1)
})

test('T10S01 revision CAS 与权威围栏真实存在', () => {
  const cas = revisionCasShape(repoRoot)
  assert.equal(cas.comparesExpected, true)
  assert.equal(cas.rejectsCurrentIllegal, true)
  assert.equal(cas.checkpointException, true)
  assert.equal(cas.increments, true)
  const fence = authorityFenceShape(repoRoot)
  assert.equal(fence.requiresBarrier, true)
  assert.equal(fence.joinsCause, true)
  assert.equal(fence.monotonic, true)
  assert.equal(fence.validatesActors, true)
})

test('T10S01 渲染包含全部证据行与退出码', () => {
  const card = cardById('T10-S01')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8 })
  assert.ok(text.includes('rows=12 exit=234 checks=8'))
  assert.equal((text.match(/t10-s01 /g) ?? []).length, 13)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T10S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t10s01-'))
  mkdirSync(resolve(root, 'backend/internal/devicemesh/coordination'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/devicemesh/coordination/ownership.go'), 'package coordination\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('commit_authorities.go')))
})

test('T10S01 已落盘报告通过 schema 校验', async () => {
  const { existsSync, readFileSync } = await import('node:fs')
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w4/T10-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 234)
})
