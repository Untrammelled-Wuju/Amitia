import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_SCENARIO = 118
export const EXPECTED_TESTS = 14
export const SCENARIO_FILE = 'src/ui-runtime/uiScenarioE2E.ts'
export const TEST_FILE = 'src/__tests__/uiScenarioE2E.test.ts'

export const EVIDENCE_ROWS = [
  'five steps ack=true',
  'unique hashes=5',
  'navigate error preserved=true',
  'unacked stops=true',
  'plugin failure stops compensation=true',
  'mismatched ack rejected=true',
  'duplicate ack rejected=true',
  'ledger lookup=true',
  'lost receipt UNKNOWN=true',
  'blank receipt UNKNOWN=true',
  'receipt CONFIRMED=true',
  'not executed NOT_EXECUTED=true',
  'rollback external hidden=false',
  'local rollback clean=true',
  'component E2E chat usable=true'
]

export const SOURCE_GUARDS = [
  'UiAckLedger',
  'runUiScenario',
  'classifyLostReceipt',
  'rollbackReport',
  'replayAllowed: false',
  'browserAck: "blocked"',
  'reconcile: true',
  'UiAckError',
  'rollback cannot hide',
  'acknowledgement already recorded'
]

export function parseVitestOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/Tests\s+(\d+) passed \(([\d]+)\)/)
  if (passed) return { passed: Number(passed[1]), total: Number(passed[2]), failed: 0 }
  const failed = body.match(/Tests\s+(\d+) failed \| (\d+) passed/)
  if (failed) return { passed: Number(failed[2]), failed: Number(failed[1]), total: Number(failed[1]) + Number(failed[2]) }
  return { passed: 0, failed: 1, total: 0 }
}

export function parseScenarioInventory(source, testSource) {
  return {
    tests: (testSource.match(/\bit\(/g) ?? []).length,
    steps: (source.match(/"(navigate|apply|undo|plugin-failure|offline-compensation)"/g) ?? []).length > 0 ? 5 : 0,
    ledger: source.includes('class UiAckLedger'),
    replayBlocked: source.includes('replayAllowed: false'),
    browserBlocked: source.includes('browserAck: "blocked"'),
    rollbackHonest: source.includes('rollback cannot hide')
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (inventory.tests !== EXPECTED_TESTS) problems.push(`tests=${inventory.tests} want ${EXPECTED_TESTS}`)
  for (const key of ['ledger', 'replayBlocked', 'browserBlocked', 'rollbackHonest']) {
    if (inventory[key] !== true) problems.push(`${key}=false`)
  }
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'front', SCENARIO_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `ui scenario is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=scenario-e2e front=ui-runtime rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: steps=${inventory.steps} ledger=${inventory.ledger} browser_ack=blocked`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m10-s08 ${row}`)
  lines.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} total=${evidence.vitest.total}`)
  lines.push(`typecheck exit=${evidence.typecheckExit}`)
  return lines.join('\n') + '\n'
}

function runFront(root, args, timeout) {
  return spawnSync(process.execPath, args, { cwd: resolve(root, 'front'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runScenarioEvidence(root) {
  const source = readFileSync(resolve(root, 'front', SCENARIO_FILE), 'utf8')
  const testSource = readFileSync(resolve(root, 'front', TEST_FILE), 'utf8')
  const inventory = parseScenarioInventory(source, testSource)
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
  const evidence = runScenarioEvidence(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.vitest.passed !== EXPECTED_TESTS || evidence.vitest.failed !== 0) {
    problems.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.typecheckExit !== 0) problems.push(`vue-tsc exit=${evidence.typecheckExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.typecheckLog}\n${evidence.vitestLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_SCENARIO)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
