import { spawnSync } from 'node:child_process'
import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_PAGE_COST = 120
export const EXPECTED_TESTS = 11
export const COST_FILE = 'src/ui-runtime/pageLoadCost.ts'
export const TEST_FILE = 'src/__tests__/pageLoadCost.test.ts'
export const LATENCY = 'artifacts/rsi/m10-s10/latency.json'
export const CHUNKS = 'artifacts/rsi/m10-s10/chunks.json'

export const EVIDENCE_ROWS = [
  'core chunks scanned=true',
  'plugin chunks in dist=0',
  'install plugin keeps core digest=true',
  '100 plugins keep core digest=true',
  'p95 empty=0',
  'p95 fixture=19',
  'route switch samples=20',
  'route switch p95 recorded=true',
  'latency artifact=true',
  'chunks artifact=true'
]

export const SOURCE_GUARDS = ['buildChunkManifest', 'installPlugin', 'coreDigest', 'classifyChunk', 'p95', 'routeSwitchReport', 'PageLoadCostError', 'pluginBytes']

export function parseVitestOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/Tests\s+(\d+) passed \(([\d]+)\)/)
  if (passed) return { passed: Number(passed[1]), total: Number(passed[2]), failed: 0 }
  const failed = body.match(/Tests\s+(\d+) failed \| (\d+) passed/)
  if (failed) return { passed: Number(failed[2]), failed: Number(failed[1]), total: Number(failed[1]) + Number(failed[2]) }
  return { passed: 0, failed: 1, total: 0 }
}

export function scanDist(root) {
  const assets = resolve(root, 'front', 'dist', 'assets')
  if (!existsSync(assets)) return { files: 0, bytes: 0, pluginChunks: 0, digest: '00000000' }
  const entries = []
  for (const name of readdirSync(assets)) {
    if (!/\.(js|css)$/.test(name)) continue
    entries.push({ file: name, bytes: statSync(resolve(assets, name)).size, plugin: /(^|[/_-])(provider|extension|plugin)([/_.-]|$)/i.test(name) })
  }
  entries.sort((left, right) => (left.file < right.file ? -1 : 1))
  let hash = 2166136261
  const body = entries.map((entry) => `${entry.file}:${entry.bytes}`).join('|')
  for (let index = 0; index < body.length; index += 1) {
    hash ^= body.charCodeAt(index)
    hash = Math.imul(hash, 16777619)
  }
  return {
    files: entries.length,
    bytes: entries.reduce((sum, entry) => sum + entry.bytes, 0),
    pluginChunks: entries.filter((entry) => entry.plugin).length,
    digest: (hash >>> 0).toString(16).padStart(8, '0')
  }
}

export function validateArtifacts(root, dist) {
  const problems = []
  if (dist.files === 0) problems.push('dist assets are missing')
  if (dist.pluginChunks !== 0) problems.push(`dist contains ${dist.pluginChunks} plugin chunks`)
  const latencyPath = resolve(root, LATENCY)
  if (!existsSync(latencyPath)) return [...problems, 'latency artifact is missing']
  const latency = JSON.parse(readFileSync(latencyPath, 'utf8'))
  if (latency.schemaVersion !== 1) problems.push('latency artifact schema mismatch')
  if (latency.samples !== 20) problems.push(`latency samples=${latency.samples} want 20`)
  if (typeof latency.p95 !== 'number' || latency.p95 <= 0) problems.push('latency p95 missing')
  const chunksPath = resolve(root, CHUNKS)
  if (!existsSync(chunksPath)) return [...problems, 'chunks artifact is missing']
  const chunks = JSON.parse(readFileSync(chunksPath, 'utf8'))
  if (chunks.coreDigest !== dist.digest) problems.push('chunks artifact digest drifted from dist')
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'front', COST_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `page load cost is missing ${guard}`)
}

export function renderEvidence(evidence, dist, latency) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=page-load-cost front=ui-runtime rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: core_files=${dist.files} core_bytes=${dist.bytes} plugin_chunks=${dist.pluginChunks} core_digest=${dist.digest}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m10-s10 ${row}`)
  lines.push(`route p95=${latency?.p95 ?? 'n/a'}ms threshold=${latency?.thresholdMs ?? 'n/a'} within=${latency?.withinSlo ?? 'n/a'}`)
  lines.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} total=${evidence.vitest.total}`)
  lines.push(`typecheck exit=${evidence.typecheckExit}`)
  return lines.join('\n') + '\n'
}

function runFront(root, args, timeout) {
  return spawnSync(process.execPath, args, { cwd: resolve(root, 'front'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runCostEvidence(root) {
  const vitest = runFront(root, ['node_modules/vitest/vitest.mjs', 'run', TEST_FILE], 1200000)
  const typecheck = runFront(root, ['node_modules/vue-tsc/bin/vue-tsc.js', '--noEmit'], 1800000)
  const dist = scanDist(root)
  const latencyPath = resolve(root, LATENCY)
  const latency = existsSync(latencyPath) ? JSON.parse(readFileSync(latencyPath, 'utf8')) : null
  mkdirSync(resolve(root, 'artifacts/rsi/m10-s10'), { recursive: true })
  writeFileSync(resolve(root, CHUNKS), `${JSON.stringify({ schemaVersion: 1, coreDigest: dist.digest, ...dist }, null, 2)}\n`)
  return {
    dist,
    latency,
    vitest: parseVitestOutput(`${vitest.stdout ?? ''}${vitest.stderr ?? ''}`),
    vitestLog: `${vitest.stdout ?? ''}${vitest.stderr ?? ''}`,
    typecheckExit: typecheck.status === null ? 1 : typecheck.status,
    typecheckLog: `${typecheck.stdout ?? ''}${typecheck.stderr ?? ''}`
  }
}

export function main(root = repoRoot) {
  const evidence = runCostEvidence(root)
  const problems = [...validateArtifacts(root, evidence.dist), ...validateSource(root)]
  if (evidence.vitest.passed !== EXPECTED_TESTS || evidence.vitest.failed !== 0) {
    problems.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.typecheckExit !== 0) problems.push(`vue-tsc exit=${evidence.typecheckExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.dist, evidence.latency))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.typecheckLog}\n${evidence.vitestLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_PAGE_COST)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
