import { spawnSync } from 'node:child_process'
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_STARTUP = 73
export const BUILD_TAG = 'rsi_lifecycle'
export const PACKAGE_PATH = './internal/extension/kernel/enablement'
export const RUN_PATTERN = 'TestPluginStartupSnapshotNoImplicitWorkers'
export const SNAPSHOT_FILE = 'artifacts/rsi/m06-s09-startup-snapshot.json'
export const COUNTS = [0, 1, 3, 5, 10, 1000]

export function expectedRows() {
  return COUNTS.map((count) => `startup plugins=${count} processes=0 workers=0 spawn_calls=0`)
}

export function parseStartupRows(log) {
  return String(log ?? '')
    .split(/\r?\n/)
    .filter((line) => line.includes('m06-s07 '))
    .map((line) => line.slice(line.indexOf('m06-s07 ') + 'm06-s07 '.length).trim())
}

export function parseHealth(text) {
  const payload = JSON.parse(String(text ?? ''))
  return payload?.data ?? null
}

export function summarizeProcesses(text) {
  const lines = String(text ?? '').split(/\r?\n/).filter(Boolean)
  return {
    core: lines.filter((line) => line.includes('/desktop/resources/core/') && line.includes('AmitiaCore') && !line.includes('--parent-bound-child')).length,
    pluginHost: lines.filter((line) => line.includes('/AmitiaData/plugin-host/dist/index.js') && !line.includes('--permission')).length,
    isolatedModules: lines.filter((line) => line.includes('--permission') && line.includes('/AmitiaData/plugin-host/dist/index.js')).length,
    qdrant: lines.filter((line) => line.includes('/AmitiaData/qdrant/qdrant') && !line.includes('--parent-bound-child')).length,
    surrealdb: lines.filter((line) => line.includes('/AmitiaData/surrealdb/surreal') && !line.includes('--parent-bound-child')).length,
    browser: lines.filter((line) => line.includes('Google Chrome') && line.includes('/AmitiaData/browser/')).length
  }
}

export function validateSnapshot(snapshot) {
  const problems = []
  const rows = Array.isArray(snapshot?.rows) ? snapshot.rows : []
  for (const row of expectedRows()) {
    if (rows.filter((item) => item === row).length !== 1) problems.push(`missing startup row: ${row}`)
  }
  if (snapshot?.goExit !== 0) problems.push(`go test exit=${snapshot?.goExit} want 0`)
  if (snapshot?.health?.ready !== true) problems.push('live health ready is not true')
  if (snapshot?.health?.checks?.runtime?.readyCount !== 8) problems.push(`readyCount=${snapshot?.health?.checks?.runtime?.readyCount} want 8`)
  if (snapshot?.installed < 10) problems.push(`installed=${snapshot?.installed} want >=10`)
  if (snapshot?.processes?.pluginHost !== 1) problems.push(`pluginHost=${snapshot?.processes?.pluginHost} want 1`)
  if (snapshot?.processes?.core !== 1) problems.push(`core=${snapshot?.processes?.core} want 1`)
  if (snapshot?.processes?.qdrant !== 1) problems.push(`qdrant=${snapshot?.processes?.qdrant} want 1`)
  if (snapshot?.processes?.surrealdb !== 1) problems.push(`surrealdb=${snapshot?.processes?.surrealdb} want 1`)
  if (snapshot?.processes?.pluginHost >= snapshot?.installed) problems.push('plugin host count scales one-to-one with installed plugins')
  return problems
}

export function runSnapshot(root = repoRoot) {
  const go = spawnSync('go', ['test', '-tags', BUILD_TAG, '-race', '-count=1', '-run', RUN_PATTERN, '-v', PACKAGE_PATH], {
    cwd: resolve(root, 'backend'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 300000
  })
  const log = `${go.stdout ?? ''}${go.stderr ?? ''}`
  const endpoint = JSON.parse(readFileSync(resolve(root, 'AmitiaData/run/endpoint.json'), 'utf8'))
  const token = readFileSync(resolve(root, 'AmitiaData/security/local-token'), 'utf8').trim()
  const healthResult = spawnSync('/usr/bin/curl', ['-sS', '-m', '10', '-H', `Authorization: Bearer ${token}`, `http://127.0.0.1:${endpoint.port}/api/health`], {
    encoding: 'utf8'
  })
  const processResult = spawnSync('ps', ['-axo', 'pid,ppid,rss,etime,command'], { encoding: 'utf8' })
  const dbResult = spawnSync('sqlite3', [resolve(root, 'AmitiaData/extensions-v2/kernel.db'), 'select count(*), coalesce(sum(enabled), 0) from extension_installations;'], { encoding: 'utf8' })
  const [installedText, enabledText] = String(dbResult.stdout ?? '').trim().split('|')
  const snapshot = {
    schemaVersion: 1,
    generatedAt: new Date().toISOString(),
    endpoint,
    rows: parseStartupRows(log),
    goExit: go.status ?? 1,
    health: parseHealth(healthResult.stdout),
    processes: summarizeProcesses(processResult.stdout),
    installed: Number.parseInt(installedText, 10),
    enabled: Number.parseInt(enabledText, 10),
    actualLog: log
  }
  mkdirSync(resolve(root, 'artifacts/rsi'), { recursive: true })
  writeFileSync(resolve(root, SNAPSHOT_FILE), `${JSON.stringify(snapshot, null, 2)}\n`, 'utf8')
  return snapshot
}

export function render(snapshot) {
  const lines = [
    `invocation=startup run=${RUN_PATTERN} exit=${snapshot.goExit}`,
    ...snapshot.rows.map((row) => `m06-s09 ${row}`),
    `live installed=${snapshot.installed} enabled=${snapshot.enabled} ready=${snapshot.health?.ready === true}`
  ]
  for (const [name, count] of Object.entries(snapshot.processes)) lines.push(`live process=${name} count=${count}`)
  return `${lines.join('\n')}\n`
}

export function main(root = repoRoot) {
  const snapshot = runSnapshot(root)
  const problems = validateSnapshot(snapshot)
  process.stdout.write(render(snapshot))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  process.exit(problems.length === 0 ? 0 : EXIT_STARTUP)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
