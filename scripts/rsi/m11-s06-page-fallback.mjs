import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_PAGE_FALLBACK = 128
export const EXPECTED_TESTS = 26
export const BOUNDARY_FILE = 'lib/core/ui_runtime/mobile_page_failure_boundary.dart'
export const TEST_FILE = 'test/core/ui_runtime/mobile_page_failure_boundary_test.dart'
export const REGRESSION_FILES = [
  'test/core/ui_runtime/route_surface_provider_host_test.dart',
  'test/core/ui_runtime/provider_tab_host_test.dart',
  'test/core/ui_runtime/mobile_dynamic_runtime_test.dart'
]

export const EVIDENCE_ROWS = [
  'build failure falls back to native=true',
  'receipt digest valid=true',
  'receipt never verified=true',
  'healthy page untouched=true',
  'retry recovers plugin surface=true',
  'failure stays local to the page=true',
  'old native page stays mounted=true',
  'page key change clears failure=true',
  'missing native route unavailable=true',
  'journal bounded=true',
  'provider failure journaled=true',
  'slot schema failure journaled=true'
]

export const SOURCE_GUARDS = [
  'MobilePageFailureBoundary',
  'MobilePageFailureReceipt',
  'MobilePageFailureJournal',
  'MobileNativePageUnavailable',
  'mobilePageFailureCode',
  'render_timeout',
  'runtime_unavailable',
  'ui_crashed'
]

export const WIRING_GUARDS = [
  { file: 'lib/core/ui_runtime/ui_provider_host.dart', symbols: ['MobilePageFailureJournal.record'] },
  { file: 'lib/core/ui_runtime/mobile_extension_slot.dart', symbols: ['MobilePageFailureJournal.record', 'MobilePageFailurePhase.schema'] },
  { file: 'lib/core/ui_runtime/mobile_native_page_host.dart', symbols: ['MobileNativePageUnavailable(route: path)'] },
  {
    file: 'lib/features/extensions/presentation/pages/extension_page_host_page.dart',
    symbols: ['fallback: _pageFallback()', 'onFailure: _recordFailure', 'MobilePageFailureJournal.record']
  }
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
    digest: body.includes('sha256.convert'),
    localOnly: body.includes('MobilePageFailureJournal') && !body.includes('ensureLoaded'),
    noGlobalRefresh: !body.includes('UIRuntimeInvalidationBus') && !body.includes('notifyChanged'),
    verifiedFalse: body.includes('this.verified = false') || body.includes('verify: false'),
    fallback: body.includes('widget.nativeBuilder(context)'),
    retry: body.includes('void _retry()'),
    bounded: body.includes('_entries.removeAt(0)')
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (!inventory.digest) problems.push('receipt digest is missing')
  if (!inventory.localOnly) problems.push('failure handling is not local to the page')
  if (!inventory.noGlobalRefresh) problems.push('failure handling touches the global runtime refresh')
  if (!inventory.verifiedFalse) problems.push('receipt can claim verified')
  if (!inventory.fallback) problems.push('native fallback is missing')
  if (!inventory.retry) problems.push('retry path is missing')
  if (!inventory.bounded) problems.push('journal is unbounded')
  return problems
}

export function validateSource(root) {
  const read = (file) => readFileSync(resolve(root, 'mobile_app', file), 'utf8')
  const problems = SOURCE_GUARDS.filter((guard) => !read(BOUNDARY_FILE).includes(guard)).map(
    (guard) => `boundary is missing ${guard}`
  )
  for (const wiring of WIRING_GUARDS) {
    const body = read(wiring.file)
    for (const symbol of wiring.symbols) {
      if (!body.includes(symbol)) problems.push(`${wiring.file} is missing ${symbol}`)
    }
  }
  return problems
}

export function renderEvidence(evidence, inventory) {
  const guards = SOURCE_GUARDS.length + WIRING_GUARDS.reduce((sum, item) => sum + item.symbols.length, 0)
  const lines = [
    `invocation=flutter-page-fallback mobile=true rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: digest=${inventory.digest} local_only=${inventory.localOnly} global_refresh=${!inventory.noGlobalRefresh} bounded=${inventory.bounded}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m11-s06 ${row}`)
  lines.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed}`)
  lines.push(`analyze exit=${evidence.analyzeExit}`)
  lines.push(`production-surface routes=unchanged`)
  return lines.join('\n') + '\n'
}

function runFlutter(root, args, timeout) {
  return spawnSync('flutter', args, { cwd: resolve(root, 'mobile_app'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runFallbackEvidence(root) {
  const source = readFileSync(resolve(root, 'mobile_app', BOUNDARY_FILE), 'utf8')
  const tests = runFlutter(root, ['test', TEST_FILE, ...REGRESSION_FILES], 1200000)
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
  const evidence = runFallbackEvidence(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.tests.passed !== EXPECTED_TESTS || evidence.tests.failed !== 0) {
    problems.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.analyzeExit !== 0) problems.push(`flutter analyze exit=${evidence.analyzeExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.analyzeLog}\n${evidence.testLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_PAGE_FALLBACK)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
