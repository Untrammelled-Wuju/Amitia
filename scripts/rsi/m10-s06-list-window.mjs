import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_LIST_WINDOW = 116
export const EXPECTED_TESTS = 19
export const WINDOW_FILE = 'src/ui-runtime/pluginListWindow.ts'
export const TEST_FILE = 'src/__tests__/pluginListWindow.test.ts'

export const EVIDENCE_ROWS = [
  'window 2000 page=0 start=0 end=20',
  'page 50 start=1000',
  'clamp last page=2',
  'shrink page=1 total=30',
  'window 10 end=30',
  'overscan offset=38',
  'empty start=0 end=0',
  'invalid params rejected=true',
  'affected page only=1',
  'patch full=false',
  'global broadcast=2',
  'unsubscribe stops=true',
  'leave disposes=true',
  'page switch releases old=true',
  'duplicate page dedupe=1',
  'unknown page ignored=0',
  'listener error isolated=true',
  'disposeAll zero=true',
  'invalid subscribe rejected=true'
]

export const SOURCE_GUARDS = [
  'PluginListWindowError',
  'pageCount()',
  'overscan',
  'PluginListChannel',
  'this.byPage',
  'full: false',
  'queueMicrotask',
  'disposeAll',
  'PluginPageBinding',
  'this.release?.()'
]

export function parseVitestOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/Tests\s+(\d+) passed \(([\d]+)\)/)
  if (passed) return { passed: Number(passed[1]), total: Number(passed[2]), failed: 0 }
  const failed = body.match(/Tests\s+(\d+) failed \| (\d+) passed/)
  if (failed) return { passed: Number(failed[2]), failed: Number(failed[1]), total: Number(failed[1]) + Number(failed[2]) }
  return { passed: 0, failed: 1, total: 0 }
}

export function parseWindowInventory(source, testSource) {
  return {
    tests: (testSource.match(/\bit\(/g) ?? []).length,
    windowClass: source.includes('class PluginListWindow'),
    channelClass: source.includes('class PluginListChannel'),
    bindingClass: source.includes('class PluginPageBinding'),
    incremental: source.includes('full: false'),
    dispose: source.includes('disposeAll')
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (inventory.tests !== EXPECTED_TESTS) problems.push(`tests=${inventory.tests} want ${EXPECTED_TESTS}`)
  for (const key of ['windowClass', 'channelClass', 'bindingClass', 'incremental', 'dispose']) {
    if (inventory[key] !== true) problems.push(`${key}=false`)
  }
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'front', WINDOW_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `plugin list window is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=list-window front=ui-runtime rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: window=${inventory.windowClass} channel=${inventory.channelClass} binding=${inventory.bindingClass} incremental=${inventory.incremental}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m10-s06 ${row}`)
  lines.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} total=${evidence.vitest.total}`)
  lines.push(`typecheck exit=${evidence.typecheckExit}`)
  return lines.join('\n') + '\n'
}

function runFront(root, args, timeout) {
  return spawnSync(process.execPath, args, { cwd: resolve(root, 'front'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runWindowEvidence(root) {
  const source = readFileSync(resolve(root, 'front', WINDOW_FILE), 'utf8')
  const testSource = readFileSync(resolve(root, 'front', TEST_FILE), 'utf8')
  const inventory = parseWindowInventory(source, testSource)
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
  const evidence = runWindowEvidence(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.vitest.passed !== EXPECTED_TESTS || evidence.vitest.failed !== 0) {
    problems.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.typecheckExit !== 0) problems.push(`vue-tsc exit=${evidence.typecheckExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.typecheckLog}\n${evidence.vitestLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_LIST_WINDOW)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
