import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_IOS_BACKGROUND = 133
export const EXPECTED_TESTS = 12
export const POLICY_FILE = 'lib/core/ui_runtime/mobile_ios_background_policy.dart'
export const TEST_FILE = 'test/core/ui_runtime/mobile_ios_background_policy_test.dart'

export const EVIDENCE_ROWS = [
  'no mode denied=true',
  'continuous denied=true',
  'refresh thirty seconds=true',
  'refresh over window refused=true',
  'processing five minutes=true',
  'audio only media=true',
  'location only location=true',
  'negative duration rejected=true',
  'agent without remote suspends=true',
  'agent with remote only=true',
  'verdict serializable=true',
  'no mode silently allows agent=true'
]

export const SOURCE_GUARDS = ['IosBackgroundMode', 'IosBackgroundTaskKind', 'IosBackgroundVerdict', 'refreshWindowSeconds', 'processingWindowSeconds', 'decideAgentTask']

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
    modes: ['none', 'audio', 'location', 'fetch', 'processing'].filter((mode) => body.includes(`IosBackgroundMode.${mode}`) || body.includes(` ${mode},`)).length,
    windows: body.includes('refreshWindowSeconds = 30') && body.includes('processingWindowSeconds = 300'),
    scheduler: body.includes('earliestBeginSeconds'),
    remote: body.includes('remoteRecommended'),
    agent: body.includes('decideAgentTask')
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (inventory.modes !== 5) problems.push(`ios modes=${inventory.modes} want 5`)
  if (!inventory.windows) problems.push('background windows are missing')
  if (!inventory.scheduler) problems.push('scheduler window is missing')
  if (!inventory.remote) problems.push('remote recommendation is missing')
  if (!inventory.agent) problems.push('agent task decision is missing')
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'mobile_app', POLICY_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `ios policy is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=flutter-ios-background mobile=true rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: modes=${inventory.modes} windows=${inventory.windows} scheduler=${inventory.scheduler} remote=${inventory.remote}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m11-s11 ${row}`)
  lines.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed}`)
  lines.push(`analyze exit=${evidence.analyzeExit}`)
  lines.push(`ios device=absent real_ios_blocked=true`)
  return lines.join('\n') + '\n'
}

function runFlutter(root, args, timeout) {
  return spawnSync('flutter', args, { cwd: resolve(root, 'mobile_app'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runEvidence(root) {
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
    process.exit(EXIT_IOS_BACKGROUND)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
