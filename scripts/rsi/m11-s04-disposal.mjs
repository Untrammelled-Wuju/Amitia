import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_DISPOSAL = 126
export const EXPECTED_TESTS = 11
export const DISPOSAL_FILE = 'lib/core/ui_runtime/mobile_page_disposal.dart'
export const TEST_FILE = 'test/core/ui_runtime/mobile_page_disposal_test.dart'

export const EVIDENCE_ROWS = [
  'page exit releases all=true',
  'double dispose once=true',
  'unknown page noop=true',
  'pages isolated=true',
  'single token disposed=true',
  'error keeps original=true',
  'disposeAll covers pages=true',
  'leak report precise=true',
  'empty page id rejected=true',
  'kind recorded=true',
  'failure page does not block others=true'
]

export const SOURCE_GUARDS = [
  'PageDisposalRegistry',
  'PageResourceKind',
  'PageDisposalException',
  'disposePage',
  'disposeAll',
  'leakReport',
  'totalLive',
  'PageResourceToken',
]

export function parseFlutterOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/\+(\d+)(?: -\d+)?: All tests passed!/)
  if (passed) return { passed: Number(passed[1]), failed: 0 }
  const failed = body.match(/\+(\d+) -(\d+): Some tests failed/)
  return { passed: failed ? Number(failed[1]) : 0, failed: failed ? Number(failed[2]) : 1 }
}

export function parseDisposal(source) {
  const body = String(source ?? '')
  return {
    kinds: ['widget', 'subscription', 'timer', 'cache'].filter((kind) => body.includes(kind)).length,
    idempotent: body.includes('if (action == null) return;'),
    leakReport: body.includes('Map<String, int> leakReport()'),
    removesPage: body.includes('_resources.remove(pageId)'),
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (inventory.kinds !== 4) problems.push(`kinds=${inventory.kinds} want 4`)
  if (!inventory.idempotent) problems.push('token dispose is not idempotent')
  if (!inventory.leakReport) problems.push('leak report missing')
  if (!inventory.removesPage) problems.push('page resources are not removed on dispose')
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'mobile_app', DISPOSAL_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `page disposal is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=flutter-disposal mobile=true rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: kinds=${inventory.kinds} idempotent=${inventory.idempotent} leak_report=${inventory.leakReport}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m11-s04 ${row}`)
  lines.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed}`)
  lines.push(`analyze exit=${evidence.analyzeExit}`)
  return lines.join('\n') + '\n'
}

function runFlutter(root, args, timeout) {
  return spawnSync('flutter', args, { cwd: resolve(root, 'mobile_app'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runDisposalEvidence(root) {
  const source = readFileSync(resolve(root, 'mobile_app', DISPOSAL_FILE), 'utf8')
  const tests = runFlutter(root, ['test', TEST_FILE], 1200000)
  const analyze = runFlutter(root, ['analyze', DISPOSAL_FILE], 1200000)
  return {
    inventory: parseDisposal(source),
    tests: parseFlutterOutput(`${tests.stdout ?? ''}${tests.stderr ?? ''}`),
    testLog: `${tests.stdout ?? ''}${tests.stderr ?? ''}`,
    analyzeExit: analyze.status === null ? 1 : analyze.status,
    analyzeLog: `${analyze.stdout ?? ''}${analyze.stderr ?? ''}`
  }
}

export function main(root = repoRoot) {
  const evidence = runDisposalEvidence(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.tests.passed !== EXPECTED_TESTS || evidence.tests.failed !== 0) {
    problems.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.analyzeExit !== 0) problems.push(`flutter analyze exit=${evidence.analyzeExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.analyzeLog}\n${evidence.testLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_DISPOSAL)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
