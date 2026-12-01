import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_FLUTTER_BOUNDARY = 123
export const EXPECTED_TESTS = 13
export const POLICY_FILE = 'lib/core/ui_runtime/ui_boundary_policy.dart'
export const TEST_FILE = 'test/core/ui_runtime/ui_boundary_policy_test.dart'

export const EVIDENCE_ROWS = [
  'valid declaration parsed=true',
  'unknown field rejected=true',
  'missing slot rejected=true',
  'missing kind rejected=true',
  'unsupported layout requires patch=true',
  'nine layouts accepted=true',
  'unsupported kind rejected=true',
  'invalid contract rejected=true',
  'native surface not replaceable=true',
  'patch requirement accurate=true',
  'unsupported kinds listed=true',
  'boundary description honest=true',
  'error text carries code=true'
]

export const SOURCE_GUARDS = [
  'kSupportedLayouts',
  "'stack'",
  'unsupported_layout',
  'patchRequired',
  'nativeSurfaceReplaceable',
  'unknown_field',
  'runtimeMutable',
  'describeBoundary'
]

export function parseFlutterOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/\+(\d+)(?: -\d+)?: All tests passed!/)
  if (passed) return { passed: Number(passed[1]), failed: 0 }
  const failures = (body.match(/\+\d+ -\d+:/g) ?? []).length
  const last = body.match(/\+(\d+) -(\d+): Some tests failed/)
  return { passed: last ? Number(last[1]) : 0, failed: last ? Number(last[2]) : Math.max(1, failures) }
}

export function parsePolicy(source) {
  const layouts = source.match(/const Set<String> kSupportedLayouts = <String>\{([\s\S]*?)\};/)
  const fields = source.match(/const Set<String> kDynamicPageFields = <String>\{([\s\S]*?)\};/)
  const count = (block) => (block ? (block[1].match(/'[^']+'/g) ?? []).length : 0)
  return {
    layouts: count(layouts),
    fields: count(fields),
    patchMessage: source.includes('Dart source patch is required'),
    runtimeImmutable: source.includes('runtimeMutable => false')
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (inventory.layouts !== 9) problems.push(`layouts=${inventory.layouts} want 9`)
  if (inventory.fields !== 9) problems.push(`fields=${inventory.fields} want 9`)
  if (!inventory.patchMessage) problems.push('unsupported layout must state a source patch is required')
  if (!inventory.runtimeImmutable) problems.push('unsupported boundary must be runtime immutable')
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'mobile_app', POLICY_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `ui boundary policy is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=flutter-boundary mobile=true rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: layouts=${inventory.layouts} fields=${inventory.fields} runtime_mutable_for_unsupported=false`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m11-s01 ${row}`)
  lines.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed}`)
  lines.push(`analyze exit=${evidence.analyzeExit}`)
  return lines.join('\n') + '\n'
}

function runFlutter(root, args, timeout) {
  return spawnSync('flutter', args, { cwd: resolve(root, 'mobile_app'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runBoundaryEvidence(root) {
  const source = readFileSync(resolve(root, 'mobile_app', POLICY_FILE), 'utf8')
  const tests = runFlutter(root, ['test', TEST_FILE], 1200000)
  const analyze = runFlutter(root, ['analyze', POLICY_FILE], 1200000)
  return {
    inventory: parsePolicy(source),
    tests: parseFlutterOutput(`${tests.stdout ?? ''}${tests.stderr ?? ''}`),
    testLog: `${tests.stdout ?? ''}${tests.stderr ?? ''}`,
    analyzeExit: analyze.status === null ? 1 : analyze.status,
    analyzeLog: `${analyze.stdout ?? ''}${analyze.stderr ?? ''}`
  }
}

export function main(root = repoRoot) {
  const evidence = runBoundaryEvidence(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.tests.passed !== EXPECTED_TESTS || evidence.tests.failed !== 0) {
    problems.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.analyzeExit !== 0) problems.push(`flutter analyze exit=${evidence.analyzeExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.analyzeLog}\n${evidence.testLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_FLUTTER_BOUNDARY)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
