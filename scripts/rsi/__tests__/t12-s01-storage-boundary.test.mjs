import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_STORAGE_BOUNDARY,
  SOURCE_GUARDS,
  bridgeSurface,
  brokerSurface,
  migrationNamespaceShape,
  scanKernelDatabaseImports,
  schemaSurface,
  storageRouteWiring,
  validateSource
} from '../t12-s01-storage-boundary.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T12S01 退出码独占登记值', () => {
  assert.equal(EXIT_STORAGE_BOUNDARY, 238)
  assert.equal(cardById('T12-S01').exitCode, EXIT_STORAGE_BOUNDARY)
})

test('T12S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 13)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('T12S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T12S01 内核零导入后端数据源', () => {
  const scan = scanKernelDatabaseImports(repoRoot)
  assert.ok(scan.scanned > 1000)
  assert.deepEqual(scan.imports, [])
  assert.deepEqual(scan.raw, [{ file: 'internal/extension/kernel/authority/trusted_root.go', hits: 1 }])
})

test('T12S01 存储桥与 broker 边界真实存在', () => {
  const bridge = bridgeSurface(repoRoot)
  assert.equal(bridge.providerInterface, true)
  assert.equal(bridge.guardedNilReceiver, true)
  assert.equal(bridge.failsClosed, true)
  const broker = brokerSurface(repoRoot)
  assert.equal(broker.ownScope, true)
  assert.equal(broker.rejectsEmptyOwner, true)
  assert.equal(broker.rejectsEmptyNamespace, true)
  assert.equal(broker.casVersioned, true)
  const schema = schemaSurface(repoRoot)
  assert.ok(schema.extensionTables > 100)
  assert.equal(schema.kvStateCompositePk, true)
  assert.equal(schema.auditTable, true)
  const migration = migrationNamespaceShape(repoRoot)
  assert.equal(migration.requiresExtensionPrefix, true)
  assert.equal(migration.rejectsHostTables, true)
})

test('T12S01 存储路由只经三条 host 方法进入桥接', () => {
  const wiring = storageRouteWiring(repoRoot)
  assert.equal(wiring.routesRegistered, true)
  assert.equal(wiring.highRisk, true)
  assert.equal(wiring.providerWired, true)
  assert.equal(wiring.wiringSite, 'backend/cmd/server/router.go')
})

test('T12S01 渲染包含全部证据行与退出码', () => {
  const card = cardById('T12-S01')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 10 })
  assert.ok(text.includes('rows=13 exit=238 checks=10'))
  assert.equal((text.match(/t12-s01 /g) ?? []).length, 14)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T12S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t12s01-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/storage'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/extension/kernel/storage/broker.go'), 'package storage\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('storage_bridge.go')))
  assert.equal(scanKernelDatabaseImports(root).scanned, 1)
})

test('T12S01 已落盘报告通过 schema 校验', async () => {
  const { existsSync, readFileSync } = await import('node:fs')
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w4/T12-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 238)
})
