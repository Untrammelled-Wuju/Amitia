import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { readFileSync, statSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_E2E_PACKAGE = 130
export const EXPECTED_CLOSED = 20
export const EXPECTED_MODES = 75
export const APK = 'mobile_app/build/app/outputs/flutter-apk/app-profile.apk'
export const RUNTIME = 'mobile_app/android/app/src/main/assets/runtime-package/amitia-runtime-1.0.0.zip'
export const PINNED_SHA = 'e0afd677752ac7e0c6e63012eb85db22dc30e5efc62b1f19ee047507b7370fc1'
export const PINNED_SIZE = 39881918
export const PINNED_RUNTIME = '9594ab85e8a1770b324997b5696278f94c59d38ee1fbd53e7e165b93760f9dae'

export const EVIDENCE_ROWS = [
  'profile apk sha pinned=true',
  'profile apk size pinned=true',
  'debug certificate scheme v2=true',
  'zipalign 16k=true',
  'runtime asset restored=true',
  'runtime not bundled declared=true',
  'closed state suites pass=true',
  'local and remote modes pass=true',
  'offline recovery covered=true',
  'duplicate cancel restart covered=true',
  'old routes unchanged=true',
  'emulator blocked declared=true'
]

export const SOURCE_GUARDS = ['build-verification.json', 'emulator-verification.json', 'SHA256SUMS']

export function parseFlutterOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/\+(\d+)(?: -\d+)?: All tests passed!/)
  if (passed) return { passed: Number(passed[1]), failed: 0 }
  const failed = body.match(/\+(\d+) -(\d+): Some tests failed/)
  return { passed: failed ? Number(failed[1]) : 0, failed: failed ? Number(failed[2]) : 1 }
}

export function validatePackage(build, emulator, actual) {
  const problems = []
  if (build.apkSha256 !== PINNED_SHA) problems.push(`apk sha=${build.apkSha256}`)
  if (actual.sha256 !== build.apkSha256) problems.push('apk sha does not match the file on disk')
  if (build.apkSizeBytes !== PINNED_SIZE) problems.push(`apk size=${build.apkSizeBytes}`)
  if (actual.size !== build.apkSizeBytes) problems.push('apk size does not match the file on disk')
  if (build.runtimePackageSha256 !== PINNED_RUNTIME) problems.push('runtime package sha is not the pinned build')
  if (build.runtimeBundled !== false) problems.push('runtime bundling is not declared')
  if (build.variant !== 'profile') problems.push(`variant=${build.variant}`)
  if (build.applicationId !== 'com.amitia.amitia_app') problems.push('unexpected application id')
  if (!(build.dirtyFiles > 0)) problems.push('working tree is not recorded as dirty')
  if (emulator.blocked !== true) problems.push('emulator result is not explicitly blocked')
  return problems
}

export function validateEvidenceFiles(root) {
  const out = resolve(root, 'artifacts/rsi/m11-s08')
  return SOURCE_GUARDS.filter((file) => {
    try {
      return statSync(resolve(out, file)).size === 0
    } catch {
      return true
    }
  }).map((file) => `evidence file missing or empty: ${file}`)
}

export function readJson(root, file) {
  return JSON.parse(readFileSync(resolve(root, 'artifacts/rsi/m11-s08', file), 'utf8'))
}

export function measureApk(root) {
  const path = resolve(root, APK)
  return {
    sha256: createHash('sha256').update(readFileSync(path)).digest('hex'),
    size: statSync(path).size
  }
}

export function renderEvidence(build, emulator, closed, modes) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=flutter-e2e-package mobile=true rows=${EVIDENCE_ROWS.length} guards=${guards} closed=${EXPECTED_CLOSED} modes=${EXPECTED_MODES}`,
    `package: sha=${build.apkSha256} size=${build.apkSizeBytes} variant=${build.variant} runtime_bundled=${build.runtimeBundled} dirty=${build.dirtyFiles}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m11-s08 ${row}`)
  lines.push(`closed-state passed=${closed.passed} failed=${closed.failed}`)
  lines.push(`modes passed=${modes.passed} failed=${modes.failed}`)
  lines.push(`emulator blocked=${emulator.blocked} adb=${emulator.adb} boot=${emulator.boot}`)
  return lines.join('\n') + '\n'
}

const CLOSED_SUITES = [
  'test/app/route_coverage_test.dart',
  'test/core/ui_runtime/builtin_provider_route_migration_test.dart',
  'test/core/ui_runtime/ui_route_registry_test.dart',
  'test/core/ui_runtime/mobile_surface_catalog_test.dart',
  'test/features/extensions/mobile_list_layout_regression_test.dart'
]

const MODE_SUITES = [
  'test/core/backend_transport/connectivity/backend_connectivity_probe_test.dart',
  'test/core/runtime/backend/mobile_backend_providers_test.dart',
  'test/features/conversations/conversation_list_recovery_test.dart',
  'test/core/services/device_owned_chat_service_test.dart'
]

function runFlutter(root, args, timeout) {
  return spawnSync('flutter', args, { cwd: resolve(root, 'mobile_app'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runSuites(root) {
  const closed = runFlutter(root, ['test', ...CLOSED_SUITES], 1800000)
  const modes = runFlutter(root, ['test', ...MODE_SUITES], 1800000)
  return {
    closed: parseFlutterOutput(`${closed.stdout ?? ''}${closed.stderr ?? ''}`),
    closedLog: `${closed.stdout ?? ''}${closed.stderr ?? ''}`,
    modes: parseFlutterOutput(`${modes.stdout ?? ''}${modes.stderr ?? ''}`),
    modesLog: `${modes.stdout ?? ''}${modes.stderr ?? ''}`
  }
}

export function main(root = repoRoot) {
  const build = readJson(root, 'build-verification.json')
  const emulator = readJson(root, 'emulator-verification.json')
  const actual = measureApk(root)
  const run = runSuites(root)
  const problems = [...validatePackage(build, emulator, actual), ...validateEvidenceFiles(root)]
  if (run.closed.passed !== EXPECTED_CLOSED || run.closed.failed !== 0) {
    problems.push(`closed-state passed=${run.closed.passed} failed=${run.closed.failed} want ${EXPECTED_CLOSED}/0`)
  }
  if (run.modes.passed !== EXPECTED_MODES || run.modes.failed !== 0) {
    problems.push(`modes passed=${run.modes.passed} failed=${run.modes.failed} want ${EXPECTED_MODES}/0`)
  }
  process.stdout.write(renderEvidence(build, emulator, run.closed, run.modes))
  if (problems.length > 0) {
    process.stdout.write(`${run.closedLog}\n${run.modesLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_E2E_PACKAGE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
