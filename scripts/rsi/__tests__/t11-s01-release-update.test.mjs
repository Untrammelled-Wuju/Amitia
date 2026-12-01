import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_RELEASE_UPDATE,
  SOURCE_GUARDS,
  hasUserConfirmGate,
  releaseCheckStaysLocal,
  rollbackPathOwned,
  validateSource
} from '../t11-s01-release-update.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T11S01 退出码独占登记值', () => {
  assert.equal(EXIT_RELEASE_UPDATE, 236)
  assert.equal(cardById('T11-S01').exitCode, EXIT_RELEASE_UPDATE)
})

test('T11S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 11)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('T11S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T11S01 更新检查与回滚归属在真实仓库成立', () => {
  assert.equal(releaseCheckStaysLocal(repoRoot), true)
  assert.equal(hasUserConfirmGate(repoRoot), true)
  assert.equal(rollbackPathOwned(repoRoot), true)
})

test('T11S01 渲染包含全部证据行与退出码', () => {
  const card = cardById('T11-S01')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8 })
  assert.ok(text.includes('rows=11 exit=236 checks=8'))
  assert.equal((text.match(/t11-s01 /g) ?? []).length, 12)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T11S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t11s01-'))
  mkdirSync(resolve(root, 'backend/internal/system'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/system/release_check_service.go'), 'package system\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('release_check_service.go')))
})

test('T11S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w2/T11-S01.json')
  assert.ok(existsSync(path))
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 236)
  assert.equal(report.checks.length, 8)
})
