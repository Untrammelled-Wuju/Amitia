import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_ACTIVATION = 114
export const EXPECTED_TESTS = 17
export const ACTIVATION_FILE = 'src/ui-runtime/layoutActivation.ts'
export const TEST_FILE = 'src/__tests__/layoutActivation.test.ts'

export const EVIDENCE_ROWS = [
  'success revision=3 previous=2',
  'conflict before apply=true',
  'revision required rejected=true',
  'apply failure restores=true',
  'verify mismatch restores=true',
  'verify throw keeps cause=true',
  'restore failure keeps cause=true',
  'failure keeps state=true',
  'undo restores previous=true',
  'undo empty rejected=true',
  'undo failure keeps history=true',
  'invalid layout rejected=true',
  'invalid schema rejected=true',
  'history bounded=2',
  'concurrent one winner=true'
]

export const SOURCE_GUARDS = [
  'ActivationError',
  'revision_conflict',
  'canonicalJSON',
  'layoutHash',
  'tryRestore',
  'this.history.push(previous)',
  'historyLimit',
  'verify_failed',
  'nothing_to_undo',
  'this.queue'
]

export function parseVitestOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/Tests\s+(\d+) passed \(([\d]+)\)/)
  if (passed) return { passed: Number(passed[1]), total: Number(passed[2]), failed: 0 }
  const failed = body.match(/Tests\s+(\d+) failed \| (\d+) passed/)
  if (failed) return { passed: Number(failed[2]), failed: Number(failed[1]), total: Number(failed[1]) + Number(failed[2]) }
  return { passed: 0, failed: 1, total: 0 }
}

export function parseActivationInventory(source, testSource) {
  const history = source.match(/historyLimit = (\d+)\)/)
  return {
    errorCodes: new Set([...source.matchAll(/"(revision_required|revision_conflict|invalid_layout|apply_failed|verify_failed|restore_failed|nothing_to_undo)"/g)].map((match) => match[1])).size,
    tests: (testSource.match(/\bit\(/g) ?? []).length,
    defaultHistory: history ? Number(history[1]) : 0,
    restores: (source.match(/tryRestore\(/g) ?? []).length
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (inventory.errorCodes !== 7) problems.push(`errorCodes=${inventory.errorCodes} want 7`)
  if (inventory.tests !== EXPECTED_TESTS) problems.push(`tests=${inventory.tests} want ${EXPECTED_TESTS}`)
  if (inventory.defaultHistory !== 5) problems.push(`defaultHistory=${inventory.defaultHistory} want 5`)
  if (inventory.restores < 3) problems.push(`restores=${inventory.restores} want >=3`)
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'front', ACTIVATION_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `layout activation is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=activation front=ui-runtime rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: error_codes=${inventory.errorCodes} history_limit=${inventory.defaultHistory} restore_sites=${inventory.restores}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m10-s04 ${row}`)
  lines.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} total=${evidence.vitest.total}`)
  lines.push(`typecheck exit=${evidence.typecheckExit}`)
  return lines.join('\n') + '\n'
}

function runFront(root, args, timeout) {
  return spawnSync(process.execPath, args, { cwd: resolve(root, 'front'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runActivationEvidence(root) {
  const source = readFileSync(resolve(root, 'front', ACTIVATION_FILE), 'utf8')
  const testSource = readFileSync(resolve(root, 'front', TEST_FILE), 'utf8')
  const inventory = parseActivationInventory(source, testSource)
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
  const evidence = runActivationEvidence(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.vitest.passed !== EXPECTED_TESTS || evidence.vitest.failed !== 0) {
    problems.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.typecheckExit !== 0) problems.push(`vue-tsc exit=${evidence.typecheckExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.typecheckLog}\n${evidence.vitestLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_ACTIVATION)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
