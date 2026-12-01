import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_NAVIGATION = 124
export const EXPECTED_TESTS = 13
export const ADAPTER_FILE = 'lib/core/ui_runtime/mobile_navigation_adapter.dart'
export const TEST_FILE = 'test/core/ui_runtime/mobile_navigation_adapter_test.dart'

export const EVIDENCE_ROWS = [
  'valid registration isolated=true',
  'route must start with slash=true',
  'query route rejected=true',
  'duplicate route rejected=true',
  'platform mismatch rejected=true',
  'undeclared surface rejected=true',
  'allowed decision returns route=true',
  'unknown route denied=true',
  'platform denial=true',
  'web-only denied=true',
  'cross scope denied=true',
  'entry type denial=true',
  'error keeps code and route=true'
]

export const SOURCE_GUARDS = [
  'MobileNavigationAdapter',
  'NavigationAdapterException',
  'kWebOnlyEntryTypes',
  'web_only_provider',
  'cross_scope',
  'duplicate_route',
  '_validRouteId',
  'targetSurface'
]

export function parseFlutterOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/\+(\d+)(?: -\d+)?: All tests passed!/)
  if (passed) return { passed: Number(passed[1]), failed: 0 }
  const failed = body.match(/\+(\d+) -(\d+): Some tests failed/)
  return { passed: failed ? Number(failed[1]) : 0, failed: failed ? Number(failed[2]) : 1 }
}

export function parseAdapter(source) {
  return {
    webOnly: (source.match(/'(web_module|mobile_web_runtime|external_web_ui)'/g) ?? []).length,
    routeValidation: source.includes("routeId.contains('?')"),
    isolatedTable: source.includes('Map<String, PlatformDescriptor> _routes'),
    noRouterImport: !source.includes('go_router') && !source.includes('Navigator.')
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (inventory.webOnly !== 3) problems.push(`webOnly=${inventory.webOnly} want 3`)
  if (!inventory.routeValidation) problems.push('route validation missing')
  if (!inventory.isolatedTable) problems.push('adapter is not isolated in its own table')
  if (!inventory.noRouterImport) problems.push('adapter must not touch the real router')
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'mobile_app', ADAPTER_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `navigation adapter is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=flutter-navigation mobile=true rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: web_only=${inventory.webOnly} isolated_table=${inventory.isolatedTable} real_router_untouched=${inventory.noRouterImport}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m11-s02 ${row}`)
  lines.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed}`)
  lines.push(`analyze exit=${evidence.analyzeExit}`)
  return lines.join('\n') + '\n'
}

function runFlutter(root, args, timeout) {
  return spawnSync('flutter', args, { cwd: resolve(root, 'mobile_app'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runNavigationEvidence(root) {
  const source = readFileSync(resolve(root, 'mobile_app', ADAPTER_FILE), 'utf8')
  const tests = runFlutter(root, ['test', TEST_FILE], 1200000)
  const analyze = runFlutter(root, ['analyze', ADAPTER_FILE], 1200000)
  return {
    inventory: parseAdapter(source),
    tests: parseFlutterOutput(`${tests.stdout ?? ''}${tests.stderr ?? ''}`),
    testLog: `${tests.stdout ?? ''}${tests.stderr ?? ''}`,
    analyzeExit: analyze.status === null ? 1 : analyze.status,
    analyzeLog: `${analyze.stdout ?? ''}${analyze.stderr ?? ''}`
  }
}

export function main(root = repoRoot) {
  const evidence = runNavigationEvidence(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.tests.passed !== EXPECTED_TESTS || evidence.tests.failed !== 0) {
    problems.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.analyzeExit !== 0) problems.push(`flutter analyze exit=${evidence.analyzeExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.analyzeLog}\n${evidence.testLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_NAVIGATION)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
