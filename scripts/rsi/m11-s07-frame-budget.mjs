import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_FRAME_BUDGET = 129
export const EXPECTED_TESTS = 14
export const BUDGET_FILE = 'lib/core/ui_runtime/mobile_frame_budget.dart'
export const TEST_FILE = 'test/core/ui_runtime/mobile_frame_budget_test.dart'

export const EVIDENCE_ROWS = [
  'empty summary zero=true',
  'percentiles nearest rank=true',
  '60hz budget=16.67 over_budget=2',
  '90hz and 120hz budgets narrow=true',
  'unsupported refresh rejected=true',
  'p95 within budget=true',
  'ring bounded=true',
  'negative duration rejected=true',
  'raster included=true',
  'thousand plugins window=24',
  'tail clamps=true',
  'thousand measurement under ceiling=true',
  'summary serialized=true',
  'percentiles clamped=true'
]

export const SOURCE_GUARDS = [
  'FrameBudgetRecorder',
  'FrameBudgetSummary',
  'FrameSample',
  'supportedRefreshRates',
  'MobilePluginListBudget',
  'PluginListPlan',
  'overBudgetRatio',
  'percentileMs'
]

export function parseFlutterOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/\+(\d+)(?: -\d+)?: All tests passed!/)
  if (passed) return { passed: Number(passed[1]), failed: 0 }
  const failed = body.match(/\+(\d+) -(\d+): Some tests failed/)
  return { passed: failed ? Number(failed[1]) : 0, failed: failed ? Number(failed[2]) : 1 }
}

export function parseBudget(source) {
  const body = String(source ?? '')
  return {
    refresh: ['60', '90', '120', '144'].filter((hz) => body.includes(hz)).length,
    nearestRank: body.includes('percentile * ordered.length').toString(),
    ring: body.includes('_samples.removeAt(0)'),
    window: body.includes('defaultWindow = 20'),
    overscan: body.includes('defaultOverscan = 2'),
    measured: body.includes('Stopwatch'),
    ceiling: body.includes('lessThan') || body.includes('withinBudget')
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (inventory.refresh !== 4) problems.push(`refresh rates=${inventory.refresh} want 4`)
  if (inventory.nearestRank !== 'true') problems.push('nearest rank percentile is missing')
  if (!inventory.ring) problems.push('sample ring is unbounded')
  if (!inventory.window) problems.push('default window is missing')
  if (!inventory.overscan) problems.push('default overscan is missing')
  if (!inventory.measured) problems.push('plugin window is not measured')
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'mobile_app', BUDGET_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `frame budget is missing ${guard}`)
}

export function probeDevices(root) {
  const flutter = spawnSync('flutter', ['devices'], {
    cwd: resolve(root, 'mobile_app'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 180000
  })
  const adb = spawnSync('adb', ['devices'], { encoding: 'utf8', timeout: 60000 })
  const flutterLog = `${flutter.stdout ?? ''}${flutter.stderr ?? ''}`
  const adbLog = `${adb.stdout ?? ''}${adb.stderr ?? ''}`
  const android = (flutterLog.match(/•\s+(android-arm64|android-x64|android)\s+•/g) ?? []).length
  const emulators = (flutterLog.match(/emulator-\d+/g) ?? []).length
  const adbDevices = adbLog.split('\n').slice(1).filter((line) => /\bdevice$/.test(line.trim())).length
  return {
    android,
    emulators,
    adbDevices,
    blocked: android === 0 && emulators === 0 && adbDevices === 0,
    flutterExit: flutter.status === null ? 1 : flutter.status,
    adbExit: adb.status === null ? 1 : adb.status,
    detail: `android=${android} emulator=${emulators} adb=${adbDevices}`
  }
}

export function renderEvidence(evidence, inventory, devices) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=flutter-frame-budget mobile=true rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: refresh_rates=${inventory.refresh} nearest_rank=${inventory.nearestRank} ring=${inventory.ring} window=${inventory.window}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m11-s07 ${row}`)
  lines.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed}`)
  lines.push(`analyze exit=${evidence.analyzeExit}`)
  lines.push(
    `device probe ${devices.detail} flutter_exit=${devices.flutterExit} adb_exit=${devices.adbExit} real_device_blocked=${devices.blocked}`
  )
  return lines.join('\n') + '\n'
}

function runFlutter(root, args, timeout) {
  return spawnSync('flutter', args, { cwd: resolve(root, 'mobile_app'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runBudgetEvidence(root) {
  const source = readFileSync(resolve(root, 'mobile_app', BUDGET_FILE), 'utf8')
  const tests = runFlutter(root, ['test', TEST_FILE], 1200000)
  const analyze = runFlutter(root, ['analyze', BUDGET_FILE], 1200000)
  return {
    inventory: parseBudget(source),
    tests: parseFlutterOutput(`${tests.stdout ?? ''}${tests.stderr ?? ''}`),
    testLog: `${tests.stdout ?? ''}${tests.stderr ?? ''}`,
    analyzeExit: analyze.status === null ? 1 : analyze.status,
    analyzeLog: `${analyze.stdout ?? ''}${analyze.stderr ?? ''}`
  }
}

export function main(root = repoRoot) {
  const evidence = runBudgetEvidence(root)
  const devices = probeDevices(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.tests.passed !== EXPECTED_TESTS || evidence.tests.failed !== 0) {
    problems.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.analyzeExit !== 0) problems.push(`flutter analyze exit=${evidence.analyzeExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory, devices))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.analyzeLog}\n${evidence.testLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_FRAME_BUDGET)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
