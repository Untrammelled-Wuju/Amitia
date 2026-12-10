import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { readJson, repoRoot, writeJson, envSnapshot } from './provenance.mjs'
import { collectTree, processSnapshot, readEndpoint, waitReady } from '../perf-probe.mjs'

const ARTIFACT_DIR = resolve(repoRoot, 'artifacts/rsi/r08-05')

function percentile(sorted, fraction) {
  if (sorted.length === 0) return null
  return Number(sorted[Math.min(sorted.length - 1, Math.ceil(sorted.length * fraction) - 1)].toFixed(3))
}

async function latencySamples(baseUrl, token, path, count = 10) {
  const headers = { Accept: 'application/json', Origin: 'http://127.0.0.1:5178' }
  if (token) headers['X-Amitia-Local-Token'] = token
  const samples = []
  let lastStatus = null
  for (let index = 0; index < count; index += 1) {
    const started = performance.now()
    try {
      const response = await fetch(`${baseUrl}${path}`, { headers, signal: AbortSignal.timeout(5000) })
      await response.text()
      lastStatus = response.status
      if (response.ok) samples.push(performance.now() - started)
    } catch {
      lastStatus = 0
    }
  }
  samples.sort((left, right) => left - right)
  return {
    path,
    samples: samples.length,
    lastStatus,
    p50: percentile(samples, 0.5),
    p95: percentile(samples, 0.95),
    max: samples.length ? Number(samples[samples.length - 1].toFixed(3)) : null
  }
}

function treeSnapshot(rootPids) {
  const rows = processSnapshot()
  const tree = collectTree(rows, rootPids.filter((pid) => rows.some((row) => row.pid === pid)))
  return {
    processes: tree.length,
    rssMb: Number((tree.reduce((sum, row) => sum + row.rssKb, 0) / 1024).toFixed(1)),
    cpuPercent: Number(tree.reduce((sum, row) => sum + row.cpuPercent, 0).toFixed(2)),
    pids: tree.map((row) => row.pid)
  }
}

export async function buildBackendReport({ probe = true } = {}) {
  const environment = envSnapshot()
  const endpointPath = resolve(repoRoot, 'AmitiaData/run/endpoint.json')
  const endpointExists = existsSync(endpointPath)
  const endpoint = endpointExists ? readEndpoint(resolve(repoRoot, 'AmitiaData')) : null
  const tokenPath = resolve(repoRoot, 'AmitiaData/security/local-token')
  const token = existsSync(tokenPath) ? readFileSync(tokenPath, 'utf8').trim() : null

  let readiness = { probed: false, ready: false, reason: 'endpoint missing' }
  const samples = []
  let tree = null
  if (probe && endpoint?.port) {
    const baseUrl = `http://127.0.0.1:${endpoint.port}`
    const ready = await waitReady(baseUrl, 3000)
    readiness = { probed: true, ready: ready.ready, elapsedMs: ready.elapsedMs }
    if (ready.ready) {
      samples.push(await latencySamples(baseUrl, token, '/api/health'))
      samples.push(await latencySamples(baseUrl, token, '/api/extensions/kernel/status', 5))
      samples.push(await latencySamples(baseUrl, token, '/api/extensions/pet/plugins?pageSize=200', 5))
      const rows = processSnapshot()
      const rootPids = rows.filter((row) => row.command.includes(repoRoot) && (row.command.includes('AmitiaCore') || row.command.includes('plugin-host'))).map((row) => row.pid)
      tree = treeSnapshot(rootPids)
    }
  }

  const historicalPath = resolve(repoRoot, 'artifacts/rsi/m00-s08-real-plugin-baseline.json')
  const historical = existsSync(historicalPath) ? readJson(historicalPath) : null

  return {
    schemaVersion: 1,
    card: 'R08-05',
    generatedAt: new Date().toISOString(),
    environment,
    endpoint: endpoint ? { port: endpoint.port, pid: endpoint.pid, version: endpoint.version, instanceId: endpoint.instanceId } : null,
    readiness,
    controlPlaneLatency: samples,
    processTree: tree,
    historicalFullStack: historical
      ? {
          artifact: 'artifacts/rsi/m00-s08-real-plugin-baseline.json',
          generatedAt: historical.generatedAt,
          device: historical.device,
          note: 'full-stack measurement from an earlier session; enabled counts include builtin plugins, not only third-party complex plugins',
          tiers: (historical.results ?? []).map((row) => ({
            enabledPlugins: row.enabledPlugins,
            startupMs: row.startupMs,
            rssMB: row.processes?.rssMB,
            healthP50: row.healthLatency?.p50,
            healthP95: row.healthLatency?.p95,
            kernelStatusP50: row.kernelStatusLatency?.p50,
            kernelStatusP95: row.kernelStatusLatency?.p95
          }))
        }
      : null,
    blocked: [
      {
        metric: 'chat.latency.p50p95',
        reason: readiness.ready ? 'not sampled this round' : 'full-stack not ready',
        requiredEnvironment: 'isolated data-root stack with a real chat ingress and a deterministic local provider'
      },
      {
        metric: 'realtimeTask.throughput',
        reason: 'no load generator or benchmark present in repo',
        requiredEnvironment: 'isolated stack plus a repeatable task load script'
      }
    ]
  }
}

async function main() {
  const report = await buildBackendReport()
  const target = writeJson(resolve(ARTIFACT_DIR, 'backend-perf-sample.json'), report)
  process.stdout.write(`${JSON.stringify({ output: target, readiness: report.readiness, samples: report.controlPlaneLatency.length, historicalTiers: report.historicalFullStack?.tiers?.length ?? 0 }, null, 2)}\n`)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
