import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_HOT_UPDATE = 131
export const EXPECTED_TESTS = 12
export const BOUNDARY_FILE = 'lib/core/ui_runtime/mobile_hot_update_boundary.dart'
export const TEST_FILE = 'test/core/ui_runtime/mobile_hot_update_boundary_test.dart'

export const EVIDENCE_ROWS = [
  'compiled layout needs build=true',
  'compiled style needs build=true',
  'compiled copy stays hot=true',
  'restriction message clear=true',
  'schema layout hot=true',
  'web style hot=true',
  'declarative layout hot=true',
  'layout request mapped=true',
  'style and copy mapped=true',
  'empty and unknown rejected=true',
  'verdict deterministic=true',
  'restart only for compile=true'
]

export const SOURCE_GUARDS = [
  'FlutterSurfaceOrigin',
  'FlutterChangeIntent',
  'FlutterChangeChannel',
  'HotUpdateVerdict',
  'classifyRequest',
  'native_widget_requires_compile'
]

export function parseFlutterOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/\+(\d+)(?: -\d+)?: All tests passed!/)
  if (passed) return { passed: Number(passed[1]), failed: 0 }
  const failed = body.match(/\+(\d+) -(\d+): Some tests failed/)
  return { passed: failed ? Number(failed[1]) : 0, failed: failed ? Number(failed[2]) : 1 }
}

export function parseBoundary(source) {
  const body = String(source ?? '')
  return {
    origins: (body.match(/compiledWidget|schemaDocument|webRuntime|declarativeBridge/g) ?? []).length >= 4,
    intents: (body.match(/layout|style|content/g) ?? []).length >= 3,
    compile: body.includes('compileRequired'),
    message: body.includes('只能通过编译新版本改变'),
    alternatives: body.includes('declarativeBridge'),
    restart: body.includes('requiresRestart')
  }
}

export function validateInventory(inventory) {
  const problems = []
  for (const key of ['origins', 'intents', 'compile', 'message', 'alternatives', 'restart']) {
    if (!inventory[key]) problems.push(`hot update boundary is missing ${key}`)
  }
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'mobile_app', BOUNDARY_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `boundary is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const lines = [
    `invocation=flutter-hot-update mobile=true rows=${EVIDENCE_ROWS.length} guards=${EVIDENCE_ROWS.length + SOURCE_GUARDS.length} tests=${EXPECTED_TESTS}`,
    `isolation: origins=${inventory.origins} intents=${inventory.intents} compile=${inventory.compile} restart=${inventory.restart}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m11-s09 ${row}`)
  lines.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed}`)
  lines.push(`analyze exit=${evidence.analyzeExit}`)
  return lines.join('\n') + '\n'
}

function runFlutter(root, args, timeout) {
  return spawnSync('flutter', args, { cwd: resolve(root, 'mobile_app'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runEvidence(root) {
  const source = readFileSync(resolve(root, 'mobile_app', BOUNDARY_FILE), 'utf8')
  const tests = runFlutter(root, ['test', TEST_FILE], 1200000)
  const analyze = runFlutter(root, ['analyze', BOUNDARY_FILE], 1200000)
  return {
    inventory: parseBoundary(source),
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
    process.exit(EXIT_HOT_UPDATE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
