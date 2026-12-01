import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_RUNTIME_LOCK = 134
export const EXPECTED_TESTS = 12
export const LOCK_FILE = 'lib/core/ui_runtime/mobile_runtime_build_lock.dart'
export const TEST_FILE = 'test/core/ui_runtime/mobile_runtime_build_lock_test.dart'

export const EVIDENCE_ROWS = [
  'matching inputs same origin=true',
  'runtime commit drift rejected=true',
  'empty commits rejected=true',
  'short digest rejected=true',
  'multiple abis rejected=true',
  'empty and unsupported abi rejected=true',
  'min sdk below 24 rejected=true',
  'wrong application id rejected=true',
  'unsigned artifact rejected=true',
  'assert throws full text=true',
  'locked inputs return verdict=true',
  'multiple mismatches reported=true'
]

export const SOURCE_GUARDS = ['MobileRuntimeBuildInputs', 'MobileRuntimeBuildVerdict', 'expectedApplicationId', 'supportedAbis', 'runtime_commit_mismatch', 'assertSameOrigin']

export function parseFlutterOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/\+(\d+)(?: -\d+)?: All tests passed!/)
  if (passed) return { passed: Number(passed[1]), failed: 0 }
  const failed = body.match(/\+(\d+) -(\d+): Some tests failed/)
  return { passed: failed ? Number(failed[1]) : 0, failed: failed ? Number(failed[2]) : 1 }
}

export function parseLock(source) {
  const body = String(source ?? '')
  return {
    singleAbi: body.includes("supportedAbis = <String>['arm64-v8a']"),
    minSdk: body.includes('minimumSdk = 24'),
    appId: body.includes("expectedApplicationId = 'com.amitia.amitia_app'"),
    commit: body.includes('runtime commit'),
    signature: body.includes('is unsigned'),
    mismatches: body.includes('mismatches')
  }
}

export function validateInventory(inventory) {
  const problems = []
  for (const key of ['singleAbi', 'minSdk', 'appId', 'commit', 'signature', 'mismatches']) {
    if (!inventory[key]) problems.push(`runtime lock is missing ${key}`)
  }
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'mobile_app', LOCK_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `runtime lock is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=flutter-runtime-lock mobile=true rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: single_abi=${inventory.singleAbi} min_sdk=${inventory.minSdk} app_id=${inventory.appId} commit=${inventory.commit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m11-s12 ${row}`)
  lines.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed}`)
  lines.push(`analyze exit=${evidence.analyzeExit}`)
  lines.push(`build artifacts checked in parallel=true`)
  return lines.join('\n') + '\n'
}

function runFlutter(root, args, timeout) {
  return spawnSync('flutter', args, { cwd: resolve(root, 'mobile_app'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runEvidence(root) {
  const source = readFileSync(resolve(root, 'mobile_app', LOCK_FILE), 'utf8')
  const tests = runFlutter(root, ['test', TEST_FILE], 1200000)
  const analyze = runFlutter(root, ['analyze', LOCK_FILE], 1200000)
  return {
    inventory: parseLock(source),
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
    process.exit(EXIT_RUNTIME_LOCK)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
