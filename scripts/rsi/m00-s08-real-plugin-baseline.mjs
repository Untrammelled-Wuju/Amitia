import { spawnSync } from 'node:child_process'
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { performance } from 'node:perf_hooks'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const TARGETS = [0, 1, 3, 5, 10]
export const OUTPUT = 'artifacts/rsi/m00-s08-real-plugin-baseline.json'

function sqlite(root, sql) {
  const result = spawnSync('sqlite3', [resolve(root, 'AmitiaData/extensions-v2/kernel.db'), sql], { encoding: 'utf8' })
  if ((result.status ?? 1) !== 0) throw new Error(`sqlite3 failed: ${result.stderr}`)
  return String(result.stdout ?? '').trim()
}

export function originalEnabled(root) {
  return sqlite(root, 'select extension_id from extension_installations where enabled=1 order by extension_id;')
    .split(/\r?\n/)
    .filter(Boolean)
}

export function allInstalled(root) {
  return sqlite(root, 'select extension_id from extension_installations order by extension_id;')
    .split(/\r?\n/)
    .filter(Boolean)
}

function endpoint(root) {
  return JSON.parse(readFileSync(resolve(root, 'AmitiaData/run/endpoint.json'), 'utf8'))
}

function token(root) {
  return readFileSync(resolve(root, 'AmitiaData/security/local-token'), 'utf8').trim()
}

async function request(root, path, options = {}) {
  const endpointValue = endpoint(root)
  const response = await fetch(`http://127.0.0.1:${endpointValue.port}${path}`, {
    ...options,
    headers: {
      'X-Amitia-Local-Token': token(root),
      ...(options.body ? { 'Content-Type': 'application/json' } : {}),
      ...(options.headers ?? {})
    },
    signal: AbortSignal.timeout(15000)
  })
  const text = await response.text()
  let body = text
  try {
    body = text ? JSON.parse(text) : null
  } catch (error) {
    body = { raw: text, parseError: String(error) }
  }
  if (!response.ok) throw new Error(`${path} HTTP ${response.status}: ${text}`)
  return body
}

async function setExtensionEnabled(root, id, enabled) {
  return request(root, `/api/extensions/kernel/extensions/${enabled ? 'enable' : 'disable'}`, {
    method: 'POST',
    body: JSON.stringify({ id })
  })
}

async function waitHealth(root, timeoutMs = 90000) {
  const deadline = Date.now() + timeoutMs
  let lastError = null
  while (Date.now() < deadline) {
    try {
      const body = await request(root, '/api/health')
      if (body?.data?.ready === true) return body.data
    } catch (error) {
      lastError = error
    }
    await new Promise((resolveWait) => setTimeout(resolveWait, 250))
  }
  throw new Error(`等待健康检查超时: ${lastError}`)
}

export function projectProcesses(root) {
  const result = spawnSync('ps', ['-axo', 'pid,ppid,rss,etime,command'], { encoding: 'utf8' })
  const lines = String(result.stdout ?? '').split(/\r?\n/).filter((line) => line.includes(root) && !line.includes('scripts/rsi/m00-s08'))
  const classify = (line) => {
    if (line.includes('/desktop/resources/core/') && line.includes('AmitiaCore') && !line.includes('--parent-bound-child')) return 'core'
    if (line.includes('/AmitiaData/plugin-host/dist/index.js') && !line.includes('--permission')) return 'pluginHost'
    if (line.includes('/AmitiaData/plugin-host/dist/index.js') && line.includes('--permission')) return 'isolatedModule'
    if (line.includes('/AmitiaData/qdrant/qdrant') && !line.includes('--parent-bound-child')) return 'qdrant'
    if (line.includes('/AmitiaData/surrealdb/surreal') && !line.includes('--parent-bound-child')) return 'surrealdb'
    if (line.includes('/desktop/node_modules/') && line.includes('Electron')) return 'desktop'
    if (line.includes('/AmitiaData/browser/') && line.includes('Google Chrome')) return 'browser'
    return 'other'
  }
  const counts = {}
  let rssKB = 0
  for (const line of lines) {
    const match = /^\s*\d+\s+\d+\s+(\d+)\s+/.exec(line)
    if (!match) continue
    rssKB += Number(match[1])
    const kind = classify(line)
    counts[kind] = (counts[kind] ?? 0) + 1
  }
  return { lines: lines.length, counts, rssMB: Number((rssKB / 1024).toFixed(1)) }
}

async function latencySamples(root, path, count = 10) {
  const samples = []
  for (let index = 0; index < count; index += 1) {
    const started = performance.now()
    await request(root, path)
    samples.push(performance.now() - started)
  }
  samples.sort((left, right) => left - right)
  return {
    samples: samples.map((value) => Number(value.toFixed(3))),
    p50: Number(samples[Math.floor(samples.length / 2)].toFixed(3)),
    p95: Number(samples[Math.min(samples.length - 1, Math.floor(samples.length * 0.95))].toFixed(3))
  }
}

export async function applyEnabledSet(root, desired) {
  for (const id of allInstalled(root)) await setExtensionEnabled(root, id, desired.has(id))
}

function startProject(root) {
  const started = performance.now()
  const result = spawnSync('./start-all-services.sh', [], {
    cwd: root,
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 240000
  })
  if ((result.status ?? 1) !== 0) {
    throw new Error(`完整项目启动失败 exit=${result.status}\n${result.stdout ?? ''}\n${result.stderr ?? ''}`)
  }
  return Number((performance.now() - started).toFixed(3))
}

async function sample(root, count, startupMs, health) {
  const healthLatency = await latencySamples(root, '/api/health')
  const statusLatency = await latencySamples(root, '/api/extensions/kernel/status', 5)
  return {
    enabledPlugins: count,
    startupMs,
    healthLatency,
    kernelStatusLatency: statusLatency,
    processes: projectProcesses(root),
    readyCount: health?.checks?.runtime?.readyCount ?? 0,
    degradedCount: health?.checks?.runtime?.degradedCount ?? 0,
    endpoint: endpoint(root)
  }
}

export async function runBaseline(root = repoRoot) {
  const original = originalEnabled(root)
  if (original.length < 10) throw new Error(`当前启用插件不足 10 个：${original.length}`)
  const order = [
    'com.amitia/plugin-market',
    'com.amitia/dsh-compatible-host',
    ...original.filter((id) => !id.includes('/') && !id.endsWith('plugin-market') && !id.endsWith('dsh-compatible-host')),
    ...original.filter((id) => id.includes('/') && !id.endsWith('plugin-market') && !id.endsWith('dsh-compatible-host'))
  ].filter((id, index, values) => original.includes(id) && values.indexOf(id) === index)
  const results = []
  try {
    for (const count of TARGETS) {
      const desired = new Set(order.slice(0, count))
      await applyEnabledSet(root, desired)
      const startupMs = startProject(root)
      const health = await waitHealth(root)
      results.push(await sample(root, count, startupMs, health))
    }
  } finally {
    await applyEnabledSet(root, new Set(original))
    startProject(root)
    await waitHealth(root)
  }
  const report = {
    schemaVersion: 1,
    generatedAt: new Date().toISOString(),
    device: {
      platform: process.platform,
      architecture: process.arch,
      hostname: (await import('node:os')).hostname(),
      cpus: (await import('node:os')).cpus().length
    },
    restoredEnabledPlugins: originalEnabled(root),
    originalEnabledPlugins: original,
    order,
    results
  }
  mkdirSync(resolve(root, 'artifacts/rsi'), { recursive: true })
  writeFileSync(resolve(root, OUTPUT), `${JSON.stringify(report, null, 2)}\n`, 'utf8')
  return report
}

export async function restoreBaseline(root = repoRoot) {
  const report = JSON.parse(readFileSync(resolve(root, OUTPUT), 'utf8'))
  const original = new Set(report.originalEnabledPlugins)
  await applyEnabledSet(root, original)
  const startupMs = startProject(root)
  const health = await waitHealth(root)
  const restored = originalEnabled(root)
  report.restoredEnabledPlugins = restored
  report.restoreStartupMs = startupMs
  report.restoreReadyCount = health?.checks?.runtime?.readyCount ?? 0
  writeFileSync(resolve(root, OUTPUT), `${JSON.stringify(report, null, 2)}\n`, 'utf8')
  return { startupMs, readyCount: report.restoreReadyCount, enabledCount: restored.length }
}

if (process.argv[1] && resolve(process.argv[1]) === new URL(import.meta.url).pathname) {
  const operation = process.argv.includes('--restore') ? restoreBaseline() : runBaseline()
  operation.then((result) => {
    const report = Array.isArray(result?.results) ? result : JSON.parse(readFileSync(resolve(repoRoot, OUTPUT), 'utf8'))
    process.stdout.write(`${JSON.stringify(Array.isArray(result?.results) ? { output: OUTPUT, results: report.results.map((item) => ({ enabledPlugins: item.enabledPlugins, startupMs: item.startupMs, rssMB: item.processes.rssMB, readyCount: item.readyCount, processes: item.processes.counts })) } : { output: OUTPUT, restore: result }, null, 2)}\n`)
  }).catch((error) => {
    process.stderr.write(`${error.stack ?? error}\n`)
    process.exit(1)
  })
}
