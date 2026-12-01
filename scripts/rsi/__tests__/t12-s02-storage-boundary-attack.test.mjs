import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_STORAGE_ATTACK,
  SOURCE_GUARDS,
  TEST_FILE,
  kernelStateAccessors,
  kvIsolation,
  namespaceGuard,
  pluginSurfaceHandles,
  temporaryDatabaseOnly,
  validateSource
} from '../t12-s02-storage-boundary-attack.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T12S02 退出码独占登记值', () => {
  assert.equal(EXIT_STORAGE_ATTACK, 239)
  assert.equal(cardById('T12-S02').exitCode, EXIT_STORAGE_ATTACK)
})

test('T12S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 12)
  assert.equal(SOURCE_GUARDS.length, 5)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('T12S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T12S02 插件面无 *sql.DB 且内核仅一个装配访问器', () => {
  const surface = pluginSurfaceHandles(repoRoot)
  assert.ok(surface.files > 5)
  assert.deepEqual(surface.hits, [])
  const accessors = kernelStateAccessors(repoRoot)
  assert.equal(accessors.storeAccessor, true)
  assert.equal(accessors.noOtherAccessor, true)
})

test('T12S02 命名空间隔离与迁移守卫真实存在', () => {
  const isolation = kvIsolation(repoRoot)
  assert.equal(isolation.compositeKey, true)
  assert.equal(isolation.casVersioned, true)
  assert.equal(isolation.softVersionBump, true)
  const namespace = namespaceGuard(repoRoot)
  assert.equal(namespace.prefixRequired, true)
  assert.equal(namespace.namespaceMatch, true)
  assert.equal(namespace.hostBlocked, true)
  assert.equal(namespace.systemBlocked, true)
  assert.equal(namespace.forbiddenKeywords, true)
})

test('T12S02 对抗测试带 rsi_trust 标签且只用临时目录建库', () => {
  const text = readFileSync(resolve(repoRoot, TEST_FILE), 'utf8')
  assert.ok(text.startsWith('//go:build rsi_trust'))
  const database = temporaryDatabaseOnly(repoRoot)
  assert.equal(database.tempDir, true)
  assert.equal(database.production, false)
  assert.equal(database.ownOpen, false)
})

test('T12S02 渲染包含全部证据行与退出码', () => {
  const card = cardById('T12-S02')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 9 })
  assert.ok(text.includes('rows=12 exit=239 checks=9'))
  assert.equal((text.match(/t12-s02 /g) ?? []).length, 13)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T12S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t12s02-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/migration'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/extension/kernel/migration/namespace_validator.go'), 'package migration\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('namespace_validator.go')))
})

test('T12S02 已落盘报告通过 schema 校验', async () => {
  const { existsSync } = await import('node:fs')
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w4/T12-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 239)
})
