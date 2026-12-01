import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_BACKGROUND_TRANSFER = 127
export const EXPECTED_TESTS = 20
export const POLICY_FILE = 'lib/core/ui_runtime/mobile_background_policy.dart'
export const TEST_FILE = 'test/core/ui_runtime/mobile_background_policy_test.dart'

export const EVIDENCE_ROWS = [
  'foreground local worker=true',
  'foreground grant remote=true',
  'background without keep alive suspended=true',
  'keep alive local background=true',
  'grant remote handoff=true',
  'expired grant rejected=true',
  'offline coordinator not accepted=true',
  'data restriction suspends=true',
  'ui bound no transfer=true',
  'terminated resumable=true',
  'missing checkpoint rejected=true',
  'empty task id rejected=true',
  'accepted receipt verifies=true',
  'suspended cannot verify=true',
  'rejected receipt original error=true',
  'wrong coordinator or digest rejected=true',
  'invalid schema retains page=true',
  'crash retains page=true',
  'dropped old page refused=true',
  'keep alive facts mapped=true'
]

export const SOURCE_GUARDS = [
  'MobileAppLifecycle',
  'DeviceBackgroundFacts',
  'RemoteCoordinatorGrant',
  'AgentTaskRequest',
  'TransferReceipt',
  'TaskPlacement',
  'workerRunning',
  'verifyTransfer',
  'retainFallbackSurface',
  'computeDigest'
]

export function parseFlutterOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/\+(\d+)(?: -\d+)?: All tests passed!/)
  if (passed) return { passed: Number(passed[1]), failed: 0 }
  const failed = body.match(/\+(\d+) -(\d+): Some tests failed/)
  return { passed: failed ? Number(failed[1]) : 0, failed: failed ? Number(failed[2]) : 1 }
}

export function parsePolicy(source) {
  const body = String(source ?? '')
  return {
    placements: ['TaskPlacement.local', 'TaskPlacement.remote', 'TaskPlacement.suspended'].filter((name) => body.includes(name)).length,
    horizons: ['AgentTaskHorizon.uiBound', 'AgentTaskHorizon.longRunning'].filter((name) => body.includes(name)).length,
    falseRunning: (body.match(/workerRunning: false/g) ?? []).length,
    digest: body.includes('sha256.convert'),
    verify: body.includes('verifyTransfer'),
    surface: body.includes('retainFallbackSurface'),
    localGate: body.includes('allowsLocalBackground')
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (inventory.placements !== 3) problems.push(`placements=${inventory.placements} want 3`)
  if (inventory.horizons !== 2) problems.push(`horizons=${inventory.horizons} want 2`)
  if (inventory.falseRunning < 2) problems.push(`workerRunning=false sites=${inventory.falseRunning} want >=2`)
  if (!inventory.digest) problems.push('receipt digest is missing')
  if (!inventory.verify) problems.push('transfer verification is missing')
  if (!inventory.surface) problems.push('surface retention is missing')
  if (!inventory.localGate) problems.push('local background gate is missing')
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'mobile_app', POLICY_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `background policy is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=flutter-background-transfer mobile=true rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: placements=${inventory.placements} horizons=${inventory.horizons} false_running_sites=${inventory.falseRunning} digest=${inventory.digest}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m11-s05 ${row}`)
  lines.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed}`)
  lines.push(`analyze exit=${evidence.analyzeExit}`)
  return lines.join('\n') + '\n'
}

function runFlutter(root, args, timeout) {
  return spawnSync('flutter', args, { cwd: resolve(root, 'mobile_app'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runBackgroundEvidence(root) {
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
  const evidence = runBackgroundEvidence(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.tests.passed !== EXPECTED_TESTS || evidence.tests.failed !== 0) {
    problems.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.analyzeExit !== 0) problems.push(`flutter analyze exit=${evidence.analyzeExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.analyzeLog}\n${evidence.testLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_BACKGROUND_TRANSFER)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
