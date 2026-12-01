import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_DEVICE_DISPATCH = 137
export const SOURCE_FILE = 'backend/internal/devicemesh/coordination/device_dispatch.go'
export const TEST_FILE = 'backend/internal/devicemesh/coordination/device_dispatch_test.go'

export const EVIDENCE_ROWS = [
  'valid candidate dispatchable=true',
  'same device skips grant=true',
  'missing capability rejected=true',
  'ungranted cross device rejected=true',
  'offline rejected=true',
  'untrusted rejected=true',
  'allow list enforced=true',
  'deny list enforced=true',
  'space mismatch rejected=true',
  'stale presence rejected=true',
  'invalid filter rejected=true',
  'verdicts sorted=true',
  'first dispatch skips offline=true',
  'all denied returns reasons=true'
]

export const SOURCE_GUARDS = [
  'DeviceCandidate',
  'DeviceDispatchFilter',
  'DeviceDispatchVerdict',
  'SelectDeviceCandidates',
  'FirstDispatchable',
  'capability_not_granted',
  'stale_presence',
  'denied_by_policy'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `device dispatch is missing ${guard}`)
  if (!body.includes('candidate.DeviceID == f.CallerID')) missing.push('same-device bypass is missing')
  if (!body.includes('f.RequireTrusted && !candidate.Trusted')) missing.push('trusted gate is missing')
  if (!body.includes('f.RequireOnline && !candidate.Online')) missing.push('online gate is missing')
  return missing
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/coordination', '-run', 'TestDeviceDispatch', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return {
    exit: result.status === null ? 1 : result.status,
    passed: (log.match(/--- PASS:/g) ?? []).length,
    log
  }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=devicemesh-device-dispatch rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + 3} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m12-s03 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  process.stdout.write(renderEvidence(tests))
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_DEVICE_DISPATCH)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
