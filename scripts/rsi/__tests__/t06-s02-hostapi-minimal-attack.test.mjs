import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_HOSTAPI_MINIMAL_ATTACK,
  SOURCE_GUARDS,
  rejectionShape,
  validateSource
} from '../t06-s02-hostapi-minimal-attack.mjs'
import { cardByExit, cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T06S02 退出码独占登记值', () => {
  assert.equal(EXIT_HOSTAPI_MINIMAL_ATTACK, 227)
  assert.equal(cardById('T06-S02').exitCode, EXIT_HOSTAPI_MINIMAL_ATTACK)
  assert.equal(cardByExit(EXIT_HOSTAPI_MINIMAL_ATTACK).id, 'T06-S02')
})

test('T06S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 4)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('T06S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T06S02 三类拒绝与不泄露 token 在源码中成立', () => {
  const shape = rejectionShape(repoRoot)
  assert.equal(shape.methodNotFound, true)
  assert.equal(shape.methodOnlyMessage, true)
  assert.equal(shape.versionUnsupportedUnused, true)
  assert.equal(shape.inputEcho, false)
  assert.equal(shape.extensionIdentityGuard, true)
  assert.equal(shape.generationGuard, true)
  assert.equal(shape.targetCheckerRequired, true)
})

test('T06S02 渲染包含全部证据行与退出码', () => {
  const card = cardById('T06-S02')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8 })
  assert.ok(text.includes('rows=10 exit=227 checks=8'))
  assert.equal((text.match(/t06-s02 /g) ?? []).length, 11)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T06S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t06s02-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/host_api'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/extension/kernel/host_api/gateway.go'), 'package host_api\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('scope_adapter.go')))
  assert.ok(problems.some((item) => item.includes('types.go')))
})

test('T06S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w1/T06-S02.json')
  assert.ok(existsSync(path))
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 227)
  assert.equal(report.cannotTakeOver.includes('HostAPIGateway.Call'), true)
})
