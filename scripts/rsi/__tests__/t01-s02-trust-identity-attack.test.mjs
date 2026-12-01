import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_TRUST_IDENTITY_ATTACK,
  SOURCE_GUARDS,
  brokerOrder,
  lowerPermissionShape,
  validateSource
} from '../t01-s02-trust-identity-attack.mjs'
import { cardByExit, cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T01S02 退出码独占登记值', () => {
  assert.equal(EXIT_TRUST_IDENTITY_ATTACK, 217)
  assert.equal(cardById('T01-S02').exitCode, EXIT_TRUST_IDENTITY_ATTACK)
  assert.equal(cardByExit(EXIT_TRUST_IDENTITY_ATTACK).id, 'T01-S02')
})

test('T01S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('T01S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T01S02 裁决顺序与降级结构符合声明', () => {
  const order = brokerOrder(repoRoot)
  assert.ok(order.trustedOnly >= 0)
  assert.ok(order.scopeCheck > order.trustedOnly)
  assert.ok(order.grantMatch > order.scopeCheck)
  assert.ok(order.audit > order.grantMatch)
  const shape = lowerPermissionShape(repoRoot)
  assert.equal(shape.hasDowngrade, true)
  assert.equal(shape.downgradeTarget, true)
  assert.equal(shape.fallsThrough, true)
  assert.equal(shape.upscaleBranch, false)
})

test('T01S02 渲染包含全部证据行与退出码', () => {
  const card = cardById('T01-S02')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7 })
  assert.ok(text.includes('rows=10 exit=217 checks=7'))
  assert.equal((text.match(/t01-s02 /g) ?? []).length, 11)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T01S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t01s02-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/authority'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/extension/kernel/authority/trusted_root.go'), 'package authority\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('permission/broker.go')))
})

test('T01S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w1/T01-S02.json')
  assert.ok(existsSync(path))
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 217)
  assert.equal(report.checks.length, 7)
})
