import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { test } from 'node:test'
import { OUTPUT, TARGETS, allInstalled, originalEnabled } from '../m00-s08-real-plugin-baseline.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

function report() {
  return JSON.parse(readFileSync(resolve(repoRoot, OUTPUT), 'utf8'))
}

test('M00S08 五档目标固定', () => {
  assert.deepEqual(TARGETS, [0, 1, 3, 5, 10])
})

test('M00S08 报告包含五档真实插件数据', () => {
  const data = report()
  assert.deepEqual(data.results.map((item) => item.enabledPlugins), TARGETS)
  for (const item of data.results) {
    assert.ok(item.startupMs > 0)
    assert.ok(item.processes.rssMB > 0)
    assert.equal(item.readyCount, 8)
    assert.equal(item.degradedCount, 0)
    assert.ok(item.healthLatency.p50 > 0)
    assert.ok(item.kernelStatusLatency.p50 > 0)
  }
})

test('M00S08 固定设备信息完整', () => {
  const data = report()
  assert.equal(data.device.platform, 'darwin')
  assert.equal(data.device.architecture, 'arm64')
  assert.ok(data.device.hostname.length > 0)
  assert.ok(data.device.cpus >= 1)
})

test('M00S08 插件状态已恢复', () => {
  const data = report()
  assert.deepEqual(data.restoredEnabledPlugins, data.originalEnabledPlugins)
  assert.deepEqual(originalEnabled(repoRoot), data.originalEnabledPlugins)
  assert.ok(allInstalled(repoRoot).length >= data.originalEnabledPlugins.length)
})

test('M00S08 每档都有独立进程与内存采样', () => {
  const data = report()
  for (const item of data.results) {
    assert.equal(item.processes.counts.core, 1)
    assert.equal(item.processes.counts.qdrant, 1)
    assert.equal(item.processes.counts.surrealdb, 1)
    assert.ok(item.processes.counts.desktop >= 1)
    assert.ok(item.processes.counts.browser >= 1)
  }
})
