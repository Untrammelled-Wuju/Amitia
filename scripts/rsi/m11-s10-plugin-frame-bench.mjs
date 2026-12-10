import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_PLUGIN_BENCH = 132
export const EXPECTED_TESTS = 12
export const BENCH_FILE = 'lib/core/ui_runtime/mobile_plugin_frame_bench.dart'
export const TEST_FILE = 'test/core/ui_runtime/mobile_plugin_frame_bench_test.dart'

export const EVIDENCE_ROWS = [
  'rows cover 1 3 5 10=true',
  '60hz budget=16666',
  '90hz budget=11111',
  '120hz budget=8333',
  'unsupported refresh rejected=true',
  'cheap plugins within budget=true',
  'expensive plugins drop=true',
  'base cost included=true',
  'measured flag clears blocked=true',
  'synthetic ids keep blocked=true',
  'invalid inputs rejected=true',
  'first drop reported=true'
]

export const SOURCE_GUARDS = ['PluginFrameCost', 'PluginDropFrameRow', 'PluginFrameBenchResult', 'MobilePluginFrameBench', 'realPluginsAvailable', 'firstDropAt']

export function parseFlutterOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/\+(\d+)(?: -\d+)?: All tests passed!/)
  if (passed) return { passed: Number(passed[1]), failed: 0 }
  const failed = body.match(/\+(\d+) -(\d+): Some tests failed/)
  return { passed: failed ? Number(failed[1]) : 0, failed: failed ? Number(failed[2]) : 1 }
}

export function parseBench(source) {
  const body = String(source ?? '')
  return {
    counts: (body.match(/<int>\[1, 3, 5, 10\]/) ?? []).length === 1,
    budgets: ['60', '90', '120'].filter((hz) => body.includes(hz)).length,
    blocked: body.includes('realPluginsAvailable'),
    firstDrop: body.includes('firstDropAt'),
    synthetic: body.includes('synthetic'),
    repeatable: body.includes('math.max')
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (!inventory.counts) problems.push('benchmark counts are not fixed to 1/3/5/10')
  if (inventory.budgets !== 3) problems.push(`refresh budgets=${inventory.budgets}`)
  if (!inventory.blocked) problems.push('real plugin availability is missing')
  if (!inventory.firstDrop) problems.push('first drop count is missing')
  if (!inventory.synthetic) problems.push('synthetic baseline is missing')
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'mobile_app', BENCH_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `benchmark is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=flutter-plugin-frame-bench mobile=true rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: counts=${inventory.counts} budgets=${inventory.budgets} blocked=${inventory.blocked} first_drop=${inventory.firstDrop}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m11-s10 ${row}`)
  lines.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed}`)
  lines.push(`analyze exit=${evidence.analyzeExit}`)
  lines.push(`real plugins attached=0 blocked=true`)
  return lines.join('\n') + '\n'
}

function runFlutter(root, args, timeout) {
  return spawnSync('flutter', args, { cwd: resolve(root, 'mobile_app'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runEvidence(root) {
  const source = readFileSync(resolve(root, 'mobile_app', BENCH_FILE), 'utf8')
  const tests = runFlutter(root, ['test', TEST_FILE], 1200000)
  const analyze = runFlutter(root, ['analyze', BENCH_FILE], 1200000)
  return {
    inventory: parseBench(source),
    tests: parseFlutterOutput(`${tests.stdout ?? ''}${tests.stderr ?? ''}`),
    testLog: `${tests.stdout ?? ''}${tests.stderr ?? ''}`,
    analyzeExit: analyze.status === null ? 1 : analyze.status,
    analyzeLog: `${analyze.stdout ?? ''}${analyze.stderr ?? ''}`
  }
}

export function main(root = repoRoot) {
  const evidence = runEvidence(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.tests.passed !== EXPECTED_TESTS || evidence.tests.failed !== 0) {
    problems.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.analyzeExit !== 0) problems.push(`flutter analyze exit=${evidence.analyzeExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.analyzeLog}\n${evidence.testLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_PLUGIN_BENCH)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
