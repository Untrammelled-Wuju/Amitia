import { spawn } from 'node:child_process'
import { readFileSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { artifactRoot, dataRoot, ensureDir, nodeBinary, readEndpoint, run, systemLoad, writeJson } from './lib.mjs'
import { runMetricA } from './metric-a-index-hot.mjs'
import { runMetricB } from './metric-b-nonindex-hot.mjs'
import { runMetricC } from './metric-c-memory-write.mjs'
import { runMetricD } from './metric-d-load.mjs'

const PERF_PROBE = resolve(artifactRoot, '..', '..', '..', 'scripts', 'rsi', 'perf-probe.mjs')
const CLEAN_ROOT = resolve(artifactRoot, '..', '..', '..', 'scripts', 'rsi', 'clean-root.mjs')

function parseArgs(argv) {
  const options = { keepRoot: false, skipReset: false, samples: 100, conversations: 500, messagesPerConversation: 2 }
  for (let index = 0; index < argv.length; index += 1) {
    const arg = argv[index]
    if (arg === '--keep-root') options.keepRoot = true
    else if (arg === '--skip-reset') options.skipReset = true
    else if (arg === '--samples') options.samples = Number.parseInt(argv[index + 1], 10)
    else if (arg === '--conversations') options.conversations = Number.parseInt(argv[index + 1], 10)
    else if (arg === '--messages-per-conversation') options.messagesPerConversation = Number.parseInt(argv[index + 1], 10)
  }
  return options
}

function resetDataRoot() {
  const expected = resolve(dataRoot)
  if (resolve(dataRoot) !== expected) throw new Error(`数据根路径异常：${dataRoot}`)
  rmSync(expected, { recursive: true, force: true })
  ensureDir(expected)
  return expected
}

function startMockProvider() {
  const child = spawn(nodeBinary, [resolve(dirname(fileURLToPath(import.meta.url)), 'mock-provider.mjs'), '--port', '0', '--log', resolve(artifactRoot, 'mock-provider.requests.jsonl')], {
    cwd: repoRootOrDie(),
    env: cleanEnvForChild(),
    detached: false,
    stdio: ['ignore', 'pipe', 'pipe']
  })
  return new Promise((done, fail) => {
    let buffer = ''
    const timer = setTimeout(() => fail(new Error('Mock Provider 启动超时')), 15000)
    child.stdout.on('data', (chunk) => {
      buffer += chunk.toString()
      const line = buffer.split('\n').find((item) => item.trim().startsWith('{'))
      if (!line) return
      try {
        const endpoint = JSON.parse(line)
        clearTimeout(timer)
        done({ child, port: endpoint.port })
      } catch {}
    })
    child.stderr.on('data', (chunk) => process.stderr.write(`[mock-provider] ${chunk}`))
    child.on('exit', (code) => fail(new Error(`Mock Provider 提前退出 ${code}`)))
  })
}

function repoRootOrDie() {
  return resolve(artifactRoot, '..', '..', '..')
}

function cleanEnvForChild() {
  const env = { ...process.env, GOTOOLCHAIN: 'local' }
  for (const key of Object.keys(env)) {
    if (/^GIT_CONFIG_(COUNT|KEY_\d+|VALUE_\d+)$/.test(key)) delete env[key]
  }
  return env
}

function patchEmbeddingConfig(port) {
  const path = resolve(dataRoot, 'config', 'config.yml')
  const lines = readFileSync(path, 'utf8').split('\n')
  let inside = false
  for (let index = 0; index < lines.length; index += 1) {
    if (/^embedding:\s*$/.test(lines[index])) {
      inside = true
      continue
    }
    if (inside && /^[A-Za-z_][A-Za-z0-9_]*:\s*$/.test(lines[index])) inside = false
    if (!inside) continue
    if (lines[index].startsWith('  baseUrl:')) lines[index] = `  baseUrl: "http://127.0.0.1:${port}/v1"`
    else if (lines[index].startsWith('  apiKey:')) lines[index] = '  apiKey: "test-key"'
    else if (lines[index].startsWith('  modelName:')) lines[index] = '  modelName: "mock-embedding"'
  }
  writeFileSync(path, lines.join('\n'), 'utf8')
  return path
}

function stopStack() {
  const result = run(nodeBinary, [PERF_PROBE, '--stop', '--data-root', dataRoot], { timeoutMs: 60000 })
  return { status: result.status, stdout: result.stdout, stderr: result.stderr }
}

function launchStack(label) {
  const out = resolve(artifactRoot, 'probe.json')
  const result = run(nodeBinary, [PERF_PROBE, '--data-root', dataRoot, '--label', label, '--out', out, '--sample-seconds', '4', '--no-shutdown'], { timeoutMs: 240000 })
  return { status: result.status, stdout: result.stdout, stderr: result.stderr, out }
}

async function main() {
  const options = parseArgs(process.argv.slice(2))
  ensureDir(artifactRoot)
  const startedAt = new Date().toISOString()
  const report = { schemaVersion: 1, started_at: startedAt, options, steps: [] }

  if (!options.skipReset) {
    const root = resetDataRoot()
    report.steps.push({ step: 'reset-data-root', root })
    const provision = run(nodeBinary, [CLEAN_ROOT, '--root', dataRoot], { timeoutMs: 120000 })
    report.steps.push({ step: 'provision-clean-root', status: provision.status, stdout: provision.stdout, stderr: provision.stderr })
    if (provision.status !== 0) throw new Error(`干净数据根创建失败：${provision.stderr}`)
  }

  stopStack()
  const loadBeforeAB = systemLoad()
  const metricA = runMetricA()
  const metricB = runMetricB()
  report.steps.push({ step: 'metric-a', summary: resolve(artifactRoot, 'metric-a', 'metric-a-summary.json'), pass: metricA.pass })
  report.steps.push({ step: 'metric-b', summary: resolve(artifactRoot, 'metric-b', 'metric-b-summary.json'), pass: metricB.pass })

  const mock = await startMockProvider()
  report.steps.push({ step: 'start-mock-provider', port: mock.port, pid: mock.child.pid })
  const embeddingConfig = patchEmbeddingConfig(mock.port)
  report.steps.push({ step: 'patch-embedding-config', path: embeddingConfig })
  const launch = launchStack('w6a-e01-01-runall')
  report.steps.push({ step: 'launch-isolated-stack', status: launch.status, stdout: launch.stdout, stderr: launch.stderr, endpoint: readEndpoint() })
  if (launch.status !== 0) throw new Error(`隔离栈启动失败：${launch.stderr}\n${launch.stdout}`)

  const endpoint = readEndpoint()
  const token = readFileSync(resolve(dataRoot, 'security', 'local-token'), 'utf8').trim()
  const metricC = await runMetricC({ base: endpoint.httpBaseURL, token, samples: options.samples })
  report.steps.push({ step: 'metric-c', summary: resolve(artifactRoot, 'metric-c', 'metric-c-summary.json'), pass: metricC.pass })

  const metricD = await runMetricD({
    base: endpoint.httpBaseURL,
    token,
    mockPort: mock.port,
    conversations: options.conversations,
    messagesPerConversation: options.messagesPerConversation
  })
  report.steps.push({ step: 'metric-d', summary: resolve(artifactRoot, 'metric-d', 'metric-d-summary.json'), pass: metricD.pass })

  const stopped = stopStack()
  report.steps.push({ step: 'stop-isolated-stack', ...stopped })
  mock.child.kill('SIGTERM')
  report.steps.push({ step: 'stop-mock-provider', port: mock.port })

  report.finished_at = new Date().toISOString()
  report.load_context = { before_ab: loadBeforeAB, final: systemLoad() }
  report.verdict = {
    A: metricA.pass ? 'PASS' : 'FAIL',
    B: metricB.pass ? 'PASS' : 'FAIL',
    C: metricC.pass ? 'PASS' : 'FAIL',
    D: metricD.pass ? 'PASS' : 'FAIL'
  }
  writeJson(resolve(artifactRoot, 'run-all-summary.json'), report)
  process.stdout.write(`${JSON.stringify(report, null, 2)}\n`)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main().then(() => process.exit(0)).catch((error) => {
    const cause = error?.cause?.code ? `${error.cause.code}: ${error.cause.message ?? ''}` : (error?.cause?.message ?? '')
    process.stderr.write(`E01-01 harness 运行失败：${error.message}${cause ? ` | cause: ${cause}` : ''}\n${error.stack ?? ''}\n`)
    process.exit(7)
  })
}
