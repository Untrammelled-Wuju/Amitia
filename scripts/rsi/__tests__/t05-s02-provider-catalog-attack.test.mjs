import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  DECISION_NOTE,
  DECISION_REQUIRED,
  EVIDENCE_ROWS,
  EXIT_PROVIDER_CATALOG_ATTACK,
  SOURCE_GUARDS,
  gateTagIsolated,
  productionOverrideSites,
  validateSource
} from '../t05-s02-provider-catalog-attack.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T05S02 退出码独占登记值', () => {
  assert.equal(EXIT_PROVIDER_CATALOG_ATTACK, 225)
  assert.equal(cardById('T05-S02').exitCode, EXIT_PROVIDER_CATALOG_ATTACK)
})

test('T05S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 3)
})

test('T05S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T05S02 信任闸已合入默认编译', () => {
  assert.ok(!String(gateTagIsolated(repoRoot) ?? '').startsWith('//go:build rsi_'))
  const sites = productionOverrideSites(repoRoot)
  assert.equal(sites.runtimeType, true)
  assert.equal(sites.handlerName, true)
  assert.equal(sites.priority, true)
  assert.equal(sites.wiresGate, false)
})

test('T05S02 决策标记必须为真且带说明', () => {
  assert.equal(DECISION_REQUIRED, true)
  assert.ok(DECISION_NOTE.includes('默认关闭'))
  assert.ok(DECISION_NOTE.includes('产品决策'))
})

test('T05S02 渲染包含全部证据行与退出码', () => {
  const card = cardById('T05-S02')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7 })
  assert.ok(text.includes('rows=10 exit=225 checks=7'))
  assert.equal((text.match(/t05-s02 /g) ?? []).length, 11)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T05S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t05s02-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/capability'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/extension/kernel/capability/manifest_trust_gate.go'), 'package capability\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('AdmitManifestOverride')))
  assert.ok(problems.some((item) => item.includes('manifest_provider_adapter.go')))
})

test('T05S02 已落盘报告通过 schema 校验且带决策字段', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w3/T05-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 225)
  assert.equal(report.decisionRequired, true)
  assert.equal(report.decisionNote, DECISION_NOTE)
})
