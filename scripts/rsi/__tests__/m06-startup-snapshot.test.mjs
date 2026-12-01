import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  COUNTS,
  EXIT_STARTUP,
  RUN_PATTERN,
  expectedRows,
  parseHealth,
  parseStartupRows,
  render,
  summarizeProcesses,
  validateSnapshot
} from '../m06-s09-startup-snapshot.mjs'

function snapshot() {
  return {
    rows: expectedRows(),
    goExit: 0,
    health: { ready: true, checks: { runtime: { readyCount: 8 } } },
    installed: 26,
    enabled: 14,
    processes: { core: 1, pluginHost: 1, isolatedModules: 1, qdrant: 1, surrealdb: 1, browser: 8 }
  }
}

test('M06S09 退出码和执行模式固定', () => {
  assert.equal(EXIT_STARTUP, 73)
  assert.equal(RUN_PATTERN, 'TestPluginStartupSnapshotNoImplicitWorkers')
  assert.deepEqual(COUNTS, [0, 1, 3, 5, 10, 1000])
})

test('M06S09 六档启动证据逐条生成', () => {
  assert.equal(expectedRows().length, 6)
  assert.ok(expectedRows().every((row) => row.includes('processes=0 workers=0 spawn_calls=0')))
})

test('M06S09 完整快照通过校验', () => {
  assert.deepEqual(validateSnapshot(snapshot()), [])
})

test('M06S09 缺行、非 ready 与逐插件进程会失败', () => {
  assert.ok(validateSnapshot({ ...snapshot(), rows: expectedRows().slice(0, 5) }).some((item) => item.includes('missing startup row')))
  assert.ok(validateSnapshot({ ...snapshot(), health: { ready: false, checks: { runtime: { readyCount: 8 } } } }).some((item) => item.includes('ready')))
  assert.ok(validateSnapshot({ ...snapshot(), processes: { ...snapshot().processes, pluginHost: 26 } }).some((item) => item.includes('scales one-to-one')))
})

test('M06S09 健康与进程解析稳定', () => {
  assert.equal(parseHealth('{"data":{"ready":true}}').ready, true)
  const processText = [
    '1 0 1 00:01 /tmp/desktop/resources/core/AmitiaCore',
    '2 1 1 00:01 /tmp/desktop/resources/core/AmitiaCore --parent-bound-child /tmp/AmitiaData/qdrant/qdrant',
    '3 1 1 00:01 /tmp/AmitiaData/qdrant/qdrant',
    '4 1 1 00:01 /tmp/AmitiaData/plugin-host/dist/index.js',
    '5 1 1 00:01 node --permission /tmp/AmitiaData/plugin-host/dist/index.js'
  ].join('\n')
  const processes = summarizeProcesses(processText)
  assert.equal(processes.core, 1)
  assert.equal(processes.qdrant, 1)
  assert.equal(processes.pluginHost, 1)
  assert.equal(processes.isolatedModules, 1)
})

test('M06S09 行解析只接受 m06-s07 证据前缀', () => {
  const log = [
    'm06-s07 startup plugins=0 processes=0 workers=0 spawn_calls=0',
    'm06-s07-detail ignored',
    'm06-s07 startup plugins=1 processes=0 workers=0 spawn_calls=0'
  ].join('\n')
  assert.deepEqual(parseStartupRows(log), expectedRows().slice(0, 2))
})

test('M06S09 渲染包含本地六档和真实现场', () => {
  const text = render(snapshot())
  assert.ok(text.includes('live installed=26 enabled=14 ready=true'))
  assert.equal((text.match(/m06-s09 startup plugins=/g) ?? []).length, 6)
})
