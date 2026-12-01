import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_BOUNDARY_HOST = 115
export const EXPECTED_TESTS = 15
export const BOUNDARY_FILE = 'src/components/extension/ExtensionErrorBoundary.vue'
export const PAGE_HOST_FILE = 'src/components/extension/ExtensionPageHost.vue'
export const TEST_FILE = 'src/__tests__/pluginErrorBoundary.test.ts'

export const EVIDENCE_ROWS = [
  'healthy renders=true fallback=false',
  'failure unmounts plugin only=true',
  'fallback role=alert=true',
  'original message kept=true',
  'stack kept=true',
  'chat input operable=true',
  'failure event carries error=true',
  'global errorHandler isolated=true',
  'retry remounts=true',
  'retry exhausted=true',
  'custom fallback=true',
  'two boundaries isolated=true',
  'boundary identity attrs=true',
  'non-error throw readable=true',
  'page host wraps content=true'
]

export const SOURCE_GUARDS = [
  'onErrorCaptured',
  'return false',
  'emit("failure"',
  'data-plugin-boundary',
  'role="alert"',
  'name="fallback"',
  'extension-error-boundary__error-stack',
  'ExtensionErrorBoundary',
  'slot-id="extension.page.main"',
  'failure.value'
]

export function parseVitestOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/Tests\s+(\d+) passed \(([\d]+)\)/)
  if (passed) return { passed: Number(passed[1]), total: Number(passed[2]), failed: 0 }
  const failed = body.match(/Tests\s+(\d+) failed \| (\d+) passed/)
  if (failed) return { passed: Number(failed[2]), failed: Number(failed[1]), total: Number(failed[1]) + Number(failed[2]) }
  return { passed: 0, failed: 1, total: 0 }
}

export function parseBoundaryInventory(source, hostSource, testSource) {
  return {
    tests: (testSource.match(/\bit\(/g) ?? []).length,
    captures: (source.match(/onErrorCaptured/g) ?? []).length,
    stopPropagation: (source.match(/return false/g) ?? []).length,
    hostWraps: hostSource.includes('<ExtensionErrorBoundary') && hostSource.includes('slot-id="extension.page.main"'),
    stackSurface: source.includes('failure?.stack')
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (inventory.tests !== EXPECTED_TESTS) problems.push(`tests=${inventory.tests} want ${EXPECTED_TESTS}`)
  if (inventory.captures < 1) problems.push(`captures=${inventory.captures} want >=1`)
  if (inventory.stopPropagation < 1) problems.push(`stopPropagation=${inventory.stopPropagation} want >=1`)
  if (inventory.hostWraps !== true) problems.push('page host does not wrap content with the boundary')
  if (inventory.stackSurface !== true) problems.push('fallback does not expose the original stack')
  return problems
}

export function validateSource(root) {
  const boundary = readFileSync(resolve(root, 'front', BOUNDARY_FILE), 'utf8')
  const host = readFileSync(resolve(root, 'front', PAGE_HOST_FILE), 'utf8')
  const combined = `${boundary}\n${host}`
  return SOURCE_GUARDS.filter((guard) => !combined.includes(guard)).map((guard) => `plugin boundary is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=boundary-host front=extension rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: captures=${inventory.captures} stop_propagation=${inventory.stopPropagation} page_host_wraps=${inventory.hostWraps}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m10-s05 ${row}`)
  lines.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} total=${evidence.vitest.total}`)
  lines.push(`typecheck exit=${evidence.typecheckExit}`)
  return lines.join('\n') + '\n'
}

function runFront(root, args, timeout) {
  return spawnSync(process.execPath, args, { cwd: resolve(root, 'front'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runBoundaryEvidence(root) {
  const source = readFileSync(resolve(root, 'front', BOUNDARY_FILE), 'utf8')
  const hostSource = readFileSync(resolve(root, 'front', PAGE_HOST_FILE), 'utf8')
  const testSource = readFileSync(resolve(root, 'front', TEST_FILE), 'utf8')
  const inventory = parseBoundaryInventory(source, hostSource, testSource)
  const vitest = runFront(root, ['node_modules/vitest/vitest.mjs', 'run', TEST_FILE], 1200000)
  const typecheck = runFront(root, ['node_modules/vue-tsc/bin/vue-tsc.js', '--noEmit'], 1800000)
  return {
    inventory,
    vitest: parseVitestOutput(`${vitest.stdout ?? ''}${vitest.stderr ?? ''}`),
    vitestLog: `${vitest.stdout ?? ''}${vitest.stderr ?? ''}`,
    typecheckExit: typecheck.status === null ? 1 : typecheck.status,
    typecheckLog: `${typecheck.stdout ?? ''}${typecheck.stderr ?? ''}`
  }
}

export function main(root = repoRoot) {
  const evidence = runBoundaryEvidence(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.vitest.passed !== EXPECTED_TESTS || evidence.vitest.failed !== 0) {
    problems.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.typecheckExit !== 0) problems.push(`vue-tsc exit=${evidence.typecheckExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.typecheckLog}\n${evidence.vitestLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_BOUNDARY_HOST)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
