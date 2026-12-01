import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_TRUST_IDENTITY,
  SOURCE_GUARDS,
  countBrokerDeclarations,
  validateSource
} from '../t01-s01-trust-identity.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T01S01 退出码独占登记值', () => {
  assert.equal(EXIT_TRUST_IDENTITY, 216)
  assert.equal(cardById('T01-S01').exitCode, EXIT_TRUST_IDENTITY)
})

test('T01S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 8)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('T01S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T01S01 授权权威只有一个实现', () => {
  assert.equal(countBrokerDeclarations(repoRoot), 1)
})

test('T01S01 渲染包含全部证据行与退出码', () => {
  const card = cardById('T01-S01')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 6 })
  assert.ok(text.includes('rows=8 exit=216 checks=6'))
  assert.equal((text.match(/t01-s01 /g) ?? []).length, 9)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T01S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t01-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/authority'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/extension/kernel/authority/trusted_root.go'), 'package authority\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('trusted_root.go')))
})

test('T01S01 已落盘报告通过 schema 校验', async () => {
  const { existsSync, readFileSync } = await import('node:fs')
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w1/T01-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 216)
})
