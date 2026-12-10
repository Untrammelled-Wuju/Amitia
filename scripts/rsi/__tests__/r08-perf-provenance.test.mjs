import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  METRIC_KIND,
  discoverRealPackages,
  envSnapshot,
  parseVitestSummary,
  readInstalledPlugins,
  repoRoot
} from '../perf/provenance.mjs'
import { parseFlutterSummary } from '../perf/mobile-perf-matrix.mjs'

test('R08-05 真实包发现按版本去重并选最新', () => {
  const discovered = discoverRealPackages(repoRoot)
  assert.ok(discovered.fileCount > 0)
  assert.equal(discovered.uniqueIds.length, discovered.packages.length)
  assert.equal(new Set(discovered.uniqueIds).size, discovered.uniqueIds.length)
  assert.ok(discovered.packages.every((pkg) => pkg.absolutePath.startsWith(discovered.source)))
})

test('R08-05 只读 installed/enabled 计数', () => {
  const installed = readInstalledPlugins(repoRoot)
  assert.equal(installed.available, true)
  assert.ok(installed.total > 0)
  assert.ok(installed.enabled > 0)
  assert.equal(installed.thirdParty.length + installed.builtin, installed.total)
})

test('R08-05 环境快照包含工具链与硬件', () => {
  const snapshot = envSnapshot()
  assert.ok(snapshot.capturedAt)
  assert.ok(snapshot.toolchain.node && snapshot.toolchain.node.includes('v'))
  assert.ok(snapshot.toolchain.go)
  assert.ok(snapshot.host.platform)
  assert.equal(METRIC_KIND.measured, 'measured')
  assert.equal(METRIC_KIND.blocked, 'blocked')
})

test('R08-05 vitest/flutter 输出解析', () => {
  assert.deepEqual(parseVitestSummary('Tests  28 passed (28)'), { passed: 28, total: 28, failed: 0 })
  assert.deepEqual(parseVitestSummary('Tests  2 failed | 26 passed (28)'), { passed: 26, failed: 2, total: 28 })
  assert.deepEqual(parseFlutterSummary('00:01 +12: All tests passed!'), { passed: 12, failed: 0, total: 12 })
  assert.deepEqual(parseFlutterSummary('00:01 +11 -1: Some tests failed.'), { passed: 11, failed: 1, total: 12 })
})
